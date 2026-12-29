package sim

import (
	"context"
	"errors"
	"math"
	"slices"
)

var (
	ErrPersistenceUnavailable = errors.New("sim: persistence unavailable")
	ErrWandUse                = errors.New("sim: use requires a wand transaction")
	ErrEquipmentUse           = errors.New("sim: use requires equipment transaction")
	ErrConfirmPotion          = errors.New("sim: confirm permanent school removal")
	ErrPlayerBusy             = errors.New("sim: player has pending work")
	ErrStaleChange            = errors.New("sim: stale player change")
	ErrPlayerRecoveryRequired = errors.New("sim: player requires materialized recovery")
)

// FoodResolver is a nonblocking, read-only catalog lookup.
type FoodResolver func(protoID int32) (Food, bool)

// PlayerView is a coherent, private copy from a single owner turn.
type PlayerView struct {
	Contents   []ContainedItem
	Suppressed []AbilityRef
	Entity     EntitySnapshot
	Status     PlayerStatus
	Durable    PlayerDurableState
}

func (ent *entity) view() PlayerView {
	return PlayerView{Contents: cloneContents(ent.contents), Suppressed: ent.suppressed(), Entity: ent.snapshot(), Status: ent.status(), Durable: freezePlayerDurableState(*ent.durable)}
}

func (e *Engine) PlayerView(id EntityID) (PlayerView, error) {
	ent, err := e.resolveActivePlayer(id)
	if err != nil {
		return PlayerView{}, err
	}
	if ent.durable == nil {
		return PlayerView{}, ErrActionDenied
	}
	return ent.view(), nil
}

type viewRequest EntityID

func (r viewRequest) apply(e *Engine) (PlayerView, error) { return e.PlayerView(EntityID(r)) }
func (e *Engine) EnqueuePlayerView(ctx context.Context, id EntityID) (PlayerView, error) {
	return submitOwner(ctx, e, viewRequest(id))
}

// ChangeToken is scoped to one non-reused entity and one attempt.
type ChangeToken struct {
	EntityID EntityID
	Epoch    uint64
}

type StackDebit struct {
	ItemID  int64
	ProtoID int32
	Before  int32
	Amount  int32
}

type PlayerChange struct {
	Corpse CorpseClaim
	Token  ChangeToken
	After  PlayerView
	Debits []StackDebit
}

type heldChange struct {
	practice      WeaponPractice
	trialCredited bool
	interrupt     bool
	defenseLevel  int
	corpse        EntityID
	clearForget   bool
	release       *pendingCast
	shot          *pendingShot
	service       *Quote
	transfer      OpID
	forget        *forgetApplication
	automatic     bool
	cast          *pendingCast
	token         ChangeToken
	after         PlayerView
	stomachAnchor uint32
}

type ChangeOutcome uint8

const (
	ChangeAborted ChangeOutcome = iota + 1
	ChangeCommitted
	ChangeUncertain
)

func (ent *entity) changeError() error {
	if ent.recoveryRequired {
		return ErrPlayerRecoveryRequired
	}
	if ent.change != nil {
		return ErrPlayerBusy
	}
	return nil
}

// holdChange retains a separate private image: no caller, worker, or
// aborted attempt can change what a later completion will install.
func (ent *entity) holdChange(after PlayerView, anchor uint32, debits []StackDebit) (PlayerChange, error) {
	if len(after.Contents) > 0 && ValidateInventory(after.Durable.Items, after.Contents) != nil {
		return PlayerChange{}, ErrActionDenied
	}
	if ent.changeEpoch == math.MaxUint64 || ent.portalInFlight {
		return PlayerChange{}, ErrPlayerBusy
	}
	after.Status.Vitals = ent.boundHealth(after.Status.Vitals)
	ent.changeEpoch++
	token := ChangeToken{EntityID: ent.id, Epoch: ent.changeEpoch}
	ent.change = &heldChange{token: token, after: after, stomachAnchor: anchor}
	after.Contents = cloneContents(after.Contents)
	after.Suppressed = slices.Clone(after.Suppressed)
	after.Durable = freezePlayerDurableState(after.Durable)
	return PlayerChange{Token: token, After: after, Debits: debits}, nil
}

