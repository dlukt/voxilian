package sim

import "github.com/dlukt/voxilian/internal/world"

type weatherExposure struct {
	field *areaSpell
	last  uint64
}
type weatherState struct{ heat, sand weatherExposure }

// A field's center is fixed. Check protections and the live origin
// again, as the source may since have moved behind cover or into town.
func (e *Engine) weatherAt(b *entity, key string) (*areaSpell, *entity, bool) {
	f := e.roomAt(b, key)
	if f == nil || !b.isPlayer || b.durable == nil || b.lifeState != PlayerLifeAlive || b.vitals.HP <= 0 || b.recoveryRequired {
		return nil, nil, false
	}
	a, err := e.registry.lookup(f.source)
	if err != nil {
		return nil, nil, false
	}
	if a.mob != nil {
		d2 := distanceSquared(a.position, b.position)
		if a.mob.hp <= 0 || !e.canPursue(a, b) || d2 > float64(f.radius*f.radius) || e.collision.VolumeFlagsAt(a.position)&world.NoMagic != 0 || !e.clearSight(a.position, b.position, d2) {
			return nil, nil, false
		}
		return f, a, false
	}
	if !a.isPlayer || a.lifeState != PlayerLifeAlive || a.recoveryRequired || a.vitals.HP <= 0 {
		return nil, nil, false
	}
	if a == b {
		if !e.hostileFieldAllowed(b) {
			return nil, nil, false
		}
		return f, a, false
	}
	check, err := e.checkTarget(a, b, TargetCheck{Magic: true, Hostile: true, Reach: f.radius})
	if err != nil || !check.ClearSight {
		return nil, nil, false
	}
	return f, a, check.Unlawful
}

func (e *Engine) startWeather(f *areaSpell) {
	for _, p := range e.nearby(f.center, float64(f.radius)) {
		if p.isPlayer && e.covers(f, p) {
			e.stepWeather(p)
		}
	}
}

func (e *Engine) stepWeather(p *entity) {
	if p.weather.heat.field == nil && p.weather.sand.field == nil && len(e.areas.cells[p.cell]) == 0 {
		return
	}
	e.weatherContact(p, "heat", &p.weather.heat)
	e.weatherContact(p, "sandstorm", &p.weather.sand)
}

func (e *Engine) weatherContact(p *entity, key string, w *weatherExposure) {
	f, a, unlawful := e.weatherAt(p, key)
	entered := w.field != f
	w.field = f
	if f == nil || w.last == e.elapsedTicks+1 || p.change != nil || a.change != nil {
		return
	}
	age := e.CurrentTick() - f.start
	period := uint32(10 * e.tickHz)
	if key == "heat" {
		period = uint32((170 - f.power) / 10 * e.tickHz)
	}
	if entered {
		if key == "heat" && age == 0 {
			return
		}
	} else if age == 0 || age%period != 0 || age+period >= f.duration {
		return
	}
	w.last = e.elapsedTicks + 1
	hit := pendingCast{spell: f.spell, power: f.power, unlawful: unlawful}
	if key == "heat" {
		if l, err := e.loadout(p); err == nil && l.heat > 0 {
			_, _ = e.areaHit(a, p, &hit, l.heat, DamageSignature{Spell: uint32(ResistSpellAll | ResistSpellFire)})
		}
		return
	}
	power := f.power
	if entered {
		power = 0
	}
	if err := e.routeEffect(a, p, func(target *entity) error {
		_, err := e.PlayerApplyExertion(target.id, int64((1+power/10)*10000), false)
		return err
	}); err != nil {
		return
	}
	if p.vitals.HP > 1 {
		_, _ = e.areaHit(a, p, &hit, 1+power/30, DamageSignature{Spell: uint32(ResistSpellAll)})
	}
}
