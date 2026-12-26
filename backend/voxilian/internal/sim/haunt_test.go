package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestMartyrsBattlegroundHauntAfterConfirmation(t *testing.T) {
	for _, tc := range []struct {
		field bool
		draw  uint64
		want  bool
	}{
		{false, 34, false}, {false, 33, true}, {true, 34, true}, {true, 69, false}, {true, 68, true},
	} {
		var r *fakeDeathReservation
		s := fieldProfile("martyrs_battleground", 126)
		s.School = 3
		e, a, b := spellPair(t, EngineDeps{DeathRuntime: fatalTestRuntime(&r)}, s)
		proto := creature(1050, 0)
		proto.Flags = MobRevenant | MobAggressive
		proto.Spawns = nil
		if err := e.InstallPopulation([]MobProfile{proto}); err != nil {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		p.durable.Flags = FlagSafetyOff
		q.durable.Flags = 0
		r = newFakeReservation(e, b)
		if tc.field {
			payNow(t, e, a, a, s.ID)
			f := e.roomAt(p, s.Effect)
			if f == nil || f.power != 51 || f.duration != 1980 {
				t.Fatal(f)
			}
		}
		e.rng = &scriptRNG{vals: []uint64{tc.draw}}
		if res, err := e.damagePlayer(p, q, 40, 0, true); err != nil || !res.Killed || p.durable.Flags&deathPenaltyFlagHaunted != 0 || e.Population().Active != 0 {
			t.Fatal(res, err, p.durable.Flags)
		}
		for range 2 {
			if _, _, err := e.PlayerAcceptImmediateDeathCompletion(fatalTestCompletion(r)); err != nil {
				t.Fatal(err)
			}
		}
		if (p.durable.Flags&deathPenaltyFlagHaunted != 0) != tc.want {
			t.Fatal(tc, p.durable.Flags)
		}
		e.Step()
		if !tc.want {
			if e.Population().Active != 0 {
				t.Fatal("unexpected Revenant")
			}
			continue
		}
		if len(p.followers) != 1 {
			t.Fatal(p.followers)
		}
		enemy, _ := e.registry.lookup(p.followers[0])
		if enemy.mob.slot.profile.Level != 51 || enemy.mob.slot.profile.Difficulty != 4 || enemy.karma() != -20 || enemy.mob.ai.target != a {
			t.Fatal(enemy.mob)
		}
		if res, err := e.damageMob(p, enemy, 500, 0); err != nil || !res.Killed || p.durable.Flags&deathPenaltyFlagHaunted != 0 {
			t.Fatal(err, p.durable.Flags)
		}
		steps(t, e, 40)
		if e.Population().Active != 0 {
			t.Fatal("pursuer recreated")
		}
	}
}

func TestRecoveredHauntSafeEntryAndRetry(t *testing.T) {
	e, id, _ := spellPair(t, EngineDeps{Collision: openCollision{world.NoCombat}})
	m := creature(1050, 0)
	m.Spawns = nil
	m.Flags = MobRevenant | MobAggressive
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(id)
	p.durable.Flags |= deathPenaltyFlagHaunted
	e.Step()
	e.collision = openCollision{}
	steps(t, e, 19)
	if len(p.followers) != 0 {
		t.Fatal("early retry")
	}
	e.Step()
	if len(p.followers) != 1 {
		t.Fatal(p.followers)
	}
	enemy, _ := e.registry.lookup(p.followers[0])
	if enemy.mob.slot.profile.Level != 60 {
		t.Fatal(enemy.mob.slot.profile.Level)
	}
	e.collision = openCollision{world.NoMobCombat}
	e.Step()
	if len(p.followers) != 0 || p.durable.Flags&deathPenaltyFlagHaunted == 0 {
		t.Fatal(p.durable.Flags, p.followers)
	}
}
