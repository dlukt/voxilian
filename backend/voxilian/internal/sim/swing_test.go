package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func testEquipment(id int32) (Equipment, bool) {
	switch id {
	case 1:
		return Equipment{Slot: "hand", Kind: EquipWeapon, Proficiency: 452, Family: WeaponBludgeon, Quality: WeaponQualityNormal}, true
	case 2:
		return Equipment{Slot: "offhand", Kind: EquipShield, Defense: 10, Reduction: 3}, true
	case 3:
		return Equipment{Slot: "chest", Kind: EquipArmor, Defense: 20, Reduction: 3, Resists: []ResistanceEntry{{Tag: ResistWeaponBludgeon, Value: 25}}}, true
	}
	return Equipment{}, false
}

func gearItem(id int64, slot string) PlayerInventoryItemState {
	return PlayerInventoryItemState{ID: id, ProtoID: int32(id), Qty: 1, Slot: slot, Hits: 10, Enchants: []byte("{}")}
}

func TestSwingLoadoutAndCooldown(t *testing.T) {
	rng := &scriptRNG{vals: []uint64{0, 4, 0, 0, 0, 99}}
	e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Equipment: testEquipment})
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(1, "hand")}, Skills: []PlayerAbilityState{{ID: 421, Ability: 50}, {ID: 452, Ability: 79}}})
	b := fighter(t, e, 2, world.Vec3{X: 2}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(1, "pack"), gearItem(2, "offhand"), gearItem(3, "chest")}, Skills: []PlayerAbilityState{{ID: 402, Ability: 99}, {ID: 401, Ability: 20}, {ID: 404, Ability: 50}}})
	if _, err := e.prepareSwing(a, b); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("safety: %v", err)
	}
	if _, err := e.PlayerPersonalAction(a, PersonalAction{Kind: ToggleSafety}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 19)
	if _, err := e.prepareSwing(a, b); !errors.Is(err, ErrCombatCooldown) {
		t.Fatalf("denial consumed no cooldown: %v", err)
	}
	if rng.at != 0 {
		t.Fatal("illegal action drew rolls")
	}
	e.Step()
	s, err := e.prepareSwing(a, b)
	if err != nil {
		t.Fatal(err)
	}
	// Off=150+158+100+60+75. Def=0+60+60+80+60+20.
	// Base 8 -> Slash 6 plus 4. Two minimum reductions leave 8, then 25% resist.
	if s.Offense != 543 || s.Defense != 280 || !s.Hit.Landed || !s.Block.Succeeded || s.Raw != 10 || s.Damage != 6 || rng.at != 5 || !s.Unlawful {
		t.Fatalf("swing %+v draws %d", s, rng.at)
	}
	v, err := e.PlayerView(a)
	if err != nil || v.Status.Vitals.Exertion != 2000 || v.Durable.Flags&FlagOutlaw == 0 {
		t.Fatalf("cost %+v %v", v, err)
	}
	steps(t, e, 20)
	s, err = e.prepareSwing(a, b)
	if err != nil || s.Hit.Landed || s.Damage != 0 || rng.at != 6 {
		t.Fatalf("miss: %+v %v", s, err)
	}
	v, _ = e.PlayerView(a)
	if v.Status.Vitals.Exertion != 4000 {
		t.Fatal("no charge on miss")
	}
}

func TestSwingUnarmedAndInvalidEquipment(t *testing.T) {
	for _, tc := range []struct {
		name  string
		items []PlayerInventoryItemState
		ok    bool
	}{
		{"unarmed", nil, true}, {"unknown in pack", []PlayerInventoryItemState{gearItem(12, "pack")}, true},
		{"unknown equipped", []PlayerInventoryItemState{gearItem(4, "hand")}, false},
		{"spoofed slot", []PlayerInventoryItemState{gearItem(3, "hand")}, false},
		{"duplicate", []PlayerInventoryItemState{gearItem(1, "hand"), {ID: 5, ProtoID: 1, Qty: 1, Slot: "hand", Enchants: []byte("{}")}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: &scriptRNG{vals: []uint64{0, 3}}, Equipment: testEquipment})
			a := fighter(t, e, 1, world.Vec3{}, 30, PlayerDurableState{Items: tc.items})
			b := fighter(t, e, 2, world.Vec3{}, 30, PlayerDurableState{Flags: FlagOutlaw})
			s, err := e.prepareSwing(a, b)
			if (err == nil) != tc.ok || tc.ok && (s.Damage != 4 || s.Stroke != 430 || s.Proficiency != 450) {
				t.Fatalf("swing: %+v %v", s, err)
			}
			v, _, _ := e.PlayerVitalsOf(a)
			if (v.Exertion == 5000) != tc.ok {
				t.Fatal("unexpected charge")
			}
		})
	}
}
