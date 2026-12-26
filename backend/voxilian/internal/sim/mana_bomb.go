package sim

import "github.com/dlukt/voxilian/internal/world"

func (e *Engine) legalSplash(a, b *entity, r int) bool {
	if a == b {
		return false
	}
	if _, err := e.combatTarget(b.id); err != nil {
		return false
	}
	if a.mob != nil {
		if b.mob != nil || !e.canPursue(a, b) || e.collision.VolumeFlagsAt(b.position)&world.NoMagic != 0 {
			return false
		}
		d2 := distanceSquared(a.position, b.position)
		return d2 <= float64(r*r) && e.clearSight(a.position, b.position, d2)
	}
	check, err := e.checkTarget(a, b, TargetCheck{Magic: true, Hostile: true, Reach: r})
	return err == nil && check.ClearSight
}

func (e *Engine) manaBomb(a *entity, c *pendingCast) error {
	pool := c.power / 3
	if a.isPlayer {
		var err error
		_, pool, err = e.PlayerLoseMana(a.id, a.vitals.Mana)
		if err != nil {
			return err
		}
	}
	half := pool / 2
	drain := half + half*c.power/100
	r := 6 + c.power/20
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, pool)
	for _, b := range e.nearby(a.position, float64(r)) {
		if !e.legalSplash(a, b, r) {
			continue
		}
		if b.mob != nil {
			_ = e.enchant(a, b, c, 10000, 1000)
			continue
		}
		_ = e.routeEffect(a, b, func(target *entity) error {
			_, lost, err := e.PlayerLoseMana(target.id, drain)
			if err == nil {
				e.markAggression(a, target)
				e.combatEffect(EffectCastResolved, a.id, target, c.spell.ID, lost)
			}
			return err
		})
	}
	return nil
}
