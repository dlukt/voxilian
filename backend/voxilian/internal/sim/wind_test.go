package sim

import "testing"

func TestWindsShotOnActualRelease(t *testing.T) {
	for _, tc := range []struct {
		draw        uint64
		remove, hit bool
	}{{29, false, false}, {30, false, true}, {0, true, true}} {
		var held PlayerChange
		var event CombatEvent
		e, a, b := spellPair(t, EngineDeps{Equipment: rangedEquipment, CombatEvents: func(ev CombatEvent) { event = ev }, AutomaticChanges: func(c PlayerChange) bool { held = c; return true }}, fieldProfile("winds", 25))
		p, _ := e.registry.lookup(a)
		q := reagentStack(42, 13, 1)
		q.Slot = "quiver"
		p.durable.Items = []PlayerInventoryItemState{gearItem(10, "hand"), q}
		p.durable.Skills = []PlayerAbilityState{{ID: 425, Ability: 80}, {ID: 456, Ability: 80}}
		payNow(t, e, b, b, 25)
		wind := e.roomAt(p, "winds")
		if wind == nil || wind.duration != 1200 {
			t.Fatal(wind)
		}
		rng := &scriptRNG{vals: []uint64{tc.draw, 0, 1, 1}}
		e.rng = rng
		result, err := e.PlayerAttack(a, b)
		if err != nil || !result.Pending || rng.at != 0 || result.Offense != 3*80+2*80+4*15+60+10 {
			t.Fatal(result, err, rng.at)
		}
		if tc.remove {
			e.endArea(wind)
		}
		view, err := e.FinishPlayerChange(held.Token, ChangeCommitted)
		if err != nil || view.direct(42) != nil || event.Target != b || (event.Effect == EffectHit) != tc.hit || p.combat.Aim != 25 {
			t.Fatal(tc, event, err)
		}
		if !tc.hit && (event.Effect != EffectMiss || rng.at != 1) {
			t.Fatal(rng.at, event)
		}
	}
}
