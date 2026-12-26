package sim

import (
	"errors"
	"testing"
)

func burstFixture(t *testing.T, s SpellProfile) (*Engine, *entity, *int64, *PlayerChange, *[]CombatEvent) {
	t.Helper()
	var pending PlayerChange
	var events []CombatEvent
	now := int64(42 * 86400)
	e, id, _ := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, AutomaticChanges: func(c PlayerChange) bool { pending = c; return true }, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s)
	p, _ := e.registry.lookup(id)
	p.durable.Karma = -50
	p.durable.Advancement = []byte(`{"mana_nodes":{"1":6,"2":6,"512":12},"other":true}`)
	p.vitals.MaxMana = 44
	p.vitals.HP = 30
	return e, p, &now, &pending, &events
}

func TestNodeburstConfirmedReleaseAndDay(t *testing.T) {
	s := SpellProfile{ID: 73, Target: "self", Effect: "nodeburst", Mana: 1, School: 2, Level: 5}
	e, p, now, held, events := burstFixture(t, s)
	payNow(t, e, p.id, 0, s.ID)
	if p.vitals.Mana != 19 || p.vitals.MaxMana != 44 || p.vitals.HP != 30 || len(*events) != 1 || held.Token.EntityID != p.id {
		t.Fatal(p.vitals, *events, *held)
	}
	if _, err := e.FinishPlayerChange(held.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if _, err := e.FinishPlayerChange(held.Token, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatal(err)
	}
	state, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil || len(state.ManaNodes) != 2 || state.ManaNodes[1] != 6 || state.ManaNodes[512] != 12 || state.NodeburstDay == nil || *state.NodeburstDay != 42 || string(state.extra["other"]) != "true" {
		t.Fatal(string(p.durable.Advancement), err)
	}
	if p.vitals.Mana != 32 || p.vitals.HP != 36 || p.vitals.MaxMana != 38 || len(*events) != 2 || (*events)[1].Effect != EffectCastResolved {
		t.Fatal(p.vitals, *events)
	}
	for _, day := range []int64{42, 41} {
		*now = day * 86400
		steps(t, e, 40)
		if _, err := e.BeginCast(p.id, 0, 73); !errors.Is(err, ErrActionDenied) || p.change != nil {
			t.Fatal(day, err)
		}
	}
	*now = 43 * 86400
	steps(t, e, 40)
	payNow(t, e, p.id, 0, 73)
	if _, err := e.FinishPlayerChange(held.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	state, _ = DecodeAdvancement(p.durable.Advancement)
	if len(state.ManaNodes) != 1 || state.ManaNodes[512] != 12 || *state.NodeburstDay != 43 {
		t.Fatal(string(p.durable.Advancement))
	}
}

func TestNodeburstAbortedInterruptedAndMissingNode(t *testing.T) {
	for _, cast := range []int{0, 3000} {
		s := SpellProfile{ID: 73, Target: "self", Effect: "nodeburst", Mana: 1, School: 2, Level: 5, CastMS: cast}
		e, p, _, held, events := burstFixture(t, s)
		before := string(p.durable.Advancement)
		plan, err := e.BeginCast(p.id, 0, 73)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if cast == 0 {
			if _, err = e.FinishPlayerChange(held.Token, ChangeAborted); err != nil || len(*events) != 2 || (*events)[1].Effect != EffectCastFailed {
				t.Fatal(err, *events)
			}
		} else {
			if _, _, err = e.PlayerLoseHealth(p.id, 1, false); err != nil || held.Token.EntityID != 0 {
				t.Fatal(err, *held)
			}
		}
		if string(p.durable.Advancement) != before || p.vitals.MaxMana != 44 || p.vitals.Mana != 19 {
			t.Fatal(p.vitals, string(p.durable.Advancement))
		}
		p.durable.Advancement = []byte("{}")
		steps(t, e, 40)
		if _, err = e.BeginCast(p.id, 0, 73); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
	}
}
