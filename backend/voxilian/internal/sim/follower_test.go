package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestDirectedSummonRespectsSafetyAndCreditsOwner(t *testing.T) {
	flags := world.VolumeFlags(0)
	e, a, b := spellPair(t, EngineDeps{Collision: &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return flags }}})
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Flags, q.durable.Flags = 0, 0
	m := creature(1008, 0)
	m.Spawns, m.Flags, m.MinDamage, m.MaxDamage = nil, MobAggressive, 7, 7
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	ally, err := e.spawnSummon(p, summonSpec{kind: "apparition", proto: 1008, position: q.position, target: b})
	if err != nil {
		t.Fatal(err)
	}
	steps(t, e, 20)
	if q.vitals.HP != 40 {
		t.Fatal("safety bypass", q.vitals)
	}
	p.durable.Flags = FlagSafetyOff
	flags = world.NoPK
	steps(t, e, 20)
	if q.vitals.HP != 40 {
		t.Fatal("zone bypass", q.vitals)
	}
	flags = 0
	steps(t, e, 20)
	if q.vitals.HP != 33 || p.durable.Flags&FlagOutlaw == 0 || p.killTarget != b {
		t.Fatal(q.vitals, p.durable.Flags, p.killTarget)
	}
	if err = e.relocate(q, world.Vec3{X: 80}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if _, err = e.registry.lookup(ally.id); err == nil || len(p.followers) != 0 {
		t.Fatal("lost target retained")
	}
}

func TestAllyFightsTheOwnersMonsterAndFollows(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{})
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	m := creature(1008, 0)
	m.Spawns, m.Flags, m.MinDamage, m.MaxDamage = nil, 0, 4, 4
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	foe, err := e.spawnSummon(q, summonSpec{kind: "summon_cow", proto: 1008, position: q.position})
	if err != nil {
		t.Fatal(err)
	}
	ally, err := e.spawnSummon(p, summonSpec{kind: "animate", proto: 1008, position: world.Vec3{X: 5}})
	if err != nil {
		t.Fatal(err)
	}
	before := foe.mob.hp
	steps(t, e, 20)
	if ally.position.X >= 5 || q.vitals.HP != 40 {
		t.Fatal(ally.position, q.vitals)
	}
	p.recordFight(foe.id, dealtDamage)
	steps(t, e, 40)
	if foe.mob.hp >= before || q.vitals.HP != 40 {
		t.Fatal(foe.mob.hp, before, q.vitals)
	}
}

func TestDirectedLethalCreditsOwnerOnce(t *testing.T) {
	var r *fakeDeathReservation
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: fatalTestRuntime(&r)})
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Flags, q.durable.Flags = FlagSafetyOff, 0
	q.vitals.HP = 1
	r = newFakeReservation(e, b)
	m := creature(1008, 0)
	m.Spawns, m.MinDamage, m.MaxDamage = nil, 4, 4
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.spawnSummon(p, summonSpec{kind: "apparition", proto: 1008, position: q.position, target: b}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 40)
	if r.activateCalls != 1 || r.gotCapture.Killer.CharacterID != p.characterID || p.durable.Flags&FlagMurderer == 0 || len(p.followers) != 0 {
		t.Fatal(r.activateCalls, r.gotCapture.Killer, p.durable.Flags, p.followers)
	}
}
