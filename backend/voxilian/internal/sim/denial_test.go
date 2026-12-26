package sim

import "testing"

func TestDenialDebtSurvivesDamageButNotPersistence(t *testing.T) {
	s := restoreProfile("denial", 105)
	s.Target = "self"
	e, a, b := spellPair(t, EngineDeps{}, s)
	if _, err := e.BeginCast(b, b, s.ID); err == nil {
		t.Fatal("sold at full HP")
	}
	if _, _, err := e.PlayerLoseHealth(a, 30, false); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, a, s.ID)
	p, _ := e.registry.lookup(a)
	c := p.condition("denial", 0)
	if c == nil || c.amount != 28 || c.duration != 52*20 || p.vitals.HP != 40 {
		t.Fatal(c, p.vitals)
	}
	v, err := e.PlayerView(a)
	if err != nil || v.Status.DurableVitals().HP != 12 || v.Status.Vitals.HP != 40 {
		t.Fatal(v, err)
	}
	if _, _, err := e.PlayerLoseHealth(a, 24, false); err != nil {
		t.Fatal(err)
	}
	if p.status().DurableVitals().HP != 1 {
		t.Fatal(p.status())
	}
	// Reconciliation of a later payment must keep the actual live HP.
	after := p.view()
	after.Status.Vitals.Mana--
	plan, err := p.holdChange(after, p.stomachAnchorTick, nil)
	if err != nil || plan.After.Status.DurableVitals().HP != 1 {
		t.Fatal(plan, err)
	}
	if _, err = e.FinishPlayerChange(plan.Token, ChangeCommitted); err != nil || p.vitals.HP != 16 {
		t.Fatal(p.vitals, err)
	}
	e.endCondition(p, "denial", 0)
	if p.vitals.HP != 1 || p.status().DurableVitals().HP != 1 {
		t.Fatal(p.vitals)
	}
	e.endCondition(p, "denial", 0)
	if p.vitals.HP != 1 {
		t.Fatal("double repayment")
	}
	if v.Status.DurableVitals().HP != 12 {
		t.Fatal("view was not detached")
	}
}

func TestDenialExpiresOnceAndNeverRevives(t *testing.T) {
	s := restoreProfile("denial", 105)
	s.Target, s.Duration = "self", 1
	e, a, b := spellPair(t, EngineDeps{}, s)
	for _, id := range []EntityID{a, b} {
		if _, _, err := e.PlayerLoseHealth(id, 30, false); err != nil {
			t.Fatal(err)
		}
		payNow(t, e, id, id, s.ID)
	}
	if _, _, err := e.PlayerLoseHealth(b, 40, false); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 19)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	if p.vitals.HP != 40 || q.status().DurableVitals().HP != 0 {
		t.Fatal(p.vitals, q.vitals)
	}
	steps(t, e, 2)
	if p.vitals.HP != 12 || q.vitals.HP != 0 {
		t.Fatal(p.vitals, q.vitals)
	}
}
