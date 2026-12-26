package sim

import (
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

const maxPathExpansions = 96

type mobPath struct {
	route   []world.Vec3
	goal    world.Vec3
	blocked bool
	since   uint32
	ignored EntityID
	retry   uint32
}

// Mob movement samples both terrain and volume boundaries along the
// segment. No decision or cached path can authorize a later crossing.
func (e *Engine) passable(m *liveMob, from, to world.Vec3) bool {
	if !m.inLeash(to) || world.ValidatePosition(to) != nil {
		return false
	}
	dx, dz := to.X-from.X, to.Z-from.Z
	steps := max(1, int(math.Ceil(math.Hypot(dx, dz)/MaxCollisionStepMeters)))
	for i := 1; i <= steps; i++ {
		f := float64(i) / float64(steps)
		point := world.Vec3{X: from.X + dx*f, Y: from.Y, Z: from.Z + dz*f}
		if e.collision.SolidAt(point) || !e.mobAllowed(point) {
			return false
		}
	}
	return true
}

func towards(a, b world.Vec3, metres float64) world.Vec3 {
	dx, dz := b.X-a.X, b.Z-a.Z
	dist := math.Hypot(dx, dz)
	if dist <= metres {
		return world.Vec3{X: b.X, Y: a.Y, Z: b.Z}
	}
	scale := metres / dist
	return world.Vec3{X: a.X + scale*dx, Y: a.Y, Z: a.Z + scale*dz}
}

// Search a bounded, four-connected metre grid in the world cells.
// A straight connection from any visited node finishes the detour.
// Neighbor ordering is fixed and no diagonal can cut a solid corner.
func (e *Engine) detour(p *entity, goal world.Vec3) []world.Vec3 {
	type coord struct{ x, z int }
	type node struct {
		offset coord
		pos    world.Vec3
		parent int
	}
	frontier := []node{{pos: p.position, parent: -1}}
	seen := map[coord]bool{{}: true}
	for i := 0; i < len(frontier) && i < maxPathExpansions; i++ {
		e.population.stats.PathExpansions++
		n := frontier[i]
		if i != 0 && e.passable(p.mob, n.pos, goal) {
			var route []world.Vec3
			for j := i; j > 0; j = frontier[j].parent {
				route = append(route, frontier[j].pos)
			}
			slices.Reverse(route)
			return route
		}
		for _, d := range [...]coord{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
			next := coord{n.offset.x + d.x, n.offset.z + d.z}
			if seen[next] {
				continue
			}
			to := p.position
			to.X += float64(next.x)
			to.Z += float64(next.z)
			if !e.passable(p.mob, n.pos, to) {
				continue
			}
			seen[next] = true
			frontier = append(frontier, node{next, to, i})
		}
	}
	return nil
}

func (e *Engine) waypoint(p *entity, goal world.Vec3) (world.Vec3, bool) {
	path := &p.mob.path
	if distanceSquared(goal, path.goal) > 4 {
		path.route = nil
	}
	for len(path.route) > 0 && distanceSquared(path.route[0], p.position) < 1e-8 {
		path.route = path.route[1:]
	}
	if len(path.route) != 0 && e.passable(p.mob, p.position, path.route[0]) {
		return path.route[0], true
	}
	path.route = nil
	// Scan only the forward segment for long pursuits.
	ahead := towards(p.position, goal, 10)
	if e.passable(p.mob, p.position, ahead) {
		return ahead, true
	}
	path.goal = goal
	path.route = e.detour(p, ahead)
	if len(path.route) == 0 {
		return world.Vec3{}, false
	}
	return path.route[0], true
}

func (e *Engine) markBlocked(p *entity, tick uint32) {
	m := p.mob
	e.population.stats.BlockedMoves++
	if !m.path.blocked {
		m.path.blocked = true
		m.path.since = tick
	}
	if tick-m.path.since >= 15*uint32(e.tickHz) && m.ai.target != 0 {
		m.path.ignored = m.ai.target
		m.path.retry = tick + 15*uint32(e.tickHz)
		m.ai.target = 0
		m.ai.goal = m.home
		m.ai.activity = MobReturning
		m.path.blocked = false
		m.path.route = nil
		e.population.stats.Abandoned++
	}
}
func (e *Engine) mobMove(p *entity, tick uint32, decision mobDecision) {
	if p.condition("spider_web", tick) != nil {
		return
	}
	m := p.mob
	if !decision.move {
		if p.speed != 0 && (m.ai.activity == MobFighting || m.ai.activity == MobWaiting || m.ai.activity == MobCasting || m.ai.activity == MobDefeated) {
			e.emitMobMovement(p, tick, 0, false, false)
		}
		return
	}
	speed := 4
	if m.slot.profile.Flags&MobSlow != 0 {
		speed = 2
	}
	if m.slot.profile.Flags&MobFast != 0 {
		speed = 6
	}
	step := float64(speed) * float64(mobInterval(150, e.tickHz)) / float64(e.tickHz)
	dest, ok := e.waypoint(p, m.ai.goal)
	if !ok {
		e.markBlocked(p, tick)
		if p.speed != 0 {
			e.emitMobMovement(p, tick, 0, true, false)
		}
		return
	}
	next := towards(p.position, dest, step)
	if next == p.position {
		if m.ai.target != 0 {
			e.markBlocked(p, tick)
		}
		if p.speed != 0 {
			e.emitMobMovement(p, tick, 0, false, false)
		}
		return
	}
	previous := p.position
	if !e.passable(m, previous, next) {
		m.path.route = nil
		e.markBlocked(p, tick)
		return
	}
	if !e.installMobPosition(p, next) {
		e.markBlocked(p, tick)
		e.emitMobMovement(p, tick, 0, false, true)
		return
	}
	m.path.blocked = false
	angle := math.Atan2(next.X-previous.X, previous.Z-next.Z)
	p.yaw = uint16(int(math.Round(angle*4096/(2*math.Pi))) & int(MaxYaw))
	e.emitMobMovement(p, tick, uint8(speed*10), false, false)
}

func (e *Engine) installMobPosition(p *entity, next world.Vec3) bool {
	cell, err := world.CellForPosition(next)
	if err != nil {
		return false
	}
	if cell == p.cell {
		p.position = next
		return true
	}
	tok, err := e.registry.beginHandoff(p.id, OwnerRef{Cell: p.cell, Generation: p.generation}, cell, next)
	if err != nil {
		return false
	}
	if _, err = e.registry.commitHandoff(tok); err != nil {
		e.registry.abortHandoff(p.id)
		return false
	}
	return true
}
func (e *Engine) emitMobMovement(p *entity, tick uint32, speed uint8, blocked, handoff bool) {
	update := e.finalize(p, tick, speed, blocked, handoff)
	if e.movement != nil {
		e.movement.OnMovement(update)
	}
}
