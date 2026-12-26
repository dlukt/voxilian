package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestMirroredCombatUsesTheOriginalLiveMelee(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{Equipment: testEquipment})
	m := creature(1049, 0)
	m.Spawns, m.Flags = nil, MobIllusion
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Items = []PlayerInventoryItemState{gearItem(1, "hand")}
	p.durable.Skills = []PlayerAbilityState{{ID: 421, Ability: 50}, {ID: 452, Ability: 60}}
	copy, err := e.spawnSummon(p, summonSpec{kind: "reflection", proto: m.ID, position: p.position, original: a, health: 9})
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.Mob(copy.id)
	if err != nil || v.MaxHP != 9 || v.Offense != 505 || v.Defense != 140 || copy.look(0).Override.Kind != KindPlayer {
		t.Fatal(v, err)
	}
	before := q.vitals.HP
	p.recordFight(q.id, dealtDamage)
	steps(t, e, 20)
	if q.vitals.HP >= before || p.hasSwung || p.durable.Items[0].Hits != 10 {
		t.Fatal(q.vitals, p.hasSwung, p.durable.Items)
	}
	p.durable.Items[0].Slot = "pack"
	v, _ = e.Mob(copy.id)
	if v.Offense != 160 {
		t.Fatal("stale weapon", v)
	}
}

func TestReflectionWaitsForOwnerCommitBeforeDrain(t *testing.T) {
	e, a, _ := spellPair(t, EngineDeps{})
	m := creature(1049, 0)
	m.Spawns = nil
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	p.vitals.Mana = 1
	copy, err := e.spawnSummon(p, summonSpec{kind: "reflection", proto: m.ID, position: p.position, original: a, health: 1})
	if err != nil {
		t.Fatal(err)
	}
	steps(t, e, 159)
	if p.vitals.Mana != 1 {
		t.Fatal(p.vitals)
	}
	ch, err := p.holdChange(p.view(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, e, 3)
	if p.vitals.Mana != 1 {
		t.Fatal(p.vitals)
	}
	if _, err = e.FinishPlayerChange(ch.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if p.vitals.Mana != 0 {
		t.Fatal("missing debit", p.vitals)
	}
	steps(t, e, 160)
	if _, err = e.Mob(copy.id); err == nil {
		t.Fatal("unpaid reflection survived")
	}
}

func TestReflectionAndTwinRedirect(t *testing.T) {
	reflection, twin := restoreProfile("reflection", 99), harmfulProfile("evil_twin", 143, "player")
	reflection.Target, reflection.School, twin.School = "self", 5, 5
	e, a, b := spellPair(t, EngineDeps{}, reflection, twin)
	r, f := creature(1049, 0), creature(1021, 0)
	r.Spawns, f.Spawns = nil, nil
	r.Flags, f.Flags = MobIllusion, MobIllusion
	if err := e.InstallPopulation([]MobProfile{r, f}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	payNow(t, e, b, b, 99)
	if len(q.followers) != 1 {
		t.Fatal(q.followers)
	}
	copy, _ := e.registry.lookup(q.followers[0])
	if copy.mob.hp != 8 || copy.mob.summon.original != b {
		t.Fatal(copy.mob)
	}
	payNow(t, e, a, b, 143)
	if len(p.followers) != 1 {
		t.Fatal(p.followers)
	}
	foe, _ := e.registry.lookup(p.followers[0])
	if foe.mob.summon.target != copy.id || foe.mob.summon.original != b || foe.mob.summon.owner != a {
		t.Fatal(foe.mob.summon)
	}
	steps(t, e, 40)
	if _, err := e.BeginCast(a, b, 143); err == nil {
		t.Fatal("second local twin")
	}
	if err := e.RemoveEntity(b); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if len(p.followers) != 0 || e.Population().Active != 0 {
		t.Fatal("copies survived original")
	}
}

func TestReflectionRequiresPKAndValidPlacement(t *testing.T) {
	s := restoreProfile("reflection", 99)
	s.Target = "self"
	collision := &fakeCollision{}
	e, a, _ := spellPair(t, EngineDeps{Collision: collision}, s)
	m := creature(1049, 0)
	m.Spawns = nil
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	p.vitals.BaseMaxHP, p.durable.Flags = 20, 0
	if _, err := e.BeginCast(a, a, s.ID); err == nil {
		t.Fatal("novice")
	}
	steps(t, e, 40)
	p.durable.Flags = FlagPKEnabled
	collision.solid = func(world.Vec3) bool { return true }
	if _, err := e.BeginCast(a, a, s.ID); err == nil {
		t.Fatal("solid spawn")
	}
}

func TestTwinRechecksMorphDuringTrance(t *testing.T) {
	s := harmfulProfile("evil_twin", 143, "player")
	s.CastMS = 500
	e, a, b := spellPair(t, EngineDeps{}, s)
	m := creature(twinProto, 0)
	m.Spawns = nil
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	plan, err := e.BeginCast(a, b, s.ID)
	if err != nil || !plan.Roll.Success || plan.TranceTicks == 0 {
		t.Fatal(plan, err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	q, _ := e.registry.lookup(b)
	q.conditions = map[string]*timedSpell{"morph": {form: &m}}
	steps(t, e, int(plan.TranceTicks))
	if e.Population().Active != 0 {
		t.Fatal("twin copied a morphed victim")
	}
}
