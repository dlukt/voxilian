package sim

import (
	"cmp"
	"context"
	"math"
	"slices"
)

type ReagentCost struct{ ProtoID, Qty int32 }

// SpellProfile describes a registered spell. All input except the
// stable ID and the target comes from a verified server-side lookup.
type SpellProfile struct {
	Target                        string
	Drain, DrainMS, Hinders       int
	FocusBonus                    *int
	ID                            uint16
	School, Level                 int
	Mana, Exertion, CastMS, MinHP int
	Range, Min, Max, Duration     int
	Reagents                      []ReagentCost
	Harmful, Outlaw               bool
	Effect                        string
	Damage                        ResistanceTag
}
type SpellResolver func(id uint16) (SpellProfile, bool)
type CastPlan struct {
	Change      PlayerChange
	Power       int
	Roll        SpellSuccess
	Payment     SpellPayment
	TranceTicks uint32
}
type pendingCast struct {
	origin          CastOrigin
	prism           EntityID
	claim           OpID
	glow            int
	item            int64
	equipment       *equipmentTarget
	defiled         CharacterID
	risen           *summonSpec
	form            uint16
	choice          *spokenChoice
	warp            int
	spell           SpellProfile
	target          EntityID
	power           int
	duration, start uint32
	success         bool
	unlawful        bool
}

func (s SpellProfile) school() CastSchool {
	switch s.School {
	case 1:
		return SchoolShalille
	case 2:
		return SchoolQor
	default:
		return SchoolOther
	}
}
func (p *entity) spellStat(school int) int {
	switch school {
	case 5, 6:
		return p.combat.Intellect
	case 3:
		return p.runtimeInputs.EffectiveStamina
	default:
		return p.runtimeInputs.EffectiveMysticism
	}
}

func (e *Engine) spellPower(a *entity, s SpellProfile, ability, wear int) int {
	school := s.School
	primary, secondary := 0, 0
	switch school {
	case 1, 2:
		secondary = int(a.durable.Karma) / 10
		if secondary < 0 {
			secondary = -secondary
		}
	case 3:
		primary = len(e.registry.cells[a.cell].entities)
		secondary = int(satMul(int64(a.vitals.HP), 10) / int64(a.vitals.MaxHP))
		if wear < 0 {
			wear /= 2
		}
	case 4:
		secondary = a.vitals.Vigor / 20
	case 6:
		primary = a.instrument()
		secondary = a.vitals.MaxHP / 12
	}
	base := ability/2 + min(primary, 30) + min(secondary, 10)
	if p := e.songPower(a, "mana_convergence", 0); p != 0 && s.Effect != "antimagic_aura" {
		base += 25 + p/2
	}
	if f := e.roomAt(a, "antimagic_aura"); f != nil && s.Effect != "mana_convergence" {
		base -= 25 + f.power/2
	}
	return max(1, min(99, max(0, base)+wear))
}

// debitReagents works on a detached proposed image. Multiple required
// stacks are selected and sent to the Store in canonical item ID order.
func debitReagents(items []PlayerInventoryItemState, costs []ReagentCost, ringID int64) ([]StackDebit, ReagentPlan, error) {
	need := make(map[int32]int32, len(costs))
	for _, c := range costs {
		if c.ProtoID < 1 || c.Qty < 1 || need[c.ProtoID] != 0 {
			return nil, ReagentPlan{}, ErrActionDenied
		}
		need[c.ProtoID] = c.Qty
	}
	var debits []StackDebit
	if len(need) == 0 {
		return nil, PlanReagentPreflight(true, false), nil
	}
	ordered := slices.Clone(items)
	slices.SortFunc(ordered, func(a, b PlayerInventoryItemState) int { return cmp.Compare(a.ID, b.ID) })
	var ring StackDebit
	for _, i := range ordered {
		if i.ID == ringID && i.Qty > 0 {
			ring = StackDebit{ItemID: i.ID, ProtoID: i.ProtoID, Before: i.Qty, Amount: 1}
		}
		qty := min(i.Qty, need[i.ProtoID])
		if i.Slot != "pack" || qty <= 0 {
			continue
		}
		debits = append(debits, StackDebit{ItemID: i.ID, ProtoID: i.ProtoID, Before: i.Qty, Amount: qty})
		need[i.ProtoID] -= qty
		if need[i.ProtoID] == 0 {
			delete(need, i.ProtoID)
		}
	}
	plan := PlanReagentPreflight(len(need) == 0, ring.ItemID > 0)
	if !plan.Proceed {
		return nil, plan, ErrActionDenied
	}
	if plan.SubstituteConsumed {
		return []StackDebit{ring}, plan, nil
	}
	return debits, plan, nil
}

