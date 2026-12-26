package sim

import (
	"math"

	"github.com/dlukt/voxilian/internal/world"
)

type MobActivity uint8

const (
	MobWaiting MobActivity = iota
	MobWandering
	MobPursuing
	MobFighting
	MobFleeing
	MobRegrouping
	MobReturning
	MobCasting
	MobDefeated
)

type mobBrain struct {
	fearOf                         EntityID
	fearUntil                      uint64
	activity                       MobActivity
	target                         EntityID
	chaseDue, wanderDue, attackDue uint32
	goal                           world.Vec3
}
type mobDecision struct {
	move, attack bool
	target       *entity
}

func mobInterval(ms, hz int) uint32 { return uint32((ms*hz + 999) / 1000) }
func newBrain(id EntityID, tick uint32, hz int) mobBrain {
	stagger := func(ms int) uint32 { return tick + 1 + uint32((uint64(id)-1)%uint64(mobInterval(ms, hz))) }
	return mobBrain{chaseDue: stagger(150), wanderDue: stagger(1500), attackDue: stagger(1000)}
}

func (e *Engine) mobAllowed(pos world.Vec3) bool {
	return e.collision.VolumeFlagsAt(pos)&(world.NoCombat|world.NoMobCombat) == 0
}

func (m *liveMob) inLeash(pos world.Vec3) bool {
	radius := float64(m.slot.disc.Radius + 32)
	return distanceSquared(m.slot.disc.Center, pos) <= radius*radius
}
func (e *Engine) canPursue(p, b *entity) bool {
	return b != nil && b.isPlayer && p.mob.summon.permits(b.id) && b.lifeState == PlayerLifeAlive && b.vitals.HP > 0 && b.durable != nil &&
		!b.recoveryRequired && b.condition("feign_death", e.CurrentTick()) == nil && !e.preventsMobCombat(p) && !e.preventsMobCombat(b) && !p.blinded(e.CurrentTick()) && p.mob.inLeash(b.position) && e.mobAllowed(p.position) && e.mobAllowed(b.position)
}

func (e *Engine) chooseEnemy(p *entity) *entity {
	m := p.mob
	proto := m.slot.profile
	flags := proto.Flags
	if flags&(MobAggressive|MobKarmaAggro|MobHyperAggro|MobGuard) == 0 || len(e.registry.characters) == 0 {
		return nil
	}
	sight := 16.0
	if flags&MobHyperAggro != 0 {
		sight = 32
	}
	var best *entity
	bestScore := math.Inf(1)
	for _, candidate := range e.nearby(p.position, sight) {
		if m.path.ignored == candidate.id && !slotDue(m.path.retry, e.CurrentTick()) {
			continue
		}
		if !e.canPursue(p, candidate) || candidate.change != nil {
			continue
		}
		if flags&MobGuard != 0 && candidate.durable.Flags&FlagMurderer == 0 {
			continue
		}
		if flags&MobKarmaAggro != 0 && int64(candidate.durable.Karma)*int64(proto.Karma) >= 0 {
			continue
		}
		d2 := distanceSquared(p.position, candidate.position)
		score := d2
		if flags&MobWizardKiller != 0 && candidate.trance != nil {
			score -= sight*sight + 1
		}
		if score > bestScore || score == bestScore && candidate.id >= best.id || !e.clearSight(p.position, candidate.position, d2) {
			continue
		}
		best, bestScore = candidate, score
	}
	return best
}

func (e *Engine) retaliate(p, attacker *entity) {
	m := p.mob
	if !e.canPursue(p, attacker) {
		return
	}
	if m.ai.target == 0 || m.slot.profile.Flags&MobSwitch != 0 {
		m.ai.target = attacker.id
	}
}

func (e *Engine) ally(p *entity) *entity {
	var best *entity
	dist := math.Inf(1)
	for _, ally := range e.nearby(p.position, 16) {
		if ally == p || ally.mob == nil || ally.mob.hp < 1 || !ally.mob.slot.profile.Hostile() || !p.mob.inLeash(ally.position) {
			continue
		}
		d2 := distanceSquared(p.position, ally.position)
		if d2 < dist || d2 == dist && ally.id < best.id {
			dist, best = d2, ally
		}
	}
	return best
}

func away(a, b world.Vec3) world.Vec3 {
	x, z := a.X-b.X, a.Z-b.Z
	if x == 0 && z == 0 {
		x = 1
	}
	scale := 4 / math.Hypot(x, z)
	return world.Vec3{X: a.X + scale*x, Y: a.Y, Z: a.Z + scale*z}
}

