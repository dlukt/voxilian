package sim

import (
	"cmp"
	"context"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// One slot belongs to a disc for the lifetime of the engine. A new
// occupant always uses a new entity identity, including after tick wrap.
type spawnSlot struct {
	profile  *MobProfile
	disc     SpawnDisc
	lessons  map[uint16]AbilityRef
	occupant EntityID
	due      uint32
}

type PopulationStats struct {
	Pending                                          int
	Defeats                                          uint64
	BlockedMoves, PathExpansions, Abandoned          uint64
	ChaseDecisions, WanderDecisions, AttackDecisions uint64
	Active, Waiting                                  int
	Spawned, Blocked                                 uint64
}

type population struct {
	forms     []*MobProfile
	profiles  map[uint16]*MobProfile
	temporary int
	slots     []spawnSlot
	stats     PopulationStats
}
type liveMob struct {
	summon                  *summons
	rearming                bool
	spearDue                uint32
	defeat                  *pendingMobDefeat
	manaDue                 uint32
	path                    mobPath
	ai                      mobBrain
	slot                    *spawnSlot
	hp, maxHP, mana, rating int
	home                    world.Vec3
}
type MobView struct {
	Held                              bool
	Activity                          MobActivity
	Target                            EntityID
	Entity                            EntitySnapshot
	Proto                             uint16
	HP, MaxHP, Mana, Offense, Defense int
	Home                              world.Vec3
}

func (e *Engine) Mob(id EntityID) (MobView, error) {
	ent, err := e.registry.lookup(id)
	if err != nil {
		return MobView{}, err
	}
	m := ent.mob
	if m == nil {
		return MobView{}, ErrActionDenied
	}
	stats, err := e.mobMeleeStats(ent, true)
	if err != nil {
		return MobView{}, err
	}
	return MobView{Held: ent.heldAt(e.CurrentTick()), Activity: m.ai.activity, Target: m.ai.target, Entity: ent.snapshot(), Proto: m.slot.profile.ID, HP: m.hp, MaxHP: m.maxHP, Mana: m.mana, Offense: ent.palsyAdjusted(stats.offense, e.CurrentTick()), Defense: stats.defense, Home: m.home}, nil
}

func (e *Engine) Population() PopulationStats {
	if e.population == nil {
		return PopulationStats{}
	}
	return e.population.stats
}

type populationRequest struct{}

func (populationRequest) apply(e *Engine) (PopulationStats, error) { return e.Population(), nil }
func (e *Engine) EnqueuePopulation(ctx context.Context) (PopulationStats, error) {
	return submitOwner(ctx, e, populationRequest{})
}

// InstallPopulation is owner-local at world load. Validate every
// definition and freeze all nested slices before allocating any ID.
func (e *Engine) InstallPopulation(profiles []MobProfile) error {
	if e.population != nil {
		return ErrMobProfile
	}
	rows := slices.Clone(profiles)
	slices.SortFunc(rows, func(a, b MobProfile) int { return cmp.Compare(a.ID, b.ID) })
	setup := &population{profiles: make(map[uint16]*MobProfile, len(rows))}
	for i, m := range rows {
		if m.Validate() != nil || i > 0 && rows[i-1].ID == m.ID {
			return ErrMobProfile
		}
		profile := m.clone()
		setup.profiles[profile.ID] = &profile
		if profile.Flags&MobMorphable != 0 {
			setup.forms = append(setup.forms, &profile)
		}
		var lessons map[uint16]AbilityRef
		if m.Role == "trainer" {
			var err error
			lessons, err = e.lessonRoster(m.Lessons)
			if err != nil {
				return ErrMobProfile
			}
		}
		for _, disc := range m.Spawns {
			if len(setup.slots)+disc.Count > MaxPopulation {
				return ErrMobProfile
			}
			for range disc.Count {
				setup.slots = append(setup.slots, spawnSlot{profile: &profile, disc: disc, lessons: lessons, due: e.CurrentTick()})
			}
		}
	}
	if len(setup.slots) > 0 && (e.registry.nextEntityID == 0 || uint64(len(setup.slots)-1) > ^uint64(0)-uint64(e.registry.nextEntityID)) {
		return ErrEntityIDExhausted
	}
	if w, ok := e.collision.(world.WorldSource); ok && w.Info().Mode == world.ModeProcedural {
		var hostile []world.Encounter
		for _, profile := range rows {
			if !profile.Hostile() {
				continue
			}
			for _, d := range profile.Spawns {
				hostile = append(hostile, world.Encounter{Center: d.Center, Radius: d.Radius})
			}
		}
		if err := w.ValidateEncounters(hostile); err != nil {
			return err
		}
	}
	setup.stats.Waiting = len(setup.slots)
	e.population = setup
	e.stepSpawns(e.CurrentTick())
	return nil
}

func (e *Engine) spawnPoint(s *spawnSlot) (world.Vec3, bool) {
	radius := s.disc.Radius
	for attempt := 0; attempt <= 8; attempt++ {
		pos := s.disc.Center
		if radius > 0 && attempt != 8 {
			x, _ := rollBounded(e.rng, -radius, radius)
			z, _ := rollBounded(e.rng, -radius, radius)
			if x*x+z*z > radius*radius {
				continue
			}
			pos.X += float64(x)
			pos.Z += float64(z)
		}
		if !e.collision.SolidAt(pos) && (!s.profile.Hostile() || e.collision.VolumeFlagsAt(pos)&(world.NoCombat|world.NoMobCombat) == 0) {
			return pos, true
		}
		if radius == 0 {
			break
		}
	}
	return world.Vec3{}, false
}

func (e *Engine) stepSpawns(tick uint32) {
	pop := e.population
	if pop == nil || pop.stats.Waiting == 0 {
		return
	}
	for i := range pop.slots {
		s := &pop.slots[i]
		if s.occupant != 0 || !slotDue(s.due, tick) {
			continue
		}
		pos, ok := e.spawnPoint(s)
		if !ok || e.registry.nextEntityID == 0 {
			s.due = tick + uint32(e.tickHz)
			pop.stats.Blocked++
			continue
		}
		if _, err := e.activateMob(s, pos, tick, nil); err != nil {
			s.due = tick + uint32(e.tickHz)
			pop.stats.Blocked++
			continue
		}
		pop.stats.Waiting--
	}
}
func (e *Engine) activateMob(s *spawnSlot, pos world.Vec3, tick uint32, binding *summons) (*entity, error) {
	snap, err := e.AddEntity(pos)
	if err != nil {
		return nil, err
	}
	ent, _ := e.registry.lookup(snap.ID)
	hp := 0
	if binding != nil {
		hp = binding.health
	}
	if hp <= 0 {
		hp, _ = RollMobHealth(e.rng, s.profile.Level)
		if binding != nil && binding.kind == "apparition" {
			hp = max(1, hp/5)
		}
	}
	rating, _ := MonsterRating(s.profile.Level, s.profile.Difficulty)
	s.occupant = ent.id
	if s.lessons != nil {
		ent.trainer = &trainerRoster{s.profile.ID, s.lessons}
	}
	ent.mob = &liveMob{ai: newBrain(ent.id, tick, e.tickHz), slot: s, home: pos, hp: hp, maxHP: hp, mana: s.profile.Mana, rating: rating, summon: binding}
	if binding != nil {
		ent.mob.ai.target = binding.target
	}
	e.population.stats.Spawned++
	e.population.stats.Active++
	e.mobEvent(ent, false)
	return ent, nil
}
func (e *Engine) mobEvent(p *entity, removed bool) {
	if e.worldEvents == nil {
		return
	}
	profile := p.mob.slot.profile
	kind := KindNPC
	if p.bramble() {
		kind = KindWall
	} else if profile.Hostile() {
		kind = KindHostile
	}
	e.worldEvents(WorldEvent{Appearance: p.look(e.CurrentTick()), Entity: p.id, Kind: kind, Proto: profile.ID, Tick: e.CurrentTick(), Position: p.position, Removed: removed})
}
func (e *Engine) retireMob(p *entity) {
	s := p.mob.slot
	if p.id != s.occupant {
		return
	}
	s.occupant = 0
	if p.mob.summon != nil {
		e.detachSummon(p)
	} else {
		s.due = e.CurrentTick() + uint32(s.disc.Respawn*e.tickHz)
		e.population.stats.Waiting++
	}
	e.population.stats.Active--
	e.mobEvent(p, true)
}