// BeginItemUse stages use/eat against the owner's exact inventory.
// Opcode 116 cannot consume a school potion or confirm its warning.
func (e *Engine) BeginItemUse(id EntityID, itemID int64, foodOnly bool) (PlayerChange, error) {
	ent, err := e.resolveActivePlayer(id)
	if err != nil {
		return PlayerChange{}, err
	}
	if ent.durable == nil || e.jigAt(ent) != nil {
		return PlayerChange{}, ErrActionDenied
	}
	idx := slices.IndexFunc(ent.durable.Items, func(i PlayerInventoryItemState) bool { return i.ID == itemID })
	if idx < 0 {
		return PlayerChange{}, ErrActionDenied
	}
	it := ent.durable.Items[idx]
	if !foodOnly {
		switch {
		case it.ProtoID >= 4201 && it.ProtoID <= 4215:
			return PlayerChange{}, ErrWandUse
		case it.ProtoID >= 4001 && it.ProtoID <= 4028:
			return e.useConsumable(ent, it, true)
		case it.ProtoID >= 4101 && it.ProtoID <= 4110:
			return e.useConsumable(ent, it, false)
		}
	}
	if !foodOnly && it.ProtoID == ManaCrystalID {
		return e.useCrystal(ent, itemID)
	}
	if !foodOnly && e.equipment != nil {
		if _, ok := e.equipment(it.ProtoID); ok {
			return PlayerChange{}, ErrEquipmentUse
		}
	}
	if !foodOnly && e.progression.ForgetSchool != nil {
		if school, ok := e.progression.ForgetSchool(it.ProtoID); ok {
			return e.beginPotion(ent, it, school)
		}
	}
	if e.food == nil {
		return PlayerChange{}, ErrActionDenied
	}
	food, ok := e.food(it.ProtoID)
	if !ok || it.Qty <= 0 {
		return PlayerChange{}, ErrActionDenied
	}
	elapsed := e.gameTick() - ent.stomachAnchorTick
	if elapsed >= 1<<31 {
		return PlayerChange{}, ErrInvalidRuntimeElapsed
	}
	seconds := elapsed / uint32(e.tickHz)
	v, err := PlanFood(ent.vitals, int64(seconds), food)
	if err != nil {
		return PlayerChange{}, err
	}
	after := ent.view()
	after.Status.Vitals = v
	after.Durable.Items[idx].Qty--
	if it.Qty == 1 {
		after.Durable.Items = slices.Delete(after.Durable.Items, idx, idx+1)
	}
	debit := StackDebit{ItemID: it.ID, ProtoID: it.ProtoID, Before: it.Qty, Amount: 1}
	return ent.holdChange(after, ent.stomachAnchorTick+seconds*uint32(e.tickHz), []StackDebit{debit})
}

// FinishPlayerChange accepts no caller-supplied state. A stale completion
// cannot affect a new attempt. Uncertain writes are fenced until removal
// and full recovery, including when a client disconnects during commit.
func (e *Engine) FinishPlayerChange(token ChangeToken, outcome ChangeOutcome) (PlayerView, error) {
	ent, err := e.resolvePlayerAnyLife(token.EntityID)
	if err != nil {
		return PlayerView{}, err
	}
	held := ent.change
	if held == nil || held.transfer != 0 || held.service != nil || held.token != token {
		return PlayerView{}, ErrStaleChange
	}
	if held.corpse != 0 && (outcome == ChangeCommitted || outcome == ChangeAborted || outcome == ChangeUncertain) {
		e.finishCorpseChange(held, outcome)
	}
	var changed bool
	switch outcome {
	case ChangeCommitted:
		before := ent.vitals
		changed = !sameAbilities(ent.durable.Skills, held.after.Durable.Skills) || !sameAbilities(ent.durable.Spells, held.after.Durable.Spells)
		ent.durable = &held.after.Durable
		ent.contents = held.after.Contents
		if held.clearForget {
			ent.forget = nil
			changed = true
		}
		if held.forget != nil {
			ent.forget = &held.forget.state
			changed = true
		}
		ent.stomachAnchorTick = held.stomachAnchor
		if !held.automatic {
			ent.actedSinceEntry = true
		}
		e.commitRuntimeVitals(ent, held.after.Status.Vitals, "committed player change")
		if ent.vitals.Mana != before.Mana || ent.vitals.MaxMana != before.MaxMana {
			e.reconcileMana(ent, e.gameTick())
		}
		if ent.vitals.HP != before.HP || ent.vitals.MaxHP != before.MaxHP {
			e.reconcileHealth(ent, e.gameTick())
		}
	case ChangeAborted:
	case ChangeUncertain:
		ent.change = nil
		ent.recoveryRequired = true
		return PlayerView{}, ErrPlayerRecoveryRequired
	default:
		return PlayerView{}, ErrStaleChange
	}
	ent.change = nil
	e.validateTrade(ent.id)
	if changed && e.progression.Changed != nil {
		e.progression.Changed(ent.view())
	}
	if outcome == ChangeCommitted && held.practice.Proficiency != 0 && e.progression.Practiced != nil {
		e.progression.Practiced(ent.id, held.practice)
	}
	if held.interrupt && outcome == ChangeCommitted {
		e.breakTrance(ent)
	}
	if held.trialCredited && outcome == ChangeCommitted {
		e.notify(ent.id, "Hunt confirmed. Return to the armsmaster before the deadline.")
	}
	if held.defenseLevel > 0 && outcome == ChangeCommitted {
		e.defensePractice(ent, held.defenseLevel)
	}
	if held.release != nil {
		e.finishRelease(ent, held.release, outcome == ChangeCommitted)
	}
	if outcome == ChangeCommitted && held.forget != nil {
		e.finishForget(ent, held.forget)
	}
	if outcome == ChangeCommitted && held.shot != nil {
		e.releaseShot(ent, held.shot)
	}
	if outcome == ChangeCommitted && held.cast != nil {
		e.startPaidCast(ent, held.cast)
	}
	e.applyCredits(ent)
	return ent.view(), nil
}