func applyDebits(d *PlayerDurableState, debits []StackDebit) {
	if len(debits) == 0 {
		return
	}
	amounts := make(map[int64]int32, len(debits))
	for _, v := range debits {
		amounts[v.ItemID] = v.Amount
	}
	for i := range d.Items {
		d.Items[i].Qty -= amounts[d.Items[i].ID]
	}
	d.Items = slices.DeleteFunc(d.Items, func(i PlayerInventoryItemState) bool { return i.Qty == 0 && amounts[i.ID] > 0 })
}

func (e *Engine) spellPreflight(a *entity, id uint16) (SpellProfile, int, error) {
	if e.spells == nil || a.cannotAttack(e.CurrentTick()) || a.restArmed || a.trance != nil {
		return SpellProfile{}, 0, ErrActionDenied
	}
	ability := a.spell(id)
	s, ok := e.spells(id)
	if ability <= 0 || !ok || s.ID != id || s.School < 1 || s.School > 6 || !s.Executable() {
		return SpellProfile{}, 0, ErrActionDenied
	}
	allowed, err := BaseMaxGateAllows(a.vitals.BaseMaxHP, s.MinHP)
	if err != nil || !allowed {
		return SpellProfile{}, 0, ErrActionDenied
	}
	now := e.CurrentTick()
	ready, err := PostcastReady(a.hasCast, a.lastCast, now, e.tickHz, 2)
	if err != nil {
		return SpellProfile{}, 0, err
	}
	if !ready {
		return SpellProfile{}, 0, ErrCombatCooldown
	}
	a.hasCast, a.lastCast = true, now
	return s, ability, nil
}

func (e *Engine) BeginCast(source, target EntityID, id uint16) (CastPlan, error) {
	return e.beginCast(source, target, 0, id)
}

func (e *Engine) BeginCastItem(source EntityID, item int64, id uint16) (CastPlan, error) {
	if item <= 0 {
		return CastPlan{}, ErrActionDenied
	}
	return e.beginCast(source, source, item, id)
}

