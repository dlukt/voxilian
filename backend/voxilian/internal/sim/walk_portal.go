package sim

import "github.com/dlukt/voxilian/internal/world"

// A portal fires on the first outside-to-inside collision sample.
// LeaveHold has a separate durable, occupancy-based rule.
func (e *Engine) enteredGate(p *entity, previous, candidate world.Vec3) (world.Vec3, bool) {
	if !p.isPlayer || p.lifeState != PlayerLifeAlive || p.pendingDeath != nil {
		return world.Vec3{}, false
	}
	w, ok := e.collision.(world.WorldSource)
	if !ok {
		return world.Vec3{}, false
	}
	dest, ok := w.PortalAt(candidate)
	if !ok || w.VolumeFlagsAt(candidate)&world.Underworld != 0 || w.VolumeFlagsAt(dest)&world.Underworld != 0 {
		return world.Vec3{}, false
	}
	if prior, ok := w.PortalAt(previous); ok && prior == dest {
		return world.Vec3{}, false
	}
	return dest, true
}

func (e *Engine) crossGate(p *entity, dest world.Vec3, speed uint8, tick uint32) MovementUpdate {
	if e.collision.SolidAt(dest) {
		return e.finalize(p, tick, 0, true, false)
	}
	if err := e.placeRemap(p, dest); err != nil {
		return e.finalize(p, tick, 0, false, true)
	}
	e.breakTrance(p)
	e.validateTrade(p.id)
	e.chargeMovement(p, speed, tick)
	u := e.finalize(p, tick, speed, false, false)
	if u.VolumeFlags&(world.NoCombat|world.Sanctuary|world.SafeDeath) == 0 {
		p.actedSinceEntry = false
	}
	u.Remapped = true
	return u
}
