package sim

import "testing"

func durationFixture(t *testing.T, effect string, id uint16) (*Engine, EntityID, EntityID) {
	t.Helper()
	song := songProfile(effect, id, 5)
	defense := restoreProfile("deflect", 138)
	defense.CastMS = 4000
	e, a, b := spellPair(t, EngineDeps{}, song, defense)
	p, _ := e.registry.lookup(a)
	p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
	return e, a, b
}

func TestWarpTimeAppliedAtPlanningAndPayment(t *testing.T) {
	e, a, b := durationFixture(t, "warp_time", 122)
	payNow(t, e, a, a, 122)
	plan, err := e.BeginCast(b, b, 138)
	if err != nil || plan.TranceTicks != 141 {
		t.Fatal(plan, err)
	}
	if err = e.PlayerStartResting(a); err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(b)
	if p.trance == nil || p.trance.duration != 87 {
		t.Fatal(p.trance)
	}
}

func TestWarpTimeTracksOnlyRemainingTicks(t *testing.T) {
	e, a, b := durationFixture(t, "warp_time", 122)
	plan, err := e.BeginCast(b, b, 138)
	if err != nil || plan.TranceTicks != 87 {
		t.Fatal(plan, err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(b)
	steps(t, e, 20)
	payNow(t, e, a, a, 122)
	e.Step()
	if p.trance == nil || p.trance.start != 21 || p.trance.duration != 108 {
		t.Fatal(p.trance)
	}
	steps(t, e, 9)
	if err = e.PlayerStartResting(a); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if p.trance == nil || p.trance.start != 31 || p.trance.duration != 61 {
		t.Fatal(p.trance)
	}
	steps(t, e, 60)
	if p.trance == nil || p.vitals.Mana != 20-plan.Payment.ManaCharge {
		t.Fatal(p.trance, p.vitals)
	}
	e.Step()
	if p.trance != nil || p.condition("deflect", 92) == nil {
		t.Fatal(p.trance, p.conditions)
	}
}

func TestManaConvergenceBoostBeforeClamp(t *testing.T) {
	e, a, b := durationFixture(t, "mana_convergence", 131)
	payNow(t, e, a, a, 131)
	plan, err := e.BeginCast(b, b, 138)
	if err != nil || plan.Power != 98 || plan.TranceTicks != 42 {
		t.Fatal(plan, err)
	}
}