func (e *Engine) beginCast(source, target EntityID, item int64, id uint16) (CastPlan, error) {
	var plan CastPlan
	a, err := e.combatPlayer(source)
	if err != nil {
		return plan, err
	}
	s, ability, err := e.spellPreflight(a, id)
	if err != nil {
		return plan, err
	}
	gear, err := e.loadout(a)
	if err != nil {
		return plan, err
	}
	power := e.spellPower(a, s, ability, gear.spellMod)
	cost, err := SpellManaCost(s.Mana, power, 0)
	if err != nil {
		return plan, err
	}
	if ok, err := ManaAvailable(a.vitals.Mana, cost); err != nil || !ok {
		return plan, ErrActionDenied
	}
	if ok, err := VigorAvailable(a.vitals.Vigor, s.Exertion, true); err != nil || !ok {
		return plan, ErrActionDenied
	}
	debits, pre, err := debitReagents(a.durable.Items, s.Reagents, gear.ringID)
	if err != nil {
		return plan, err
	}
	if ok, err := KarmaEligible(s.school(), s.Level, int(a.durable.Karma)); err != nil || !ok {
		return plan, ErrActionDenied
	}
	if target == 0 && (!s.Harmful || s.selfCast()) {
		target = source
	}
	pending := &pendingCast{origin: OriginPlayer, spell: s, target: target, item: item, power: power}
	_, check, err := e.checkCast(a, pending)
	if err != nil {
		return plan, err
	}
	chance, err := SpellSuccessChance(a.spellStat(s.School), power, 0)
	if err != nil {
		return plan, err
	}
	chance, err = ApplyNoLOSAdjustment(chance, int(math.Floor(check.DistanceSquared)), target != source, check.ClearSight)
	if err != nil {
		return plan, err
	}
	roll, err := RollSpellSuccess(e.rng, chance, s.Effect == "blink" || gear.ringID != 0)
	if err != nil {
		return plan, err
	}
	pay, err := ResolveSpellPayment(SpellPaymentInput{Origin: OriginPlayer, ManaCost: cost, Exertion: s.Exertion, RollSucceeded: roll.Success, ReagentsAvailable: len(debits) > 0 && pre.State == ReagentAvailable, SubstituteConsumed: pre.SubstituteConsumed})
	if err != nil {
		return plan, err
	}
	if !pay.ConsumeReagents && !pay.SubstituteConsumed {
		debits = nil
	}
	var ticks, warp int
	if pay.BeginTrance {
		ms, err := TranceDurationMs(s.CastMS, power)
		if err != nil {
			return plan, err
		}
		warp = e.songPower(a, "warp_time", 0)
		if warp > 0 {
			ms = int(satMul(int64(ms), int64(100+warp)) / 100)
		}
		ticks, err = CastTicks(ms, e.tickHz)
		if err != nil || ticks >= 1<<31 {
			return plan, ErrInvalidCastTiming
		}
	}
	after := a.view()
	v, _, err := LoseMana(a.vitals, pay.ManaCharge)
	if err != nil {
		return plan, err
	}
	v, err = ApplyExertion(v, int64(pay.ExertionCharge), false)
	if err != nil {
		return plan, err
	}
	if pay.ExertionCharge > 0 {
		v, _, err = a.windBoost(v)
		if err != nil {
			return plan, err
		}
	}
	after.Status.Vitals = v
	if check.Unlawful {
		after.Durable.Flags |= FlagOutlaw
	}
	applyDebits(&after.Durable, debits)
	change, err := a.holdChange(after, a.stomachAnchorTick, debits)
	if err != nil {
		return plan, err
	}
	pending.spell.Reagents = nil
	pending.equipment = nil
	pending.warp, pending.duration = warp, uint32(ticks)
	pending.success, pending.unlawful = pay.BeginTrance, check.Unlawful
	a.change.cast = pending
	return CastPlan{Change: change, Power: power, Roll: roll, Payment: pay, TranceTicks: uint32(ticks)}, nil
}

type castRequest struct {
	source, target EntityID
	id             uint16
}

func (r castRequest) apply(e *Engine) (CastPlan, error) { return e.BeginCast(r.source, r.target, r.id) }
func (e *Engine) EnqueueBeginCast(ctx context.Context, source, target EntityID, id uint16) (CastPlan, error) {
	return submitOwner(ctx, e, castRequest{source, target, id})
}

type itemCastRequest struct {
	source EntityID
	item   int64
	spell  uint16
}

func (r itemCastRequest) apply(e *Engine) (CastPlan, error) {
	return e.BeginCastItem(r.source, r.item, r.spell)
}
func (e *Engine) EnqueueBeginCastItem(ctx context.Context, source EntityID, item int64, id uint16) (CastPlan, error) {
	return submitOwner(ctx, e, itemCastRequest{source, item, id})
}

func (e *Engine) checkCast(a *entity, c *pendingCast) (*entity, TargetResolution, error) {
	if c.spell.gearRitual() {
		return a, TargetResolution{ClearSight: true}, e.checkGearCircle(a, c)
	}
	if c.item != 0 || c.spell.Target == "equipment" {
		gear, err := e.equipmentTarget(a, c)
		c.equipment = gear
		return a, TargetResolution{ClearSight: true}, err
	}
	return e.castTarget(a, c.target, c.spell, c.power)
}
