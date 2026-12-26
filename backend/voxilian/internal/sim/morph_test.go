package sim

import "testing"

func TestMorphHealthNeverLeaksIntoSaves(t *testing.T) {
	for _, tc := range []struct{ level, want int }{{1, 20}, {100, 89}} {
		form := formProfile("morph", 104)
		e, a, _ := spellPair(t, EngineDeps{}, form)
		p, _ := e.registry.lookup(a)
		m := formBeast(7, "rat", tc.level)
		if err := e.applyMorph(p, &pendingCast{spell: form, power: 99}, &m); err != nil {
			t.Fatal(err)
		}
		if p.vitals.MaxHP != tc.want || p.vitals.BaseMaxHP != 40 || p.vitals.HP != 40 {
			t.Fatal(p.vitals)
		}
		if v := p.view().Status.DurableVitals(); v.MaxHP != 40 || v.HP != 40 {
			t.Fatal(v)
		}
		v, _, err := e.PlayerAdjustMaxHP(a, 2)
		if err != nil || v.MaxHP != tc.want+2 {
			t.Fatal(v, err)
		}
		if v = p.view().Status.DurableVitals(); v.MaxHP != 42 {
			t.Fatal(v)
		}
		e.endCondition(p, "morph", 0)
		if p.vitals.MaxHP != 42 || p.vitals.HP != 40 {
			t.Fatal(p.vitals)
		}
	}
}
func TestMorphDeathRestoresMaxHPBeforeCapture(t *testing.T) {
	var r *fakeDeathReservation
	form := formProfile("morph", 104)
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: fatalTestRuntime(&r)}, form)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	m := formBeast(7, "rat", 1)
	if err := e.applyMorph(q, &pendingCast{spell: form, power: 99}, &m); err != nil {
		t.Fatal(err)
	}
	r = newFakeReservation(e, b)
	if result, err := e.damagePlayer(p, q, 40, 0, false); err != nil || !result.Killed {
		t.Fatal(result, err)
	}
	if r.gotCapture.Vitals.MaxHP != 40 {
		t.Fatal(r.gotCapture.Vitals)
	}
	if _, _, err := e.PlayerAcceptImmediateDeathCompletion(fatalTestCompletion(r)); err != nil || q.vitals.MaxHP != 40 || q.conditions["morph"] != nil {
		t.Fatal(q.vitals, err)
	}
}