type itemUseRequest struct {
	id       EntityID
	itemID   int64
	foodOnly bool
}

func (r itemUseRequest) apply(e *Engine) (PlayerChange, error) {
	return e.BeginItemUse(r.id, r.itemID, r.foodOnly)
}
func (e *Engine) EnqueueBeginItemUse(ctx context.Context, id EntityID, itemID int64, foodOnly bool) (PlayerChange, error) {
	return submitOwner(ctx, e, itemUseRequest{id, itemID, foodOnly})
}

type finishChangeRequest struct {
	token   ChangeToken
	outcome ChangeOutcome
}

func (r finishChangeRequest) apply(e *Engine) (PlayerView, error) {
	return e.FinishPlayerChange(r.token, r.outcome)
}
func (e *Engine) EnqueueFinishPlayerChange(ctx context.Context, token ChangeToken, outcome ChangeOutcome) (PlayerView, error) {
	return submitOwner(ctx, e, finishChangeRequest{token, outcome})
}

// beginPotion stages removal on a private copy. The first request
// cannot spend an item or draw the weaponcraft loss roll.
func (e *Engine) beginPotion(p *entity, it PlayerInventoryItemState, school int) (PlayerChange, error) {
	if e.progression.Lookup == nil || school < 1 || school > 7 || it.Qty < 1 || p.trance != nil || p.portalInFlight {
		return PlayerChange{}, ErrActionDenied
	}
	view := p.view()
	list := &view.Durable.Spells
	if school == 7 {
		list = &view.Durable.Skills
	}
	kept := (*list)[:0]
	sum := 0
	for _, row := range *list {
		spec, ok := e.progression.Lookup(AbilityRef{uint16(row.ID), school != 7})
		if !ok {
			return PlayerChange{}, ErrActionDenied
		}
		if spec.Excluded || spec.School != school {
			kept = append(kept, row)
			continue
		}
		if school == 7 && (row.ID == 401 || row.ID == 421) {
			sum += int(row.Ability)
		}
	}
	if len(kept) == len(*list) {
		return PlayerChange{}, ErrActionDenied
	}
	if p.potionWarning != it.ID {
		p.potionWarning = it.ID
		return PlayerChange{}, ErrConfirmPotion
	}
	p.potionWarning = 0
	*list = kept
	if school == 7 {
		loss, err := rollBounded(e.rng, sum/40, sum/20)
		if err != nil {
			return PlayerChange{}, err
		}
		v, delta, err := AdjustBaseMaxHP(p.vitals, -max(1, loss), p.runtimeInputs.EffectiveStamina)
		if err != nil {
			return PlayerChange{}, err
		}
		view.Status.Vitals, _, err = AdjustMaxHP(v, delta)
		if err != nil {
			return PlayerChange{}, err
		}
	}
	debits := []StackDebit{{ItemID: it.ID, ProtoID: it.ProtoID, Before: it.Qty, Amount: 1}}
	applyDebits(&view.Durable, debits)
	return p.holdChange(view, p.stomachAnchorTick, debits)
}
