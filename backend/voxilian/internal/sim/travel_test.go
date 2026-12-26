package sim

import (
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func rescueProfile() SpellProfile {
	return SpellProfile{ID: 7, Effect: "rescue", Target: "self", Level: 3, School: 1, Mana: 1}
}
func TestRescueDelayCleanupAndHandoff(t *testing.T) {
	home := world.Vec3{X: 67}
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{Home: home}}, rescueProfile())
	e.tick.Store(math.MaxUint32 - 142)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Karma, q.durable.Karma = 30, 30
	payNow(t, e, a, 0, 7)
	payNow(t, e, b, 0, 7)
	if err := e.PlayerQuiesceForDeath(b); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(a, MoveIntent{InputSeq: 1, SampleTick: e.CurrentTick(), HeldDirs: MoveDirForward}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 40)
	if _, err := e.BeginCast(a, 0, 7); err == nil {
		t.Fatal("stacked rescue")
	}
	if _, _, err := e.PlayerLoseHealth(a, 1, false); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 327)
	if p.position == home {
		t.Fatal("early rescue")
	}
	e.Step()
	if p.position != home || p.cell.X != 2 || p.activeHeldDirs != 0 || p.history.Len() != 1 || p.lastProcessedSeq != 1 || q.position == home {
		t.Fatal(p.position, p.cell, p.history.Len(), q.position)
	}
	e.Step()
	if p.position != home {
		t.Fatal("old movement resumed")
	}
}

func TestRescueAttackDelayAndBlockedDestination(t *testing.T) {
	home := world.Vec3{X: 67}
	for _, late := range []bool{false, true} {
		collision := &fakeCollision{}
		e, a, b := spellPair(t, EngineDeps{Collision: collision, DeathRuntime: DeathRuntime{Home: home}}, rescueProfile())
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		p.durable.Karma, q.durable.Karma = 30, 30
		e.markAggression(p, q)
		e.elapsedTicks += 600*20 - 1
		if _, err := e.BeginCast(a, 0, 7); err == nil {
			t.Fatal("recent aggressor escaped")
		}
		steps(t, e, 40)
		payNow(t, e, a, 0, 7)
		if late {
			e.markAggression(p, q)
		} else {
			collision.flags = func(pos world.Vec3) world.VolumeFlags {
				if pos == home {
					return world.Underworld
				}
				return 0
			}
		}
		steps(t, e, 410)
		if p.position == home {
			t.Fatal("invalid rescue")
		}
	}
}
