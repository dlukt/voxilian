package sim

import "encoding/json"

// ItemSpellResolver admits only registered prototype-to-spell links,
// including the intrinsic wand attack outside the learned roster.
type ItemSpellResolver func(proto int32) (SpellProfile, bool)

func (e *Engine) itemCastReady(p *entity, it PlayerInventoryItemState, delay int) error {
	now := e.CurrentTick()
	if p.trance != nil || p.cannotAttack(now) || p.vitals.HP <= 0 || !p.combat.valid() || p.portalInFlight || e.jigAt(p) != nil || it.ID <= 0 || it.Slot != "pack" || !validSpellItem(it) || e.expired(it) {
		return ErrActionDenied
	}
	if ok, err := PostcastReady(p.hasCast, p.lastCast, now, e.tickHz, delay); err != nil || !ok {
		return ErrCombatCooldown
	}
	p.hasCast, p.lastCast = true, now
	return nil
}

func (e *Engine) linkedCast(p *entity, it PlayerInventoryItemState, target EntityID, gear int64, potion bool) (*pendingCast, error) {
	if e.itemSpell == nil {
		return nil, ErrActionDenied
	}
	s, ok := e.itemSpell(it.ProtoID)
	if !ok || s.ID == 0 || !s.Executable() || s.ritualGoal() != 0 || s.Target == "corpse" || (s.School < 1 || s.School > 6) && s.ID != 117 {
		return nil, ErrActionDenied
	}
	if allowed, err := BaseMaxGateAllows(p.vitals.BaseMaxHP, s.MinHP); err != nil || !allowed {
		return nil, ErrActionDenied
	}
	if err := e.itemCastReady(p, it, 2); err != nil {
		return nil, err
	}
	if !potion {
		if eligible, err := KarmaEligible(s.school(), s.Level, int(p.durable.Karma)); err != nil || !eligible {
			return nil, ErrActionDenied
		}
	}
	power, err := e.itemPower(it, potion)
	if err != nil {
		return nil, err
	}
	c := &pendingCast{origin: OriginItem, spell: s, target: target, item: gear, power: power, success: true}
	_, check, err := e.checkCast(p, c)
	if err != nil || !check.ClearSight {
		return nil, ErrActionDenied
	}
	c.unlawful = check.Unlawful
	c.spell.Reagents = nil
	c.equipment = nil
	return c, nil
}

func (e *Engine) itemPower(it PlayerInventoryItemState, potion bool) (int, error) {
	if !potion {
		return rollBounded(e.rng, 30, 60)
	}
	var brew distilledPotion
	if json.Unmarshal(it.Enchants, &brew) != nil {
		return 0, ErrActionDenied
	}
	if brew.Maker != 0 || brew.Skill != 0 || brew.Potency != 0 {
		if brew.Maker <= 0 || brew.Skill < 1 || brew.Skill > 99 || brew.Potency < 5 || brew.Potency > 99 {
			return 0, ErrActionDenied
		}
		return brew.Potency, nil
	}
	return rollBounded(e.rng, 20, 60)
}

func (e *Engine) useConsumable(p *entity, it PlayerInventoryItemState, potion bool) (PlayerChange, error) {
	c, err := e.linkedCast(p, it, p.id, 0, potion)
	if err != nil {
		return PlayerChange{}, err
	}
	after := p.view()
	anchor := p.stomachAnchorTick
	if potion {
		ticks := e.CurrentTick() - anchor
		if ticks >= 1<<31 {
			return PlayerChange{}, ErrInvalidRuntimeElapsed
		}
		seconds := ticks / uint32(e.tickHz)
		stomach, err := DecayStomach(p.vitals.Stomach, int64(seconds))
		if err != nil {
			return PlayerChange{}, err
		}
		if ok, err := CanEat(stomach, 10); err != nil || !ok {
			return PlayerChange{}, ErrActionDenied
		}
		after.Status.Vitals.Stomach = stomach + 10
		anchor += seconds * uint32(e.tickHz)
	}
	if c.unlawful {
		after.Durable.Flags |= FlagOutlaw
	}
	debit := []StackDebit{{ItemID: it.ID, ProtoID: it.ProtoID, Before: it.Qty, Amount: 1}}
	applyDebits(&after.Durable, debit)
	change, err := p.holdChange(after, anchor, debit)
	if err != nil {
		return PlayerChange{}, err
	}
	p.change.cast = c
	return change, nil
}
