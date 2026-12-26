package sim

import (
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// Transient creatures share the normal brain, movement and visibility
// paths. They never enter a permanent disc or the loot worker.
type summonSpec struct {
	original                 EntityID
	health                   int
	kind                     string
	proto                    uint16
	position                 world.Vec3
	target                   EntityID
	duration                 uint32
	level, difficulty, karma int
}
type summons struct {
	original      EntityID
	next          uint64
	health        int
	owner, target EntityID
	kind          string
	ends          uint64
}

func (e *Engine) summonReady(p *entity, spec summonSpec) bool {
	if e.population == nil || len(e.population.slots)+e.population.temporary >= MaxPopulation || e.registry.nextEntityID == 0 ||
		p == nil || !p.isPlayer || p.lifeState != PlayerLifeAlive || p.changeError() != nil || spec.kind == "" {
		return false
	}
	proto := e.population.profiles[spec.proto]
	if proto == nil || !proto.Hostile() {
		return false
	}
	if _, err := world.CellForPosition(spec.position); err != nil {
		return false
	}
	return !e.collision.SolidAt(spec.position) && e.mobAllowed(spec.position)
}

func (e *Engine) spawnSummon(p *entity, spec summonSpec) (*entity, error) {
	if !e.summonReady(p, spec) {
		return nil, ErrActionDenied
	}
	proto := *e.population.profiles[spec.proto]
	proto.Spawns, proto.Loot, proto.LootTID = nil, nil, ""
	proto.Flags |= MobNoAdvancement
	if spec.kind == "apparition" {
		proto.Flags &^= mobBossControls | mobMissiles | MobRevenant
		proto.Flags |= MobIllusion
		proto.Spells, proto.Exposures = nil, nil
		proto.EnchantChance, proto.EnchantStrength = 0, 0
	}
	if spec.level != 0 {
		proto.Level, proto.Difficulty, proto.Karma = spec.level, spec.difficulty, spec.karma
	}
	if err := proto.Validate(); err != nil {
		return nil, err
	}
	slot := &spawnSlot{profile: &proto, disc: SpawnDisc{Center: spec.position}}
	binding := &summons{owner: p.id, target: spec.target, kind: spec.kind, original: spec.original, health: spec.health}
	if spec.kind == "reflection" {
		binding.next = e.elapsedTicks + uint64(8*e.tickHz)
	}
	if spec.duration != 0 {
		binding.ends = e.elapsedTicks + uint64(spec.duration)
	}
	a, err := e.activateMob(slot, spec.position, e.CurrentTick(), binding)
	if err != nil {
		return nil, err
	}
	p.followers = append(p.followers, a.id)
	e.population.temporary++
	return a, nil
}

func (e *Engine) dismissSummons(p *entity) {
	list := p.followers
	p.followers = nil
	for _, id := range list {
		_ = e.RemoveEntity(id)
	}
}
func (e *Engine) detachSummon(a *entity) {
	e.population.temporary--
	p, err := e.registry.lookup(a.mob.summon.owner)
	if err == nil {
		if p.haunt.live == a.id {
			p.haunt.live = 0
			if a.mob.hp == 0 {
				p.haunt.pending = -1
				p.applyHauntMark()
			}
		}
		p.followers = slices.DeleteFunc(p.followers, func(id EntityID) bool { return id == a.id })
	}
}
func (e *Engine) summonExpired(p *entity) bool {
	s := p.mob.summon
	if s == nil {
		return false
	}
	if s.kind == operatorSummon {
		return e.elapsedTicks >= s.ends
	}
	owner, err := e.registry.lookup(s.owner)
	if err != nil || owner.lifeState != PlayerLifeAlive || owner.recoveryRequired {
		return true
	}
	if s.ends != 0 && e.elapsedTicks >= s.ends {
		if s.kind != "animate" {
			return true
		}
		e.releaseRisen(p, owner)
	}
	if s.original != 0 {
		original, err := e.registry.lookup(s.original)
		if err != nil || !original.isPlayer || original.lifeState != PlayerLifeAlive || original.recoveryRequired || original.vitals.HP <= 0 {
			return true
		}
		if s.kind == "reflection" && e.elapsedTicks >= s.next && owner.change == nil {
			if owner.vitals.Mana < 1 {
				return true
			}
			if _, _, err := e.PlayerLoseMana(owner.id, 1); err != nil {
				return true
			}
			s.next = e.elapsedTicks + uint64(8*e.tickHz)
		}
	}
	if _, fixed := p.controller(e.CurrentTick()); fixed != 0 {
		b, err := e.registry.lookup(fixed)
		return err != nil || b.recoveryRequired || b.lifeState != PlayerLifeAlive || b.mob != nil && b.mob.hp <= 0 || b.isPlayer && b.vitals.HP <= 0 || !p.mob.inLeash(b.position) || !p.mob.inLeash(owner.position)
	}
	return s.kind == revenantPursuit && (owner.durable.Flags&deathPenaltyFlagHaunted == 0 || !p.mob.inLeash(owner.position) || !e.hauntAllowed(owner))
}
func (s *summons) permits(id EntityID) bool {
	if s == nil {
		return true
	}
	if s.target != 0 {
		return s.target == id
	}
	return s.kind == "risen" || s.owner != id
}
