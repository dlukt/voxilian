package sim

import "testing"

func TestBattleBlessAndCurseStackOnLandedSwing(t *testing.T) {
	bless := restoreProfile("bless", 11)
	curse := restoreProfile("karahols_curse", 66)
	curse.Target = "self"
	e, a, b := spellPair(t, EngineDeps{}, bless, curse)
	payNow(t, e, b, b, 66)
	payNow(t, e, a, b, 11)
	p, _ := e.registry.lookup(b)
	if x := p.condition("karahols_curse", e.CurrentTick()); x == nil || x.duration != 61*20 {
		t.Fatal(x)
	}
	if x := p.condition("bless", e.CurrentTick()); x == nil || x.duration != 146*20 {
		t.Fatal(x)
	}
	rng := &scriptRNG{vals: []uint64{0, 3, 1, 2}}
	e.rng = rng
	hit, err := e.PlayerAttack(b, a)
	// Offense 160 + 42 + (100 + 84), unarmed 4 + 1 + 1 + 2.
	if err != nil || hit.Offense != 386 || hit.Raw != 8 || hit.Applied != 8 || rng.at != 4 {
		t.Fatal(hit, rng.at, err)
	}
	steps(t, e, 61*20-1)
	if p.heldAt(e.CurrentTick()) {
		t.Fatal("early hold")
	}
	e.Step()
	if !p.heldAt(e.CurrentTick()) || p.hold.duration != 204 || p.condition("karahols_curse", e.CurrentTick()) != nil {
		t.Fatal(p.hold)
	}
	steps(t, e, 204)
	e.rng = &scriptRNG{}
	hit, err = e.PlayerAttack(b, a)
	if err != nil || hit.Offense != 202 || hit.Raw != 1 {
		t.Fatal(hit, err)
	}
}

func TestCursePurgeHoldsImmediately(t *testing.T) {
	curse := restoreProfile("karahols_curse", 66)
	curse.Target = "self"
	purge := restoreProfile("purge", 67)
	purge.Harmful = true
	e, a, b := spellPair(t, EngineDeps{}, curse, purge)
	payNow(t, e, b, b, 66)
	payNow(t, e, a, b, 67)
	p, _ := e.registry.lookup(b)
	if !p.heldAt(e.CurrentTick()) || p.hold.duration != 204 || p.condition("karahols_curse", e.CurrentTick()) != nil {
		t.Fatal(p.hold)
	}
}

func TestSuperStrengthExpiresWithoutAttributeDrift(t *testing.T) {
	s := restoreProfile("super_strength", 17)
	s.Duration = 1
	e, a, b := spellPair(t, EngineDeps{}, s)
	p, _ := e.registry.lookup(b)
	for _, tc := range []struct{ base, want int }{{30, 39}, {67, 70}} {
		p.naturalCombat.Might = tc.base
		p.refreshAttributes(e.CurrentTick())
		payNow(t, e, a, b, s.ID)
		if p.combat.Might != tc.want {
			t.Fatal(p.combat)
		}
		steps(t, e, 20)
		if p.combat != p.naturalCombat || p.combat.Might != tc.base {
			t.Fatal(p.combat)
		}
		steps(t, e, 20)
	}
}

func TestCurseBacklashDoesNotRestartAfterPause(t *testing.T) {
	for _, tc := range []struct{ late, remaining uint32 }{{50, 154}, {203, 1}, {204, 0}} {
		s := restoreProfile("karahols_curse", 66)
		s.Target = "self"
		e, a, _ := spellPair(t, EngineDeps{}, s)
		payNow(t, e, a, a, s.ID)
		p, _ := e.registry.lookup(a)
		e.tick.Store(61*20 + tc.late - 1)
		e.Step()
		if got := p.heldAt(e.CurrentTick()); got != (tc.remaining != 0) || got && p.hold.duration != tc.remaining {
			t.Fatal(tc, p.hold)
		}
	}
}
