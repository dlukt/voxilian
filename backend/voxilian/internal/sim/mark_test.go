package sim

import (
	"errors"
	"testing"
)

func markedPair(t *testing.T) (*Engine, *entity, *entity) {
	t.Helper()
	e, a, b := spellPair(t, EngineDeps{})
	src, _ := e.registry.lookup(a)
	dst, _ := e.registry.lookup(b)
	dst.conditions = map[string]*timedSpell{"mark_of_dishonor": {spell: harmfulProfile("mark_of_dishonor", 44, "combatant"), source: a, amount: 35, duration: 20}}
	return e, src, dst
}
func TestMarkBoundsRestWithoutPersistingReduction(t *testing.T) {
	e, _, p := markedPair(t)
	if _, err := e.PlayerApplyExertion(p.id, 600000, false); err != nil {
		t.Fatal(err)
	}
	v, err := e.PlayerApplyRestExertion(p.id, -90000, 1)
	if err != nil || v.Vigor != 45 || v.RestThreshold != 80 {
		t.Fatal(v, err)
	}
	if _, err = e.PlayerApplyExertion(p.id, 50000, false); err != nil {
		t.Fatal(err)
	}
	v, err = e.PlayerApplyExertion(p.id, 0, true)
	if err != nil || v.Vigor != 45 || v.RestThreshold != 80 {
		t.Fatal(v, err)
	}
	p.restArmed, p.restDue = true, 1
	e.Step()
	view, err := e.PlayerView(p.id)
	if err != nil || view.Status.Vitals.Exertion != 0 || view.Status.Vitals.RestThreshold != 80 || view.Status.RestLimit() != 45 {
		t.Fatal(view.Status, err)
	}
	steps(t, e, 19)
	v, err = e.PlayerApplyRestExertion(p.id, -90000, 1)
	if err != nil || v.Vigor != 54 || p.status().RestLimit() != 80 {
		t.Fatal(v, err)
	}
}
func TestMarkBoundsNormalAndOvercapHealing(t *testing.T) {
	e, src, p := markedPair(t)
	if _, _, err := e.PlayerAdjustMaxHP(p.id, 10); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.PlayerLoseHealth(p.id, 3, false); err != nil {
		t.Fatal(err)
	}
	v, n, err := e.PlayerGainHealthNormal(p.id, 8)
	if err != nil || v.HP != 40 || n != 3 || p.healthArmed {
		t.Fatal(v, n, err, p.healthArmed)
	}
	v, n, err = e.PlayerGainHealthOvercap(p.id, 30)
	if err != nil || v.HP != 40 || n != 0 {
		t.Fatal(v, n, err)
	}
	if _, err = e.planVitalTransfer(src, p, "breath_of_life", 42); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	p.healthArmed, p.healthDue, p.actedSinceEntry = true, 1, true
	e.Step()
	if p.vitals.HP != 40 || p.healthArmed {
		t.Fatal(p.vitals, p.healthArmed)
	}
	steps(t, e, 19)
	if !p.healthArmed {
		t.Fatal("health deadline not resumed")
	}
	v, n, err = e.PlayerGainHealthOvercap(p.id, 30)
	if err != nil || v.HP != 70 || n != 30 {
		t.Fatal(v, n, err)
	}
}

func TestMarkBoundsStagedRecoveryImage(t *testing.T) {
	_, _, p := markedPair(t)
	next := p.view()
	next.Status.Vitals.HP, next.Status.Vitals.MaxHP = 52, 52
	change, err := p.holdChange(next, 0, nil)
	if err != nil || change.After.Status.Vitals.HP != 40 || p.change.after.Status.Vitals.HP != 40 {
		t.Fatal(change.After.Status.Vitals, err)
	}
}
