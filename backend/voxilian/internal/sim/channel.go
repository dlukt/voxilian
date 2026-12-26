package sim

import "github.com/dlukt/voxilian/internal/world"

func (e *Engine) channel(id EntityID) *areaSpell {
	for _, a := range e.areas.sources[id] {
		if a.period != 0 {
			return a
		}
	}
	return nil
}

func (e *Engine) stopChannel(id EntityID) {
	if a := e.channel(id); a != nil {
		e.endArea(a)
	}
}

func (e *Engine) startChannel(p *entity, c *pendingCast) (*areaSpell, error) {
	s := c.spell
	if !p.isPlayer || p.lifeState != PlayerLifeAlive || p.changeError() != nil || s.Drain <= 0 || s.DrainMS <= 0 || e.channel(p.id) != nil {
		return nil, ErrActionDenied
	}
	interval, err := CastTicks(s.DrainMS, e.tickHz)
	if err != nil || interval <= 0 || interval >= 1<<31 {
		return nil, ErrInvalidCastTiming
	}
	a, err := e.startArea(p, c, 0)
	if err != nil {
		return nil, err
	}
	a.period = uint32(interval)
	a.next = a.start + a.period
	if s.ritualGoal() == 0 {
		e.combatEffect(EffectCastResolved, p.id, p, s.ID, c.power)
	}
	return a, nil
}

// Never debit an uncommitted player image. A due channel immediately
// stops helping occupants, then pays once from the reconciled state.
func (e *Engine) serviceChannel(a *areaSpell, tick uint32) {
	p, err := e.registry.lookup(a.source)
	if err != nil || p.lifeState != PlayerLifeAlive || p.vitals.HP <= 0 || p.recoveryRequired || a.spell.song() && p.instrument() == 0 ||
		distanceSquared(a.center, p.position) > float64(a.radius*a.radius) || e.collision.VolumeFlagsAt(p.position)&world.NoMagic != 0 {
		e.endArea(a)
		return
	}
	if a.ritual != nil && !e.ritualContact(a, p) {
		e.endArea(a)
		return
	}
	if !slotDue(a.next, tick) {
		return
	}
	if p.change != nil {
		a.suspended = true
		return
	}
	if p.vitals.Mana < a.spell.Drain {
		e.endArea(a)
		return
	}
	if a.spell.Effect == "crystalize_mana" {
		err = e.chargeCrystal(p, a)
	} else {
		_, _, err = e.PlayerLoseMana(p.id, a.spell.Drain)
	}
	if err != nil {
		e.endArea(a)
		return
	}
	if a.ritual != nil {
		a.ritual.charge = min(a.ritual.spell.ritualGoal(), a.ritual.charge+min(4, max(1, (a.power+1)/25)))
	}
	a.suspended = false
	a.next = tick + a.period
}
