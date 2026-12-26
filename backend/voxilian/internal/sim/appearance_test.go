package sim

import "testing"

func TestPerViewerSensesAndInvisibility(t *testing.T) {
	inv, det, evil := restoreProfile("invisibility", 51), restoreProfile("detect_invisible", 123), restoreProfile("detect_evil", 125)
	inv.Target = "self"
	inv.School = 2
	inv.Duration, det.Duration, evil.Duration = 5, 1, 6
	e, a, b := spellPair(t, EngineDeps{}, inv, det, evil)
	pa, _ := e.registry.lookup(a)
	pb, _ := e.registry.lookup(b)
	pa.durable.Karma = -15
	view := func(viewer *entity) uint8 {
		return viewer.look(e.CurrentTick()).Project(pa.look(e.CurrentTick()), KindPlayer).Flags
	}
	payNow(t, e, a, a, inv.ID)
	if view(pb) != 1 {
		t.Fatal(view(pb))
	}
	l, err := e.defenderLoadout(pb, pa)
	if err != nil || len(l.defense) != 1 || l.defense[0].DefensePower != 66 {
		t.Fatal(l, err)
	}
	payNow(t, e, b, b, det.ID)
	if view(pb) != 2 || view(pa) != 1 {
		t.Fatal(view(pb), view(pa))
	}
	steps(t, e, 40)
	payNow(t, e, b, b, evil.ID)
	if view(pb) != 5 {
		t.Fatal(view(pb))
	}
	if v := pb.look(e.CurrentTick()).Project(pa.look(e.CurrentTick()), KindHostile); v.Flags != 1 {
		t.Fatal(v)
	}
	pa.durable.Karma = -21
	if v := pb.look(e.CurrentTick()).Project(pa.look(e.CurrentTick()), KindHostile); v.Flags != 5 {
		t.Fatal(v)
	}
	steps(t, e, 60)
	if view(pb) != 4 {
		t.Fatal(view(pb))
	}
	l, _ = e.defenderLoadout(pb, pa)
	if len(l.defense) != 0 {
		t.Fatal(l)
	}
}

func TestFadeBreakAndCloakChance(t *testing.T) {
	fade, cloak, good := restoreProfile("fade", 65), restoreProfile("cloak", 152), restoreProfile("detect_good", 124)
	fade.Target = "self"
	fade.School, good.School = 2, 2
	e, a, b := spellPair(t, EngineDeps{}, fade, cloak, good)
	pa, _ := e.registry.lookup(a)
	pb, _ := e.registry.lookup(b)
	pa.durable.Karma = -20
	payNow(t, e, a, a, fade.ID)
	if f := pa.condition("fade", 0); f == nil || f.duration != 330*20 {
		t.Fatal(f)
	}
	e.disruptAction(pa)
	if pa.look(0).Hidden {
		t.Fatal("interrupted fade")
	}
	payNow(t, e, b, b, cloak.ID)
	if f := pb.condition("cloak", 0); f == nil || f.amount != 26 || f.duration != 843*20 {
		t.Fatal(f)
	}
	steps(t, e, 40)
	payNow(t, e, a, a, good.ID)
	if got := pa.look(40).Project(pb.look(40), KindPlayer); got.Flags != 8 {
		t.Fatal(got)
	}
	pb.durable.Karma = 10
	if got := pa.look(40).Project(pb.look(40), KindPlayer); got.Flags != 0 {
		t.Fatal(got)
	}
}

type retryAppearance struct {
	last   Appearance
	called int
	allow  bool
}

func (r *retryAppearance) OnMovement(MovementUpdate) {}
func (r *retryAppearance) OnAppearance(id EntityID, v Appearance) bool {
	if id == 1 {
		r.last = v
		r.called++
	}
	return r.allow
}
func TestAppearanceRetriesAndClears(t *testing.T) {
	r := &retryAppearance{}
	fade := restoreProfile("fade", 65)
	fade.Target = "self"
	fade.Duration = 1
	e, a, _ := spellPair(t, EngineDeps{Movement: r}, fade)
	if a != 1 {
		t.Fatal(a)
	}
	payNow(t, e, a, a, fade.ID)
	e.Step()
	if !r.last.Hidden || r.called != 1 {
		t.Fatal(r)
	}
	r.allow = true
	steps(t, e, 18)
	if r.called != 2 || !r.last.Hidden {
		t.Fatal(r)
	}
	e.Step()
	if r.called != 3 || r.last.Hidden || r.last.Karma != 20 {
		t.Fatal(r)
	}
}
