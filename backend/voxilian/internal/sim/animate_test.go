package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestAnimateSelection(t *testing.T) {
	for _, tc := range []struct {
		draw, power, level int
		id                 uint16
	}{
		{19, 52, 25, 1039}, {20, 65, 50, 1070}, {39, 99, 50, 1070}, {40, 48, 48, 1005}, {59, 72, 55, 1005}, {60, 85, 75, 1053}, {74, 74, 74, 1053}, {75, 80, 80, 1063}, {89, 99, 85, 1063}, {90, 99, 99, 1010},
	} {
		got, level := risenTemplate(tc.draw, tc.power)
		if got != tc.id || level != tc.level {
			t.Fatal(tc, got, level)
		}
	}
}

func TestAnimateCommitsBeforeSpawnAndReverts(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		col := &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.NoPK }}
		var proposal PlayerChange
		e, a, b := spellPair(t, EngineDeps{Collision: col, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, AutomaticChanges: func(c PlayerChange) bool { proposal = c; return true }}, corpseSpell("animate", 114))
		corpse := playerBody(t, e, 3, false)
		var ms []MobProfile
		for _, id := range []uint16{1039, 1070, 1005, 1053, 1063, 1010} {
			m := creature(id, 0)
			m.Spawns, m.Karma, m.Flags = nil, -30, MobUndead
			ms = append(ms, m)
		}
		if err := e.InstallPopulation(ms); err != nil {
			t.Fatal(err)
		}
		if _, err := e.BeginCast(a, corpse, 114); err == nil {
			t.Fatal("NoPK")
		}
		col.flags = nil
		steps(t, e, 40)
		payNow(t, e, a, corpse, 114)
		p, _ := e.registry.lookup(a)
		if len(p.followers) != 0 || proposal.Corpse.ID != 500 || proposal.Corpse.RequireGood || e.population.temporary != 1 {
			t.Fatal(proposal, p.followers)
		}
		if _, err := e.BeginCast(b, corpse, 114); err == nil {
			t.Fatal("rival caster")
		}
		_, err := e.FinishPlayerChange(proposal.Token, outcome)
		if outcome != ChangeCommitted {
			if len(p.followers) != 0 || e.population.temporary != 0 {
				t.Fatal("spawned from rejected claim")
			}
			continue
		}
		if err != nil || len(p.followers) != 1 || len(e.ground.objects) != 0 || e.population.temporary != 1 {
			t.Fatal(err, p.followers)
		}
		f, _ := e.registry.lookup(p.followers[0])
		prof := f.mob.slot.profile
		if prof.ID != 1039 || prof.Level != 25 || prof.Karma != -30 || f.position.X != 1 || prof.Flags&MobNoAdvancement == 0 {
			t.Fatal(prof)
		}
		until := e.elapsedTicks + uint64((42/2+25)*12*e.tickHz)
		if f.mob.summon.ends != until {
			t.Fatal(f.mob.summon, until)
		}
		e.elapsedTicks = until - 2
		e.Step()
		if owner, _ := f.controller(e.CurrentTick()); owner != a {
			t.Fatal("early release", owner)
		}
		e.Step()
		if owner, _ := f.controller(e.CurrentTick()); owner != 0 || e.Population().Active != 1 || !f.mob.summon.permits(a) {
			t.Fatal("no reversion", f.mob)
		}
		if err := e.RemoveEntity(a); err != nil || e.Population().Active != 0 || e.population.temporary != 0 {
			t.Fatal(err, e.Population())
		}
	}
}
