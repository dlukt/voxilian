package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestAnonymityChangesLawOnlyForEligibleVictims(t *testing.T) {
	s := restoreProfile("anonymity", 86)
	s.Target = "self"
	collision := &fakeCollision{}
	e, a, b := spellPair(t, EngineDeps{Collision: collision}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Flags, q.durable.Flags = 0, 0
	req := TargetCheck{Source: a, Target: b, Hostile: true, Reach: 2}
	if _, err := e.CheckPlayerTarget(req); err == nil {
		t.Fatal("safety should deny")
	}
	payNow(t, e, b, b, s.ID)
	if f := q.condition("anonymity", 0); f == nil || f.duration != 300*20 {
		t.Fatal(f)
	}
	if got := p.look(0).Project(q.look(0), KindPlayer); got.Flags != 16 {
		t.Fatal(got)
	}
	if check, err := e.CheckPlayerTarget(req); err != nil || check.Unlawful {
		t.Fatal(check, err)
	}
	collision.flags = func(world.Vec3) world.VolumeFlags { return world.NoPK }
	if _, err := e.CheckPlayerTarget(req); err == nil {
		t.Fatal("no PK bypass")
	}
	collision.flags = nil
	q.vitals.BaseMaxHP = 20
	if _, err := e.CheckPlayerTarget(req); err == nil {
		t.Fatal("newbie PK bypass")
	}
	q.vitals.BaseMaxHP = 40
	e.endCondition(q, "anonymity", 1)
	if _, err := e.CheckPlayerTarget(req); err == nil {
		t.Fatal("stale permission")
	}
	p.durable.Flags = FlagSafetyOff
	if check, err := e.CheckPlayerTarget(req); err != nil || !check.Unlawful {
		t.Fatal(check, err)
	}
}
