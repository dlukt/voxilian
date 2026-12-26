package sim

func (e *Engine) afraidOf(m *liveMob, p *entity) bool {
	return m.ai.fearOf == p.id && e.elapsedTicks < m.ai.fearUntil
}

func (e *Engine) influenceMonsters(a *entity, c *pendingCast) error {
	holy := c.spell.Effect == "holy_symbol"
	reach := c.spell.areaRadius()
	count := 0
	for _, b := range e.nearby(a.position, float64(reach)) {
		m := b.mob
		if m == nil || holy && m.slot.profile.Flags&MobUndead == 0 || !e.legalSplash(a, b, reach) || !e.canPursue(b, a) {
			continue
		}
		chance := 25 + c.power/2
		if holy {
			chance = 3*c.power/4 + a.vitals.BaseMaxHP - m.slot.profile.Level/2 + a.karma() - b.karma()
			if m.ai.target != 0 {
				chance -= 5
			}
			chance = min(98, max(2, chance))
		} else if m.ai.target != 0 {
			chance = 25 + c.power/4
		}
		roll, _ := RollD100(e.rng)
		if roll >= chance && (!holy || roll <= chance+25) {
			continue
		}
		err := e.routeEffect(a, b, func(target *entity) error {
			brain := &target.mob.ai
			brain.target = a.id
			if holy && roll < chance {
				ticks, _ := CastTicks(540000/m.slot.profile.Difficulty, e.tickHz)
				brain.fearOf, brain.fearUntil = a.id, e.elapsedTicks+uint64(ticks)
				if target.trance != nil && target.trance.target == a.id {
					e.breakTrance(target)
				}
			}
			e.combatEffect(EffectCastResolved, a.id, target, c.spell.ID, c.power)
			return nil
		})
		if err == nil {
			count++
		}
	}
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, count)
	return nil
}

func (e *Engine) finalRites(a *entity, c *pendingCast) error {
	count := 0
	for _, b := range e.nearby(a.position, 20) {
		if b.mob == nil || b.mob.slot.profile.Flags&MobUndead == 0 || !e.legalSplash(a, b, 20) {
			continue
		}
		draw, err := rollBounded(e.rng, 1, 5)
		if err != nil {
			return err
		}
		damage := draw + c.power/20 + 2*((a.karma()-b.karma())/40)
		if damage <= 0 {
			continue
		}
		if _, err = e.areaHit(a, b, c, damage, DamageSignature{Spell: uint32(ResistSpellHoly)}); err == nil {
			count++
		}
	}
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, count)
	return nil
}
