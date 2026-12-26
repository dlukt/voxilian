package sim

import "github.com/dlukt/voxilian/internal/world"

const mobSpellPower = 75

// MobManaCost is shared by population validation and live casting.
func (s SpellProfile) MobManaCost() (int, error) {
	return SpellManaCost(s.Mana, mobSpellPower, 0)
}

func (e *Engine) stepMob(p *entity, tick uint32) {
	m := p.mob
	if m.hp <= 0 || p.bramble() {
		return
	}
	if m.rearming && slotDue(m.spearDue, tick) {
		m.rearming = false
	}
	e.expireConditions(p, tick)
	e.stepIllusions(p, tick)
	if m.mana < m.slot.profile.Mana && slotDue(m.manaDue, tick) {
		m.mana++
		m.manaDue = tick + uint32(e.tickHz)
	}
	e.stepSeduction(p, tick)
	if p.heldAt(tick) {
		return
	}
	p.hold = nil
	if e.stepAlly(p, tick) {
		return
	}
	// Advance AI deadlines while occupied. A release always consumes
	// this turn, even when it coincides with the next attack deadline.
	decision := e.decideMob(p, tick)
	if p.trance != nil {
		e.releaseMobCast(p, tick)
		return
	}
	if decision.attack && (e.tryMobMissile(p, decision.target, tick) || e.tryBossControl(p, decision.target) || e.tryMobCast(p, decision.target, tick)) {
		e.mobMove(p, tick, mobDecision{})
		return
	}
	e.mobMove(p, tick, decision)
	if decision.attack {
		e.mobMelee(p, decision.target)
	}
}

func (e *Engine) mobSpellAllowed(a, b *entity, s SpellProfile) bool {
	if !e.canPursue(a, b) || e.afraidOf(a.mob, b) || e.magicBlocked(a, mobSpellPower) || b.change != nil || s.Range < 0 || s.Range > 96 ||
		(e.collision.VolumeFlagsAt(a.position)|e.collision.VolumeFlagsAt(b.position))&world.NoMagic != 0 {
		return false
	}
	if s.Effect == "discordance" {
		d2 := distanceSquared(a.position, b.position)
		return d2 <= float64(s.Range*s.Range) && e.clearSight(a.position, b.position, d2) && e.canDisrupt(a, s)
	}
	if s.Effect == "heal" {
		return !s.Harmful && a.mob.hp < a.mob.maxHP
	}
	if !s.Harmful {
		return false
	}
	d2 := distanceSquared(a.position, b.position)
	if d2 > float64(s.Range*s.Range) || !e.clearSight(a.position, b.position, d2) {
		return false
	}
	if key, _, _ := spellAilment(s.Effect, mobSpellPower); key != "" {
		return b.condition(key, e.CurrentTick()) == nil
	}
	switch s.Effect {
	case "mana_bomb":
		r := 6 + mobSpellPower/20
		return s.Target == "room" && d2 <= float64(r*r)
	case "sandstorm":
		return s.Target == "room" && s.Drain == 0 && e.areaReady(a, s)
	case "attack", "drain", "illusion":
		return true
	case "mark_of_dishonor":
		return b.condition(s.Effect, e.CurrentTick()) == nil
	case "blind", "dazzle":
		return b.canBlind(s.Effect, e.CurrentTick())
	case "hold":
		return b.canHold(e.CurrentTick())
	case "forget":
		return e.canForget(b)
	case "purge":
		return len(b.dispellable(false, e.CurrentTick())) != 0
	}
	return false
}

func (e *Engine) tryMobCast(a, b *entity, tick uint32) bool {
	if e.spells == nil {
		return false
	}
	m := a.mob
	for _, candidate := range m.slot.profile.Spells {
		s, ok := e.spells(candidate.ID)
		if !ok || s.ID != candidate.ID || !e.mobSpellAllowed(a, b, s) {
			continue
		}
		cost, err := s.MobManaCost()
		if err != nil || cost > m.mana {
			continue
		}
		ms, err := TranceDurationMs(s.CastMS, mobSpellPower)
		if err != nil {
			continue
		}
		duration, err := CastTicks(ms, e.tickHz)
		if err != nil {
			continue
		}
		base := 100
		if candidate.Chance < 100 || a.condition("mana_bomb", tick) != nil {
			base = e.mobChanceBase(a, base)
		}
		r, err := rollBounded(e.rng, 1, base)
		if err != nil || r > candidate.Chance {
			continue
		}
		if m.mana == m.slot.profile.Mana {
			m.manaDue = tick + uint32(e.tickHz)
		}
		m.mana -= cost
		m.ai.activity = MobCasting
		a.trance = &pendingCast{spell: s, target: b.id, power: mobSpellPower, start: tick, duration: uint32(duration), success: true}
		e.combatEffect(EffectCastStarted, a.id, a, s.ID, 0)
		e.releaseMobCast(a, tick)
		return true
	}
	return false
}

func (e *Engine) healMob(a *entity, source EntityID, spell uint16, amount int) {
	m := a.mob
	gained := min(m.maxHP-m.hp, max(0, amount))
	m.hp += gained
	e.combatEffect(EffectHeal, source, a, spell, gained)
}

func (e *Engine) releaseMobCast(a *entity, tick uint32) {
	c := a.trance
	if tick-c.start < c.duration {
		return
	}
	a.mob.ai.activity = MobWaiting
	b, err := e.registry.lookup(c.target)
	s := c.spell
	if err != nil || !e.mobSpellAllowed(a, b, s) {
		e.breakTrance(a)
		return
	}
	a.trance = nil
	switch s.Effect {
	case "heal":
		var n int
		if n, err = rollBounded(e.rng, s.Min, s.Max); err == nil {
			e.healMob(a, a.id, s.ID, n)
		}
	default:
		err = e.resolvePaidSpell(a, b, c)
	}
	if err != nil {
		e.combatEffect(EffectCastFailed, a.id, a, s.ID, 0)
		return
	}
	e.schoolFeedback(a, s)
}