func (e *Engine) combatGoal(p, b *entity) (MobActivity, world.Vec3) {
	if e.afraidOf(p.mob, b) {
		return MobFleeing, away(p.position, b.position)
	}
	m := p.mob
	flags := m.slot.profile.Flags
	if m.hp*4 <= m.maxHP {
		if flags&MobRegroup != 0 {
			if ally := e.ally(p); ally != nil && distanceSquared(p.position, ally.position) > 4 {
				return MobRegrouping, ally.position
			}
		}
		if flags&MobFlee != 0 {
			return MobFleeing, away(p.position, b.position)
		}
	}
	d2 := distanceSquared(p.position, b.position)
	if flags&MobOptimalRange != 0 {
		if d2 < 16 {
			return MobFleeing, away(p.position, b.position)
		}
		if d2 <= 64 {
			return MobFighting, p.position
		}
	}
	if d2 <= 4 && e.clearSight(p.position, b.position, d2) {
		return MobFighting, p.position
	}
	return MobPursuing, b.position
}

func (e *Engine) wanderGoal(p *entity) (MobActivity, world.Vec3) {
	m := p.mob
	disc := m.slot.disc
	if distanceSquared(p.position, disc.Center) > float64(disc.Radius*disc.Radius) {
		return MobReturning, m.home
	}
	if disc.Radius == 0 {
		return MobWaiting, p.position
	}
	// Sample a point within the authored disc. Eight attempts followed
	// by home bound work even under adversarial deterministic streams.
	for range 8 {
		x, _ := rollBounded(e.rng, -disc.Radius, disc.Radius)
		z, _ := rollBounded(e.rng, -disc.Radius, disc.Radius)
		if x*x+z*z <= disc.Radius*disc.Radius {
			goal := disc.Center
			goal.X += float64(x)
			goal.Z += float64(z)
			return MobWandering, goal
		}
	}
	return MobReturning, m.home
}

func (e *Engine) decideMob(p *entity, tick uint32) mobDecision {
	m := p.mob
	ai := &m.ai
	proto := m.slot.profile
	if !proto.Hostile() || m.hp <= 0 {
		return mobDecision{}
	}
	chase, wander, attack := e.mobDeadlines(m, tick)
	if !chase && !wander && !attack {
		return mobDecision{}
	}
	if p.trance != nil {
		return mobDecision{}
	}
	if p.blinded(tick) {
		ai.target = 0
		if wander {
			ai.activity, ai.goal = e.wanderGoal(p)
		}
		moving := ai.activity == MobWandering || ai.activity == MobReturning
		return mobDecision{move: chase && moving && proto.Flags&MobImmobile == 0}
	}
	var enemy *entity
	if ai.target != 0 {
		enemy, _ = e.registry.lookup(ai.target)
		if !e.canPursue(p, enemy) {
			enemy = nil
			ai.target = 0
			ai.activity = MobReturning
			ai.goal = m.home
		}
	}
	if chase && (enemy == nil || proto.Flags&MobSwitch != 0) {
		if pick := e.chooseEnemy(p); pick != nil {
			enemy = pick
			ai.target = pick.id
		}
	}
	if enemy != nil {
		ai.activity, ai.goal = e.combatGoal(p, enemy)
	} else if ai.activity == MobReturning && distanceSquared(p.position, m.home) > 0.25 {
		ai.goal = m.home
	} else if wander {
		ai.activity, ai.goal = e.wanderGoal(p)
	} else if ai.activity != MobWandering {
		ai.activity = MobWaiting
	}
	moving := ai.activity != MobFighting && ai.activity != MobWaiting && proto.Flags&MobImmobile == 0
	allowed := enemy != nil && enemy.change == nil && ai.activity != MobFleeing && ai.activity != MobRegrouping
	return mobDecision{target: enemy, move: moving && chase, attack: attack && allowed}
}

func (e *Engine) mobDeadlines(m *liveMob, tick uint32) (bool, bool, bool) {
	ai := &m.ai
	chase, wander, attack := slotDue(ai.chaseDue, tick), slotDue(ai.wanderDue, tick), slotDue(ai.attackDue, tick)
	if !chase && !wander && !attack {
		return false, false, false
	}
	stats := &e.population.stats
	if chase {
		ai.chaseDue = tick + mobInterval(150, e.tickHz)
		stats.ChaseDecisions++
	}
	if wander {
		ai.wanderDue = tick + mobInterval(1500, e.tickHz)
		stats.WanderDecisions++
	}
	if attack {
		ai.attackDue = tick + uint32(e.tickHz)
		stats.AttackDecisions++
	}
	return chase, wander, attack
}
