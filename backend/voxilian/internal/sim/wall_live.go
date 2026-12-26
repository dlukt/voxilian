package sim

import (
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

type wallElement struct {
	center                        world.Vec3
	kind                          WallDamageKind
	active                        bool
	cast                          pendingCast
	born, lifetime, cycle, period uint32
	affected                      map[EntityID]bool
}

func (e *Engine) newPeriod(w *wallElement, tick uint32) {
	clear(w.affected)
	ms, _ := RollWallPeriodMs(e.rng)
	ticks, _ := CastTicks(ms, e.tickHz)
	w.cycle, w.period = tick, uint32(ticks)
}
func (e *Engine) castWall(a *entity, c *pendingCast) error {
	kind := WallFire
	switch c.spell.Effect {
	case "lightning_wall":
		kind = WallLightning
	case "illusion_wall":
		kind = WallIllusionaryFire
	}
	base, err := WallBaseLifetimeSeconds(kind, c.power)
	if err != nil {
		return err
	}
	dx, dz, _ := heldDirectionVector(MoveDirForward, a.yaw)
	elements := make([]wallElement, 0, 9)
	for offset := -4; offset <= 4; offset++ {
		p := a.position
		p.X += dx*2 - dz*float64(offset)
		p.Z += dz*2 + dx*float64(offset)
		if e.collision.VolumeFlagsAt(p)&(world.NoCombat|world.NoMagic) != 0 || !e.clearSight(a.position, p, distanceSquared(a.position, p)) {
			continue
		}
		ms, err := RollWallLifetimeMs(e.rng, base)
		if err != nil {
			return err
		}
		ticks, _ := CastTicks(ms, e.tickHz)
		w := wallElement{center: p, kind: kind, active: offset%2 == 0, cast: *c, born: e.CurrentTick(), lifetime: uint32(ticks)}
		if w.active {
			w.affected = make(map[EntityID]bool)
			e.newPeriod(&w, w.born)
		}
		elements = append(elements, w)
	}
	if len(elements) == 0 {
		return ErrActionDenied
	}
	if e.walls == nil {
		e.walls = make(map[EntityID][]wallElement)
	}
	e.walls[a.id] = elements
	e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, 0)
	return nil
}

// Scan occupants once after movement, including stationary targets at
// a cycle boundary. One affected set covers both cases for each point.
func (e *Engine) stepWalls(tick uint32) {
	for _, id := range slices.Sorted(maps.Keys(e.walls)) {
		a, err := e.registry.lookup(id)
		if err != nil || a.lifeState != PlayerLifeAlive {
			delete(e.walls, id)
			continue
		}
		elements := slices.DeleteFunc(e.walls[id], func(w wallElement) bool { return tick-w.born >= w.lifetime })
		if len(elements) == 0 {
			delete(e.walls, id)
			continue
		}
		e.walls[id] = elements
		if a.changeError() != nil {
			continue
		}
		nearby := e.nearby(elements[0].center, 9)
		for i := range elements {
			w := &elements[i]
			if !w.active {
				continue
			}
			if tick-w.cycle >= w.period {
				e.newPeriod(w, tick)
			}
			for _, b := range nearby {
				if a == b || w.affected[b.id] || distanceSquared(w.center, b.position) > 1 {
					continue
				}
				w.affected[b.id] = true
				if b.isPlayer && !b.actedSinceEntry {
					continue
				}
				if _, err := e.combatTarget(b.id); err != nil {
					continue
				}
				origin := *a
				origin.position = w.center
				check, err := e.checkTarget(&origin, b, TargetCheck{Reach: 1, Hostile: true, Magic: true})
				if err != nil || !check.ClearSight {
					continue
				}
				local := w.cast
				local.unlawful = check.Unlawful
				if w.kind == WallIllusionaryFire {
					hit, err := RollIllusionaryWall(e.rng, b.illusionVictim(), local.power)
					if err == nil && hit.Eligible {
						if local.unlawful {
							a.durable.Flags |= FlagOutlaw
						}
						_ = e.applyIllusion(a, b, &local, hit.RawLoss, hit.DurationMs)
					}
					continue
				}
				limit, err := WallMaxDamage(w.kind, local.power)
				if err != nil {
					continue
				}
				roll, err := RollOrdinaryWallDamage(e.rng, w.kind, limit)
				if err == nil {
					_, _ = e.areaHit(a, b, &local, roll.RawDamage, roll.Signature)
				}
			}
		}
	}
}
