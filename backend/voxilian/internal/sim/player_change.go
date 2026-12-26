package sim

import (
	"context"
	"errors"
	"math"
	"slices"
)

var (
	ErrPlayerBusy             = errors.New("sim: player has pending work")
	ErrStaleChange            = errors.New("sim: stale player change")
	ErrPlayerRecoveryRequired = errors.New("sim: player requires materialized recovery")
)

// FoodResolver is a nonblocking, read-only catalog lookup.
type FoodResolver func(protoID int32) (Food, bool)

// PlayerView is a coherent, private copy from a single owner turn.
type PlayerView struct {
	Entity  EntitySnapshot
	Status  PlayerStatus
	Durable PlayerDurableState
}

func (ent *entity) view() PlayerView {
	return PlayerView{Entity: ent.snapshot(), Status: ent.status(), Durable: freezePlayerDurableState(*ent.durable)}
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
	Token  ChangeToken
	After  PlayerView
	Debits []StackDebit
}

type heldChange struct {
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
	if ent.changeEpoch == math.MaxUint64 || ent.portalInFlight {
		return PlayerChange{}, ErrPlayerBusy
	}
	ent.changeEpoch++
	token := ChangeToken{EntityID: ent.id, Epoch: ent.changeEpoch}
	ent.change = &heldChange{token: token, after: after, stomachAnchor: anchor}
	after.Durable = freezePlayerDurableState(after.Durable)
	return PlayerChange{Token: token, After: after, Debits: debits}, nil
}

// BeginItemUse stages use/eat against the owner's exact inventory.
// Future non-food uses must be explicitly permitted for 105 only.
func (e *Engine) BeginItemUse(id EntityID, itemID int64, foodOnly bool) (PlayerChange, error) {
	ent, err := e.resolveActivePlayer(id)
	if err != nil {
		return PlayerChange{}, err
	}
	if ent.durable == nil || e.food == nil {
		return PlayerChange{}, ErrActionDenied
	}
	idx := slices.IndexFunc(ent.durable.Items, func(i PlayerInventoryItemState) bool { return i.ID == itemID })
	if idx < 0 {
		return PlayerChange{}, ErrActionDenied
	}
	it := ent.durable.Items[idx]
	food, ok := e.food(it.ProtoID)
	if !ok || it.Qty <= 0 {
		return PlayerChange{}, ErrActionDenied
	}
	elapsed := e.CurrentTick() - ent.stomachAnchorTick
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
	if held == nil || held.token != token {
		return PlayerView{}, ErrStaleChange
	}
	var changed bool
	switch outcome {
	case ChangeCommitted:
		before := ent.vitals
		changed = !sameAbilities(ent.durable.Skills, held.after.Durable.Skills) || !sameAbilities(ent.durable.Spells, held.after.Durable.Spells)
		ent.durable = &held.after.Durable
		ent.stomachAnchorTick = held.stomachAnchor
		if !held.automatic {
			ent.actedSinceEntry = true
		}
		e.commitRuntimeVitals(ent, held.after.Status.Vitals, "committed player change")
		if ent.vitals.Mana != before.Mana {
			e.reconcileMana(ent, e.CurrentTick())
		}
		if ent.vitals.HP != before.HP {
			e.reconcileHealth(ent, e.CurrentTick())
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
	if changed && e.progression.Changed != nil {
		e.progression.Changed(ent.view())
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
