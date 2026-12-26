package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func creature(id uint16, x float64) MobProfile {
	return MobProfile{ID: id, Level: 40, Difficulty: 4, Mana: 12, Attack: DamageSignature{Weapon: uint32(ResistWeaponBite)}, Spawns: []SpawnDisc{{Center: world.Vec3{X: x}, Count: 1, Respawn: 3}}}
}

func TestIndependentSpawnAndRespawn(t *testing.T) {
	var obs []WorldEvent
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), WorldEvents: func(ev WorldEvent) { obs = append(obs, ev) }})
	e.tick.Store(math.MaxUint32 - 10)
	first, second := creature(1, 1), creature(2, 2)
	second.Spawns[0].Respawn = 1
	if err := e.InstallPopulation([]MobProfile{second, first}); err != nil {
		t.Fatal(err)
	}
	if len(obs) != 2 || obs[0].Proto != 1 || obs[1].Proto != 2 || obs[1].Kind != KindHostile {
		t.Fatal(obs)
	}
	m, err := e.Mob(obs[0].Entity)
	if err != nil || m.HP != 36 || m.MaxHP != 36 || m.Mana != 12 || m.Offense != 360 || m.Defense != 360 || m.Home.X != 1 {
		t.Fatalf("stats %+v %v", m, err)
	}
	if _, err := e.SubmitMove(obs[0].Entity, MoveIntent{}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	second.Spawns[0].Respawn = 80
	for _, ev := range obs[:2] {
		if err := e.RemoveEntity(ev.Entity); err != nil {
			t.Fatal(err)
		}
	}
	if len(obs) != 4 || !obs[2].Removed || !obs[3].Removed {
		t.Fatal(obs)
	}
	if current := e.Population(); current.Active != 0 || current.Waiting != 2 {
		t.Fatal(current)
	}
	steps(t, e, 19)
	if len(obs) != 4 {
		t.Fatal("early respawn")
	}
	e.Step()
	if len(obs) != 5 || obs[4].Proto != 2 || obs[4].Entity <= obs[1].Entity {
		t.Fatal(obs)
	}
	steps(t, e, 40)
	if len(obs) != 6 || obs[5].Proto != 1 || obs[5].Entity <= obs[4].Entity {
		t.Fatal(obs)
	}
	if current := e.Population(); current.Active != 2 || current.Waiting != 0 || current.Spawned != 4 {
		t.Fatal(current)
	}
	if _, err := e.Mob(obs[0].Entity); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal(err)
	}
	if err := e.InstallPopulation([]MobProfile{first}); err == nil {
		t.Fatal("second installation")
	}
}

func TestBlockedPopulationAndTrainer(t *testing.T) {
	blocked := true
	flags := world.NoMobCombat
	var events []WorldEvent
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(122), Clock: newManualClock(), Collision: &fakeCollision{solid: func(p world.Vec3) bool { return blocked && p.X < 100 }, flags: func(world.Vec3) world.VolumeFlags { return flags }}, WorldEvents: func(ev WorldEvent) { events = append(events, ev) }, Progression: testTraining(func(PlayerChange) bool { return false })})
	mob := creature(1, 10)
	mob.Spawns[0].Radius = 5
	mob.Spawns[0].Count = 10
	npc := creature(3, 110)
	npc.Role = "trainer"
	npc.Lessons = []AbilityRef{{ID: 421}}
	broken := creature(4, 0)
	broken.Spawns[0].Center.Y = math.NaN()
	for _, bad := range [][]MobProfile{{mob, broken}, {mob, mob}, {npc, {ID: 7, Role: "trainer", Level: 1, Difficulty: 1}}} {
		if err := e.InstallPopulation(bad); err == nil || len(events) > 0 {
			t.Fatal("partial population", err, events)
		}
	}
	if err := e.InstallPopulation([]MobProfile{mob, npc}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != KindNPC || events[0].Proto != 3 || e.Population().Waiting != 10 {
		t.Fatal(events)
	}
	blocked = false
	steps(t, e, 20)
	if len(events) != 1 {
		t.Fatal("spawned in no mob zone")
	}
	flags = 0
	steps(t, e, 20)
	if len(events) != 11 {
		t.Fatalf("spawn count %d", len(events))
	}
	for _, ev := range events[1:] {
		if distanceSquared(ev.Position, mob.Spawns[0].Center) > 25 {
			t.Fatal("outside authored volume", ev)
		}
	}
	id := fighter(t, e, 31, world.Vec3{X: 109}, 40, PlayerDurableState{})
	if _, err := e.BeginLesson(Lesson{id, events[0].Entity, 32768 + 421, 1}); err != nil {
		t.Fatal("trainer integration", err)
	}
}
