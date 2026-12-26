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
	e.mobStrike(p, b, false)
}

func (e *Engine) mobStrike(p, b *entity, ranged bool) {
	defense, err := e.defenderLoadout(p, b)
	if err != nil {
		return
	}
	rating, err := defense.defenseRating(b, !ranged)
	if err != nil {
		return
	}
	if !ranged && p.revenant() {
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
	e.gaze(p, b, ranged)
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
		if !ranged && err == nil && result.Applied > 0 && !result.Killed {
			e.expose(p, b, m.Exposures)
		}
	}
}

// Innate missiles use the creature's own attack. They neither cast a
// player spell nor make contact. An expired spear regenerates on the
// attacker's clock even if the previous throw missed.
func (e *Engine) tryMobMissile(p, b *entity, tick uint32) bool {
	m := p.mob
	kind := m.slot.profile.Flags & mobMissiles
	if kind == 0 || m.rearming || !e.canPursue(p, b) || b.change != nil {
		return false
	}
	d2 := distanceSquared(p.position, b.position)
	upper, success := 6, 1
	switch kind {
	case MobRock:
		if d2 <= 4 || d2 > 100 {
			return false
		}
		upper, success = 100, 49
	case MobChiefSpear, MobIceSpear:
		if d2 >= 666 {
			return false
		}
		if kind == MobIceSpear {
			upper = 5
		}
	default:
		return false
	}
	if !e.clearSight(p.position, b.position, d2) {
		return false
	}
	roll, err := rollBounded(e.rng, 1, e.mobChanceBase(p, upper))
	if err != nil || roll > success {
		return false
	}
	if kind == MobIceSpear {
		m.rearming = true
		m.spearDue = tick + mobInterval(10200, e.tickHz)
	}
	e.mobStrike(p, b, true)
	return true
}
