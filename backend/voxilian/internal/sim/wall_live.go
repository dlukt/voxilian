package sim

import (
	"maps"
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

type wallElement struct {
	id                            EntityID
	center                        world.Vec3
	kind                          WallDamageKind
	active, square                bool
	dx, dz                        float64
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
func (e *Engine) wallEvent(w wallElement, removed bool) {
	if e.worldEvents != nil {
		e.worldEvents(WorldEvent{Entity: w.id, Kind: KindWall, Proto: w.cast.spell.ID, Position: w.center, Tick: e.CurrentTick(), Removed: removed})
	}
}
func (e *Engine) endWalls(id EntityID) {
	elements := e.walls[id]
	delete(e.walls, id)
	for _, w := range elements {
		e.retirePoint(w)
	}
}

func squareFormation(center world.Vec3, ring, active bool) []wallElement {
	points := make([]wallElement, 0, 9)
	for x := -1; x <= 1; x++ {
		for z := -1; z <= 1; z++ {
			if ring && x == 0 && z == 0 {
				continue
			}
			p := center
			p.X += float64(x)
			p.Z += float64(z)
			points = append(points, wallElement{center: p, active: active, square: true})
		}
	}
	return points
}

func wallShape(a, b *entity, effect string, power int) []wallElement {
	if effect == "spore_burst" {
		return sporeShape(a.position, sporeRadius(power))
	}
	if effect == "ring_of_flames" {
		return squareFormation(b.position, true, true)
	}
	dx, dz, _ := heldDirectionVector(MoveDirForward, a.yaw)
	switch effect {
	case "spider_web", "poison_fog", "fog":
		center := a.position
		center.X += 2 * dx
		center.Z += 2 * dz
		return squareFormation(center, false, effect != "fog")
	}
	if effect == "bramble_wall" {
		points := make([]wallElement, 0, 5)
		for offset := -2; offset <= 2; offset++ {
			p := a.position
			p.X += dx - dz*float64(offset)
			p.Z += dz + dx*float64(offset)
			points = append(points, wallElement{center: p, active: true, square: true, dx: dx, dz: dz})
		}
		return points
	}
	points := make([]wallElement, 0, 9)
	for offset := -4; offset <= 4; offset++ {
		p := a.position
		p.X += dx*2 - dz*float64(offset)
		p.Z += dz*2 + dx*float64(offset)
		points = append(points, wallElement{center: p, active: offset%2 == 0})
	}
	return points
}

func (w *wallElement) contains(p world.Vec3) bool {
	if w.cast.spell.Effect == "spore_burst" {
		r := sporeRadius(w.cast.power)
		return distanceSquared(w.center, p) <= float64(r*r)
	}
	if !w.square {
		return distanceSquared(w.center, p) <= 1
	}
	x, z := p.X-w.center.X, p.Z-w.center.Z
	if w.dx != 0 || w.dz != 0 {
		x, z = x*w.dx+z*w.dz, z*w.dx-x*w.dz
	}
	return x >= -0.5 && x < 0.5 && z >= -0.5 && z < 0.5 && math.Abs(p.Y-w.center.Y) <= 1
}

func (e *Engine) wallLifetime(w wallElement) (int, error) {
	switch w.cast.spell.Effect {
	case "spore_burst":
		return min(200, max(30, 2*w.cast.power)) * 1000, nil
	case "bramble_wall":
		return RollWallLifetimeMs(e.rng, min(270, 3*w.cast.power+45))
	case "spider_web", "poison_fog", "fog":
		return e.fogLifetime(w.cast.spell.Effect, w.cast.power)
	}
	base, err := WallBaseLifetimeSeconds(w.kind, w.cast.power)
	if err != nil {
		return 0, err
	}
	return RollWallLifetimeMs(e.rng, base)
}

func (e *Engine) castWall(a, b *entity, c *pendingCast) error {
	kind := WallFire
	switch c.spell.Effect {
	case "lightning_wall":
		kind = WallLightning
	case "illusion_wall":
		kind = WallIllusionaryFire
	}
	blocked := world.NoMagic
	if c.spell.Harmful {
		blocked |= world.NoCombat
	}
	elements := wallShape(a, b, c.spell.Effect, c.power)
	valid := elements[:0]
	for _, w := range elements {
		p := w.center
		if world.ValidatePosition(p) != nil || e.collision.VolumeFlagsAt(p)&blocked != 0 || e.collision.SolidAt(p) || !e.clearSight(a.position, p, distanceSquared(a.position, p)) {
			continue
		}
		w.kind, w.cast, w.born = kind, *c, e.CurrentTick()
		ms, err := e.wallLifetime(w)
		if err != nil {
			return err
		}
		ticks, _ := CastTicks(ms, e.tickHz)
		w.lifetime = uint32(ticks)
		if w.active {
			w.affected = make(map[EntityID]bool)
			e.newPeriod(&w, w.born)
		}
		valid = append(valid, w)
	}
	if len(valid) == 0 || c.spell.Effect == "spore_burst" && !valid[0].active {
		return ErrActionDenied
	}
	if e.registry.nextEntityID == 0 || math.MaxUint64-uint64(e.registry.nextEntityID) < uint64(len(valid)-1) {
		return ErrEntityIDExhausted
	}
	if e.walls == nil {
		e.walls = make(map[EntityID][]wallElement)
	}
	e.endWalls(a.id)
	for i := range valid {
		if c.spell.Effect == "bramble_wall" {
			if err := e.growBramble(a, &valid[i]); err != nil {
				for _, w := range valid[:i] {
					e.retirePoint(w)
				}
				return err
			}
			continue
		}
		valid[i].id = e.registry.nextEntityID
		e.registry.nextEntityID++
		e.wallEvent(valid[i], false)
	}
	e.walls[a.id] = valid
	e.combatEffect(EffectCastResolved, a.id, b, c.spell.ID, 0)
	return nil
}

// Scan occupants once after movement, including stationary targets at
// a cycle boundary. One affected set covers both cases for each point.
func (e *Engine) stepWalls(tick uint32) {
	for _, id := range slices.Sorted(maps.Keys(e.walls)) {
		a, err := e.registry.lookup(id)
		if err != nil || a.lifeState != PlayerLifeAlive {
			e.endWalls(id)
			continue
		}
		elements := slices.DeleteFunc(e.walls[id], func(w wallElement) bool {
			if w.cast.spell.Effect == "bramble_wall" {
				if _, err := e.registry.lookup(w.id); err != nil {
					return true
				}
			}
			if tick-w.born < w.lifetime {
				return false
			}
			e.retirePoint(w)
			return true
		})
		if len(elements) == 0 {
			delete(e.walls, id)
			continue
		}
		e.walls[id] = elements
		if a.changeError() != nil || elements[0].cast.spell.Effect == "fog" {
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
				if a == b || b.bramble() || w.affected[b.id] || !w.contains(b.position) {
					continue
				}
				if !w.triggered(b, tick) {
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
				reach := 1
				if w.cast.spell.Effect == "spore_burst" {
					reach = sporeRadius(w.cast.power)
				} else if w.square {
					reach = 2
				}
				check, err := e.checkTarget(&origin, b, TargetCheck{Reach: reach, Hostile: true, Magic: true})
				if err != nil || !check.ClearSight {
					continue
				}
				local := w.cast
				local.unlawful = check.Unlawful
				switch local.spell.Effect {
				case "spore_burst":
					if err := e.tryHold(a, b, 1000*(5+reach), 0); err == nil && local.unlawful {
						a.durable.Flags |= FlagOutlaw
					}
					continue
				case "bramble_wall":
					e.scratch(a, b, &local)
					continue
				case "spider_web":
					e.bindWeb(a, b, &local)
					continue
				case "poison_fog":
					e.poisonFog(a, b, &local)
					continue
				}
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
				if local.spell.Effect == "ring_of_flames" {
					limit = min(20, max(1, local.power/5))
				}
				roll, err := RollOrdinaryWallDamage(e.rng, w.kind, limit)
				if err == nil {
					_, _ = e.areaHit(a, b, &local, roll.RawDamage, roll.Signature)
				}
			}
		}
	}
}

func (p *entity) bramble() bool {
	return p.mob != nil && p.mob.summon != nil && p.mob.summon.kind == "bramble_wall"
}

func (e *Engine) retirePoint(w wallElement) {
	if w.cast.spell.Effect == "bramble_wall" {
		// A defeated plant has already sent its one retirement event.
		_ = e.RemoveEntity(w.id)
	} else {
		e.wallEvent(w, true)
	}
}

func (e *Engine) canGrow(owner EntityID) bool {
	if e.population == nil {
		return false
	}
	occupied := len(e.population.slots) + e.population.temporary
	for _, w := range e.walls[owner] {
		if w.cast.spell.Effect == "bramble_wall" {
			if _, err := e.registry.lookup(w.id); err == nil {
				occupied--
			}
		}
	}
	return occupied+5 <= MaxPopulation
}

// Plants are transient combatants. A normal attack can remove them
// early, using the same public identity as the wall point.
func (e *Engine) growBramble(owner *entity, w *wallElement) error {
	proto := MobProfile{ID: w.cast.spell.ID, Level: 1, Difficulty: 1, Flags: MobImmobile | MobNoAdvancement | MobWebImmune}
	slot := &spawnSlot{profile: &proto, disc: SpawnDisc{Center: w.center}}
	binding := &summons{kind: "bramble_wall", owner: owner.id}
	p, err := e.activateMob(slot, w.center, e.CurrentTick(), binding)
	if err != nil {
		return err
	}
	hp := max(10, min(50, w.cast.power/2))
	p.mob.hp, p.mob.maxHP = hp, hp
	w.id = p.id
	owner.followers = append(owner.followers, p.id)
	e.population.temporary++
	return nil
}

func (e *Engine) scratch(a, b *entity, c *pendingCast) {
	damage, err := rollBounded(e.rng, 0, min(5, c.power/15))
	if err == nil && damage > 0 {
		_, _ = e.areaHit(a, b, c, damage, DamageSignature{Weapon: uint32(ResistWeaponSlash)})
	}
}
