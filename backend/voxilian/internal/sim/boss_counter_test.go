package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestBossCountersOnlyPaidDirectedSpell(t *testing.T) {
	for _, tc := range []struct {
		kind    MobTraits
		school  int
		roll    uint64
		counter bool
	}{
		{MobLich, 1, 0, true}, {MobLich, 1, 1, false}, {MobLich, 2, 6, true},
		{MobLupoggKing, 1, 0, true}, {MobLupoggKing, 1, 1, false},
	} {
		s := SpellProfile{ID: 5, School: tc.school, Level: 1, Mana: 12, Range: 16, Effect: "attack", Min: 12, Max: 18, Harmful: true}
		e, a := casterFixture(t, 0, s)
		p, _ := e.registry.lookup(a)
		if tc.school == 2 {
			p.durable.Karma = -20
		}
		m := creature(13, 10)
		m.Flags = MobImmobile | tc.kind
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		before := p.vitals
		plan, err := e.BeginCast(a, 2, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		rng := &scriptRNG{vals: []uint64{tc.roll, 0, 0}}
		e.rng = rng
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeAborted); err != nil {
			t.Fatal(err)
		}
		if p.vitals != before || rng.at != 0 || p.cannotAttack(0) {
			t.Fatal(rng.at, p.vitals)
		}
		steps(t, e, 40)
		e.rng = &scriptRNG{vals: []uint64{0, tc.roll, 0, 0}}
		payNow(t, e, a, 2, s.ID)
		boss, _ := e.Mob(2)
		if (boss.HP == boss.MaxHP) != tc.counter || p.cannotAttack(40) != tc.counter || p.vitals.Mana != before.Mana-plan.Payment.ManaCharge {
			t.Fatal(tc, p.vitals, p.conditions, p.hold, boss)
		}
	}
}

func TestBossShotCounterAfterReceipt(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted} {
		var pending PlayerChange
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: rangedEquipment, AutomaticChanges: func(c PlayerChange) bool { pending = c; return true }})
		q := reagentStack(42, 13, 2)
		q.Slot = "quiver"
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(10, "hand"), q}})
		m := creature(13, -7)
		m.Flags = MobImmobile | MobLupoggKing
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		rng := &scriptRNG{vals: []uint64{0}}
		e.rng = rng
		hit, err := e.PlayerAttack(a, 2)
		if err != nil || !hit.Pending || rng.at != 0 {
			t.Fatal(err, hit, rng.at)
		}
		v, err := e.FinishPlayerChange(pending.Token, outcome)
		p, _ := e.registry.lookup(a)
		boss, _ := e.Mob(2)
		committed := outcome == ChangeCommitted
		if err != nil || boss.HP != boss.MaxHP || p.heldAt(0) != committed || (v.direct(42).Qty == 1) != committed || (rng.at > 0) != committed {
			t.Fatal(outcome, err, boss, p.hold, rng.at)
		}
	}
}

func TestResistedBossControlStillCancelsDirectedCast(t *testing.T) {
	s := SpellProfile{ID: 5, School: 1, Level: 1, Mana: 12, Range: 16, Effect: "attack", Min: 12, Max: 18, Harmful: true}
	var events []CombatEvent
	e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s, restoreProfile("free_action", 151))
	payNow(t, e, b, a, 151)
	m := creature(13, 10)
	m.Flags = MobImmobile | MobLupoggKing
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	events = nil
	payNow(t, e, a, 3, 5)
	p, _ := e.registry.lookup(a)
	boss, _ := e.Mob(3)
	if p.heldAt(0) || boss.HP != boss.MaxHP || len(events) != 3 || events[1].Effect != EffectCastResolved || events[2].Effect != EffectInterrupted {
		t.Fatal(p.hold, boss, events)
	}
}

func TestDisabledBossCannotCounter(t *testing.T) {
	s := SpellProfile{ID: 5, School: 1, Level: 1, Mana: 12, Range: 16, Effect: "attack", Min: 12, Max: 18, Harmful: true}
	e, a := casterFixture(t, 0, s)
	m := creature(13, 10)
	m.Flags = MobImmobile | MobLupoggKing
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	boss, _ := e.registry.lookup(2)
	if !e.applyHold(boss, a, 3, false) {
		t.Fatal("hold failed")
	}
	payNow(t, e, a, 2, 5)
	p, _ := e.registry.lookup(a)
	if p.heldAt(0) || boss.mob.hp != 28 {
		t.Fatal(p.hold, boss.mob.hp)
	}
}
