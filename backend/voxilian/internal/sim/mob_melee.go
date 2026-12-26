package sim

// Contact is evaluated after movement and only on an attack deadline.
func (e *Engine) mobMelee(p, b *entity) {
	if !e.canPursue(p, b) || b.change != nil {
		return
	}
	d2 := distanceSquared(p.position, b.position)
	if d2 > 4 || !e.clearSight(p.position, b.position, d2) {
		return
	}
	defense, err := e.loadout(b)
	if err != nil {
		return
	}
	rating, err := defense.defenseRating(b, true)
	if err != nil {
		return
	}
	hit, err := RollHit(e.rng, p.mob.rating, rating)
	if err != nil {
		return
	}
	if !hit.Landed {
		b.recordFight(p.id, evadedAttack)
		e.combatEffect(EffectMiss, p.id, b, 0, 0)
		return
	}
	m := p.mob.slot.profile
	raw, err := RollMobDamage(e.rng, m.Level, m.MinDamage, m.MaxDamage)
	if err != nil {
		return
	}
	damage, _, err := defense.mitigate(e.rng, b, raw, m.Attack)
	if err == nil {
		_, _ = e.damagePlayer(p, b, damage, 0, false)
	}
}
