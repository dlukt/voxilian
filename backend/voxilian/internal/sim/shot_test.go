package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestCommittedShot(t *testing.T) {
	for _, tc := range []struct {
		name            string
		qty             int32
		roll            uint64
		outcome         ChangeOutcome
		move, busy, hit bool
	}{
		{"hit", 2, 0, ChangeCommitted, false, false, true},
		{"last", 1, 0, ChangeCommitted, false, false, true},
		{"miss", 1, 99, ChangeCommitted, false, false, false},
		{"lost target", 1, 0, ChangeCommitted, true, false, false},
		{"abort", 2, 0, ChangeAborted, false, false, false},
		{"saturated", 1, 0, ChangeAborted, false, true, false},
		{"uncertain", 1, 0, ChangeUncertain, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pending PlayerChange
			rng := &scriptRNG{vals: []uint64{tc.roll, 4}}
			var effects []CombatEvent
			e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Equipment: rangedEquipment, CombatEvents: func(ev CombatEvent) { effects = append(effects, ev) }, AutomaticChanges: func(c PlayerChange) bool { pending = c; return !tc.busy }})
			q := reagentStack(42, 13, tc.qty)
			q.Slot = "quiver"
			d := PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(10, "hand"), q}, Skills: []PlayerAbilityState{{ID: 425, Ability: 80}, {ID: 456, Ability: 80}}}
			a := fighter(t, e, 1, world.Vec3{X: 31}, 40, d)
			b := fighter(t, e, 2, world.Vec3{X: 48}, 40, PlayerDurableState{Flags: FlagOutlaw})
			r, err := e.PlayerAttack(a, b)
			if tc.busy {
				if !errors.Is(err, ErrPlayerBusy) {
					t.Fatal(err)
				}
			} else if err != nil || !r.Pending || r.Stroke != 425 {
				t.Fatal(r, err)
			}
			if len(effects) > 0 || rng.at != 0 || len(pending.Debits) != 1 || pending.Debits[0] != (StackDebit{ItemID: 42, ProtoID: 13, Before: tc.qty, Amount: 1}) || pending.After.Status.Vitals.Exertion != StandardSwingExertionCost {
				t.Fatalf("before receipt %+v %v", r, pending.Debits)
			}
			if tc.move {
				if err = e.SetPosition(b, world.Vec3{X: 48.001}); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.busy {
				if _, err = e.PlayerAttack(a, b); !errors.Is(err, ErrPlayerBusy) {
					t.Fatal(err)
				}
				pending.After.Durable.Items[0].Qty = 999
				_, err = e.FinishPlayerChange(pending.Token, tc.outcome)
				if tc.outcome == ChangeUncertain {
					if !errors.Is(err, ErrPlayerRecoveryRequired) {
						t.Fatal(err)
					}
					if _, err = e.PlayerView(a); !errors.Is(err, ErrPlayerRecoveryRequired) {
						t.Fatal(err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err = e.FinishPlayerChange(pending.Token, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
				t.Fatal(err)
			}
			v, err := e.PlayerView(a)
			if err != nil || v.direct(10).Qty != 1 {
				t.Fatal(v, err)
			}
			remaining := tc.qty
			if tc.outcome == ChangeCommitted {
				remaining--
			}
			ammo := v.direct(42)
			if remaining == 0 && ammo != nil || remaining > 0 && (ammo == nil || ammo.Qty != remaining) {
				t.Fatalf("ammo %+v, want %d", ammo, remaining)
			}
			victim, _, _ := e.PlayerVitalsOf(b)
			if tc.hit {
				// (6 + bow 2)*90/100 + (80+1)*5/100
				if victim.HP != 29 || len(effects) != 1 || effects[0].Amount != 11 {
					t.Fatalf("hp %d: %+v", victim.HP, effects)
				}
			} else if victim.HP != 40 {
				t.Fatal("unpaid or missed damage", victim)
			}
			if (tc.move || tc.outcome != ChangeCommitted) && rng.at != 0 {
				t.Fatal("roll escaped", rng.at)
			}
			if _, err = e.PlayerAttack(a, b); !errors.Is(err, ErrCombatCooldown) {
				t.Fatal("cooldown", err)
			}
		})
	}
}

func TestRejectMismatchedOrEmptyQuiver(t *testing.T) {
	for _, proto := range []int64{0, 16} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: rangedEquipment, AutomaticChanges: func(PlayerChange) bool { t.Fatal("invalid debit"); return false }})
		d := PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(10, "hand")}}
		if proto != 0 {
			d.Items = append(d.Items, gearItem(proto, "quiver"))
		}
		a := fighter(t, e, 1, world.Vec3{}, 40, d)
		b := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{Flags: FlagOutlaw})
		if _, err := e.PlayerAttack(a, b); !errors.Is(err, ErrActionDenied) {
			t.Fatal(err)
		}
		if _, err := e.PlayerAttack(a, b); !errors.Is(err, ErrCombatCooldown) {
			t.Fatal(err)
		}
	}
}

func TestPaidRangedHuntThroughMobDefenses(t *testing.T) {
	var c PlayerChange
	var events []CombatEvent
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: rangedEquipment, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }, AutomaticChanges: func(x PlayerChange) bool { c = x; return true }})
	m := creature(1, 10)
	m.Flags = MobUndead
	m.Resists = []ResistanceEntry{{Tag: ResistWeaponBludgeon, Value: 50}}
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	id := fighter(t, e, 5, world.Vec3{}, 20, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(10, "hand"), gearItem(14, "quiver")}, Skills: []PlayerAbilityState{{ID: 425, Ability: 50}, {ID: 456, Ability: 79}}})
	r, err := e.PlayerAttack(id, 1)
	if err != nil || !r.Pending || r.Stroke != 425 || r.Defense != 360 || r.Unlawful {
		t.Fatal(r, err)
	}
	if m, _ := e.Mob(1); m.HP != 36 || m.Target != 0 {
		t.Fatal("speculative aggro", m)
	}
	v, err := e.FinishPlayerChange(c.Token, ChangeCommitted)
	if err != nil || v.Durable.Flags&(FlagOutlaw|FlagMurderer) != 0 || !v.Status.Safety || v.direct(14) != nil {
		t.Fatal(v, err)
	}
	// Minimum silver vs undead is 5, plus 2 from the bow. Fire
	// scales to 6, plus 4 proficiency damage.
	b, _ := e.Mob(1)
	if b.Target != id || b.HP != 26 || len(events) != 1 || events[0].Amount != 10 {
		t.Fatal(b, events)
	}
}
