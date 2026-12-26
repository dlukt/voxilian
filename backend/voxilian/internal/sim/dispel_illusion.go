package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"maps"
	"slices"
)

func (e *Engine) dispelIllusion(a *entity, c *pendingCast) error {
	chance := min(99, max(10, c.power))
	roll := func() bool { r, _ := RollD100(e.rng); return r <= chance }
	reaches := func(pos world.Vec3) bool {
		d := distanceSquared(a.position, pos)
		return d <= 400 && e.collision.VolumeFlagsAt(pos)&world.NoMagic == 0 && e.clearSight(a.position, pos, d)
	}
	flags := e.collision.VolumeFlagsAt(a.position)
	for _, p := range e.nearby(a.position, 20) {
		if p.changeError() != nil || !reaches(p.position) {
			continue
		}
		if p.mob != nil {
			if p.mob.defeat != nil || p.mob.hp <= 0 {
				continue
			}
			if p.mob.summon != nil && p.mob.slot.profile.Flags&MobIllusion != 0 && roll() {
				_ = e.RemoveEntity(p.id)
				continue
			}
		} else if !p.isPlayer || p.durable == nil || p.lifeState != PlayerLifeAlive || p.vitals.HP <= 0 || p.portalInFlight {
			continue
		} else if a != p && ((flags|e.collision.VolumeFlagsAt(p.position))&world.NoPK != 0 || !PKEligible(p.vitals.BaseMaxHP, p.durable.Flags)) {
			continue
		}
		e.removeIllusions(p, roll)
	}
	for _, owner := range slices.Sorted(maps.Keys(e.walls)) {
		walls := slices.DeleteFunc(e.walls[owner], func(w wallElement) bool {
			if w.kind != WallIllusionaryFire || !reaches(w.center) || !roll() {
				return false
			}
			e.retirePoint(w)
			return true
		})
		if len(walls) == 0 {
			delete(e.walls, owner)
		} else {
			e.walls[owner] = walls
		}
	}
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, c.power)
	return nil
}

func (e *Engine) removeIllusions(p *entity, roll func() bool) {
	tick := e.CurrentTick()
	for _, key := range slices.Sorted(maps.Keys(p.conditions)) {
		t := p.condition(key, tick)
		if t == nil || !(t.spell.School == 5 || key == "fade" || key == "invisibility") {
			continue
		}
		if roll() {
			e.endCondition(p, key, tick)
		}
	}
	p.refreshAttributes(tick)
	// Feign Death is both a channel and a defense condition. Roll once.
	if ch := e.channel(p.id); ch != nil && ch.spell.personalChannel() && ch.spell.Effect != "feign_death" && roll() {
		e.endArea(ch)
	}
	for i := range p.illusions {
		if roll() {
			p.illusions[i].duration = 0
		}
	}
	e.stepIllusions(p, tick)
	if p.forget != nil && roll() {
		e.releaseForget(p)
	}
}
