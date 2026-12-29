package sim

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestImprovementGolden(t *testing.T) {
	for _, tt := range []struct {
		name          string
		input         Improvement
		first, second int
	}{
		{"skill", Improvement{Ability: 49, TargetLevel: 75, Requisite: 25, Intellect: 35, Level: 3, Base: 20, Others: 8, Rate: 100}, 27, 47},
		{"skill soft cap", Improvement{Ability: 50, Requisite: 25, Intellect: 35, Level: 3, Base: 20, Others: 8, Rate: 100}, 27, 7},
		{"spell soft cap", Improvement{Spell: true, Ability: 50, Requisite: 25, Intellect: 35, Level: 3, Base: 20, Others: 8, Rate: 100, SchoolCasts: 105}, 27, 13},
		{"floor after hard room", Improvement{Ability: 95, Requisite: 40, Intellect: 1, Level: 6, Base: 20, Others: 60, TargetLevel: 5, Rate: 75, Hard: true}, 20, 5},
		{"max", Improvement{Spell: true, Ability: 2, Requisite: 70, Intellect: 70, Level: 1, Base: 80, TargetLevel: 200, Rate: 100}, 136, 99},
		{"bonuses", Improvement{Ability: 2, Requisite: 30, Intellect: 50, Level: 2, Base: 20, Rate: 100, Flag: 10, Faction: 3, SwingBonus: 5}, 36, 82},
	} {
		t.Run(tt.name, func(t *testing.T) {
			one, two, err := tt.input.Chances()
			if err != nil || one != tt.first || two != tt.second {
				t.Fatalf("got (%d,%d) %v, want (%d,%d)", one, two, err, tt.first, tt.second)
			}
		})
	}
}
func TestImprovementBoundaries(t *testing.T) {
	for _, tt := range []struct {
		rolls                  []uint64
		ability, points, draws int
		due                    int64
	}{
		{[]uint64{27}, 49, 0, 1, 0}, // 28 > 27
		{[]uint64{26, 47}, 49, 0, 2, 0},
		{[]uint64{26, 46, 0}, 50, 1, 3, 900001},
		{[]uint64{0, 0, 420000}, 50, 1, 3, 1320001},
	} {
		r := &scriptRNG{vals: tt.rolls}
		a, _ := DecodeAdvancement([]byte("{}"))
		p, err := a.Practice(r, 1, 7, Improvement{Ability: 49, TargetLevel: 75, Requisite: 25, Intellect: 35, Level: 3, Base: 20, Others: 8, Rate: 100})
		if err != nil || p != tt.ability || r.at != tt.draws || a.Points != tt.points || a.DueMS != tt.due {
			t.Fatalf("%v gained %d with %+v after %d draws: %v", tt.rolls, p, a, r.at, err)
		}
	}
}

func TestAdvancementRoundTripWindow(t *testing.T) {
	a, err := DecodeAdvancement([]byte(`{"adv_points":9,"adv_timer_due":100,"gain_chance":-9,"school_casts":{"1":40,"2":8},"unknown":{"precise":9007199254740993}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := &scriptRNG{vals: []uint64{0}}
	in := Improvement{Spell: true, Ability: 1, Requisite: 50, Intellect: 10, Level: 1, Base: 100, Rate: 100}
	if got, err := a.Practice(r, 99, 1, in); err != nil || got != 2 || a.DueMS != 100 || a.Points != 10 || r.at != 2 || a.Casts[1] != 0 || a.Casts[2] != 8 {
		t.Fatalf("gain %d %+v %v", got, a, err)
	}
	if got, err := a.Practice(r, 99, 1, in); err != nil || got != 1 || a.Casts[1] != 1 || r.at != 2 {
		t.Fatalf("cap %d %+v %v", got, a, err)
	}
	data, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) != nil || string(obj["unknown"]) != `{"precise":9007199254740993}` {
		t.Fatal(string(data))
	}
	a, err = DecodeAdvancement(data)
	if err != nil || a.GainChance != -9 || a.Expire(99) || !a.Expire(100) || a.Expire(101) || a.Points != 0 || a.DueMS != 0 {
		t.Fatalf("expiry %+v %v", a, err)
	}
	data, _ = a.Encode()
	obj = nil
	if json.Unmarshal(data, &obj) != nil || obj["adv_timer_due"] != nil {
		t.Fatal(string(data))
	}
	if err := a.Charge(r, 101, 4); err != nil || a.Points != 4 || a.DueMS != 900101 {
		t.Fatalf("restart %+v %v", a, err)
	}
	if err := a.Charge(r, 102, 4); err != nil || a.Points != 8 || a.DueMS != 900101 {
		t.Fatal(err)
	}
	if !errors.Is(a.Charge(r, 103, 4), ErrActionDenied) || a.Points != 8 {
		t.Fatal("overspend")
	}
}
func TestAdvancementSwingChecks(t *testing.T) {
	for _, tt := range []struct {
		roll uint64
		want uint16
	}{{59, 421}, {60, 452}} {
		r := &scriptRNG{vals: []uint64{tt.roll}}
		var a Advancement
		for i := range 150 {
			pick, bonus, err := a.Swing(r, 421, 452, true)
			if err != nil {
				t.Fatal(err)
			}
			if i+1 < 75 {
				if pick != 0 || bonus != 0 {
					t.Fatal(i)
				}
			} else if pick != tt.want || bonus != (i+1)/75 {
				t.Fatal(i, pick, bonus)
			}
		}
		if r.at != 76 { // Each hit from 75 through 150.
			t.Fatal(r.at)
		}
		data, _ := a.Encode()
		b, err := DecodeAdvancement(data)
		if err != nil || b.Swings != 150 || b.Proficiency != 452 {
			t.Fatalf("counter loss %s %v", data, err)
		}
		pick, bonus, err := b.Swing(r, 421, 451, true)
		if err != nil || b.Swings != 1 || b.Proficiency != 451 || pick != 0 || bonus != 0 || r.at != 76 {
			t.Fatal("switch did not reset")
		}
	}
}

func TestReadyMissCountsTowardBonusWithoutRolling(t *testing.T) {
	a := Advancement{Proficiency: 450, Swings: 149}
	if id, bonus, err := a.Swing(nil, 430, 450, false); err != nil || id != 0 || bonus != 0 {
		t.Fatal("rolled on a miss", id, bonus, err)
	}
	if a.Swings != 150 || a.WeaponPractice() != (WeaponPractice{Proficiency: 450, Swings: 75, Threshold: 75}) {
		t.Fatal("lost ready practice", a.Swings, a.WeaponPractice())
	}
	if id, bonus, err := a.Swing(&scriptRNG{}, 430, 450, true); err != nil || id != 430 || bonus != 2 {
		t.Fatal("missing second group bonus on hit 151", id, bonus, err)
	}
}

func TestAdvancementRejectsInvalid(t *testing.T) {
	for _, raw := range []string{"null", "[]", `{"adv_points":11}`, `{"adv_points":null}`, `{"adv_timer_due":0}`, `{"school_casts":{"-1":4}}`, `{"school_casts":{"1":-2}}`, `{"weapon_swings":-1}`, `{"gain_chance":0.1}`} {
		if _, err := DecodeAdvancement([]byte(raw)); !errors.Is(err, ErrInvalidAdvancement) {
			t.Errorf("accepted %s: %v", raw, err)
		}
	}
}
