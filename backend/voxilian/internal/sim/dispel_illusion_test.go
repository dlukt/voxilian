package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestDispelIllusionPrivacyAndProtection(t *testing.T) {
	s := fieldProfile("dispel_illusion", 89)
	s.School = 3
	fade := restoreProfile("invisibility", 51)
	fade.Target = "self"
	e, a, b := spellPair(t, EngineDeps{}, s, fade)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	payNow(t, e, b, b, fade.ID)
	if _, _, err := e.PlayerLoseHealth(b, 12, false); err != nil {
		t.Fatal(err)
	}
	q.illusions = []timedSpell{{source: a, amount: 8, duration: 500, spell: SpellProfile{ID: 106, School: 5}}}
	q.conditions["bless"] = &timedSpell{spell: SpellProfile{ID: 3, School: 3, Effect: "bless"}, duration: 500}
	p.durable.Flags = 0
	p.vitals.BaseMaxHP = 20
	if _, err := e.BeginCast(a, a, s.ID); err == nil {
		t.Fatal("unqualified dispel")
	}
	p.durable.Flags = FlagPKEnabled
	steps(t, e, 40)
	before := q.vitals.HP
	payNow(t, e, a, a, s.ID)
	if q.condition("invisibility", 40) != nil || len(q.illusions) != 0 || q.vitals.HP <= before || q.condition("bless", 40) == nil {
		t.Fatal(q.vitals, q.conditions)
	}
}

func TestDispelIllusionWallsAndSummons(t *testing.T) {
	s := fieldProfile("dispel_illusion", 89)
	var removed []EntityID
	e, a, b := spellPair(t, EngineDeps{WorldEvents: func(ev WorldEvent) {
		if ev.Removed {
			removed = append(removed, ev.Entity)
		}
	}}, s)
	m := creature(1001, 1)
	m.Flags, m.Spawns = MobIllusion, nil
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	q, _ := e.registry.lookup(b)
	mob, err := e.spawnSummon(q, summonSpec{kind: "reflection", proto: m.ID, position: world.Vec3{X: 1}, duration: 600})
	if err != nil {
		t.Fatal(err)
	}
	e.walls = make(map[EntityID][]wallElement)
	e.walls[b] = []wallElement{{id: 100, kind: WallIllusionaryFire}, {id: 101, kind: WallIllusionaryFire, center: world.Vec3{X: 21}}, {id: 102}}
	payNow(t, e, a, a, s.ID)
	if _, err = e.registry.lookup(mob.id); err == nil || len(removed) != 2 || len(e.walls[b]) != 2 || e.walls[b][0].id != 101 || len(q.followers) != 0 {
		t.Fatal(err, removed, e.walls[b], q.followers)
	}
}

func TestDispelEarlyForgetNeedsReconciliation(t *testing.T) {
	s := fieldProfile("dispel_illusion", 89)
	var change PlayerChange
	cfg := testTraining(func(c PlayerChange) bool { change = c; return true })
	cfg.NowMS = func() int64 { return 100 }
	e, a, b := spellPair(t, EngineDeps{Progression: cfg}, s)
	q, _ := e.registry.lookup(b)
	q.forget = &forgetState{UntilMS: 60000, Abilities: []AbilityRef{{ID: 89, Spell: true}}}
	q.durable.Advancement = []byte(`{"forget":{"until_ms":60000,"abilities":[{"id":89,"spell":true}]},"unknown":12}`)
	payNow(t, e, a, a, s.ID)
	if change.Token.EntityID != b || q.forget == nil || string(change.After.Durable.Advancement) != `{"unknown":12}` {
		t.Fatal(change, q.forget)
	}
	if _, err := e.FinishPlayerChange(change.Token, ChangeAborted); err != nil || q.forget == nil {
		t.Fatal(err)
	}
	steps(t, e, 40)
	payNow(t, e, a, a, s.ID)
	if _, err := e.FinishPlayerChange(change.Token, ChangeCommitted); err != nil || q.forget != nil || q.spell(89) == 0 {
		t.Fatal(err, q.forget)
	}
}

func TestDispelIllusionHonorsProtectedTargetsAndIndependentRolls(t *testing.T) {
	s := fieldProfile("dispel_illusion", 89)
	collision := &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
		if p.X < 0 {
			return world.NoPK
		}
		return 0
	}}
	e, a, b := spellPair(t, EngineDeps{Collision: collision}, s)
	q, _ := e.registry.lookup(b)
	q.conditions = map[string]*timedSpell{
		"fade":         {spell: SpellProfile{ID: 65, School: 2, Effect: "fade"}},
		"invisibility": {spell: SpellProfile{ID: 51, School: 2, Effect: "invisibility"}},
	}
	payNow(t, e, a, a, s.ID)
	if len(q.conditions) != 2 {
		t.Fatal("protected player affected")
	}
	collision.flags = nil
	steps(t, e, 40)
	// A success at 42, then a miss at 43.
	e.rng = &scriptRNG{vals: []uint64{0, 41, 42}}
	payNow(t, e, a, a, s.ID)
	if q.conditions["fade"] != nil || q.conditions["invisibility"] == nil {
		t.Fatal(q.conditions)
	}
}
