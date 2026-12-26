package sim

import "github.com/dlukt/voxilian/internal/world"

func (e *Engine) legalTransit(pos world.Vec3) bool {
	return world.ValidatePosition(pos) == nil && !e.collision.SolidAt(pos) && e.collision.VolumeFlagsAt(pos)&(world.NoMagic|world.Arena|world.Underworld) == 0
}

func (e *Engine) mayTravel(p *entity) bool {
	// Aggression lasts 15 minutes. Teleportation unlocks after ten.
	return p.isPlayer && p.lifeState == PlayerLifeAlive && !p.portalInFlight && p.changeError() == nil && p.vitals.HP > 0 && p.aggressorUntil <= e.elapsedTicks+uint64(e.tickHz*300) && e.legalTransit(p.position)
}

func (e *Engine) travel(p *entity, dest world.Vec3) error {
	if !e.mayTravel(p) || !e.legalTransit(dest) {
		return ErrActionDenied
	}
	if err := e.relocate(p, dest); err != nil {
		return err
	}
	e.breakTrance(p)
	e.validateTrade(p.id)
	return nil
}

func (e *Engine) scheduleRescue(p *entity, c *pendingCast) error {
	ms := 15000 - 15000*c.power/400
	coin, err := rollBounded(e.rng, 1, 2)
	if err != nil {
		return err
	}
	if coin == 1 {
		extra, err := rollBounded(e.rng, 5000, 10000)
		if err != nil {
			return err
		}
		ms += extra
	}
	ticks, err := CastTicks(ms, e.tickHz)
	if err != nil {
		return err
	}
	p.rescueDue = e.elapsedTicks + uint64(ticks)
	e.combatEffect(EffectCastResolved, p.id, p, c.spell.ID, c.power)
	return nil
}

func (e *Engine) stepRescue(p *entity) {
	if p.rescueDue == 0 || p.rescueDue > e.elapsedTicks || p.change != nil {
		return
	}
	p.rescueDue = 0
	if err := e.travel(p, e.deathRuntime.Home); err != nil {
		e.combatEffect(EffectInterrupted, p.id, p, 7, 0)
	}
}
