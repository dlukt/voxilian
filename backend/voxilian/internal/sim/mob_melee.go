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
	if p.revenant() {
		roll, err := rollBounded(e.rng, 0, 9)
		if err != nil {
			return
		}
		if roll == 0 {
			err = e.routeEffect(p, b, func(target *entity) error {
				_, err := e.PlayerApplyExertion(target.id, int64(target.vitals.Vigor)*1000, false)
				return err
			})
			if err != nil {
				return
			}
		}
	}
	e.gaze(p, b, false)
	hit, err := RollHit(e.rng, p.palsyAdjusted(p.mob.rating, e.CurrentTick()), rating)
	if err != nil {
		return
	}
	if !hit.Landed {
		_, _ = e.routeDamage(p, b, damageIntent{miss: true})
		return
	}
	m := p.mob.slot.profile
	raw, err := RollMobDamage(e.rng, m.Level, m.MinDamage, m.MaxDamage)
	if err != nil {
		return
	}
	damage, _, err := defense.mitigate(e.rng, p, b, p.palsyAdjusted(raw, e.CurrentTick()), m.Attack)
	if err == nil {
		result, err := e.routeDamage(p, b, damageIntent{amount: damage})
		if err == nil && result.Applied > 0 && !result.Killed {
			e.expose(p, b, m.Exposures)
		}
	}
}
