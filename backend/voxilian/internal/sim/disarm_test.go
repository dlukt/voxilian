package sim

import (
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestDisarmRolls(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wield   bool
		weapon  Equipment
		brawl   int
		touch   bool
		wantMod int
		ok      bool
	}{
		{"beginner", false, Equipment{}, 39, false, 0, false},
		{"brawler", false, Equipment{}, 40, false, -60, true},
		{"touch", true, Equipment{}, 90, true, -10, true},
		{"bow", true, Equipment{Ranged: true}, 0, false, -90, true},
		{"high thrust", true, Equipment{Family: WeaponThrust, Quality: WeaponQualityHigh}, 0, false, 15, true},
		{"low bludgeon", true, Equipment{Family: WeaponBludgeon, Quality: WeaponQualityLow}, 0, false, -10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := disarmModifier(loadout{armed: tc.wield, weapon: tc.weapon}, tc.touch, tc.brawl)
			if ok != tc.ok || m != tc.wantMod {
				t.Fatalf("modifier %d %v", m, ok)
			}
		})
	}
	// A=20, S=75, M=10 yields (60+20+1+10)/10 = 9.
	for roll := 1; roll <= 100; roll++ {
		if disarmRoll(forceRoll(roll), 75, 20, 10) != (roll < 9) {
			t.Fatal(roll)
		}
		if disarmRoll(forceRoll(roll), 75, 0, 10) != (roll < 8) {
			t.Fatal("drop", roll)
		}
	}
}
func TestAutomaticDisarmMob(t *testing.T) {
	for _, test := range []struct {
		skill, brawl int16
		seconds      int
	}{
		{0, 99, 0}, {80, 39, 0}, {99, 40, 2}, {75, 90, 4}, {99, 99, 6},
	} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: testEquipment})
		e.tick.Store(math.MaxUint32 - 10)
		m := creature(1, 1)
		m.Flags = MobAggressive
		m.MinDamage, m.MaxDamage = 2, 2
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		d := PlayerDurableState{Skills: []PlayerAbilityState{{ID: 450, Ability: test.brawl}}}
		if test.skill > 0 {
			d.Skills = append(d.Skills, PlayerAbilityState{ID: 406, Ability: test.skill})
		}
		a := fighter(t, e, 3, world.Vec3{}, 40, d)
		result, err := e.PlayerAttack(a, 1)
		if err != nil || result.Applied == 0 {
			t.Fatalf("swing %+v: %v", result, err)
		}
		view, _ := e.Mob(1)
		if view.Held != (test.seconds > 0) {
			t.Fatalf("%+v hold %+v", test, view)
		}
		spent, _, _ := e.PlayerVitalsOf(a)
		want := int64(5000)
		if test.seconds > 0 {
			want += 10000
		}
		if spent.Exertion != want {
			t.Fatalf("swing exertion %d want %d", spent.Exertion, want)
		}
		if test.seconds == 0 {
			continue
		}
		steps(t, e, 20)
		if _, err = e.PlayerAttack(a, 1); err != nil {
			t.Fatal(err)
		}
		steps(t, e, test.seconds*20-21)
		view, _ = e.Mob(1)
		v, _, _ := e.PlayerVitalsOf(a)
		if !view.Held || v.HP != 40 || view.Entity.Position.X != 1 {
			t.Fatalf("%+v: early action %+v hp %d", test, view, v.HP)
		}
		e.Step()
		if view, _ = e.Mob(1); view.Held {
			t.Fatal("stun was extended")
		}
		steps(t, e, 20)
		if v, _, _ = e.PlayerVitalsOf(a); v.HP == 40 {
			t.Fatal("did not resume attacking")
		}
	}
}

func TestMissCannotDisarm(t *testing.T) {
	rng := forceRoll(100)
	e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Equipment: testEquipment})
	if err := e.InstallPopulation([]MobProfile{creature(1, 1)}); err != nil {
		t.Fatal(err)
	}
	a := fighter(t, e, 3, world.Vec3{}, 40, PlayerDurableState{Skills: []PlayerAbilityState{{ID: 406, Ability: 99}}, Items: []PlayerInventoryItemState{gearItem(1, "hand")}})
	before := rng.at
	result, err := e.PlayerAttack(a, 1)
	if err != nil || result.Hit.Landed || rng.at != before+1 {
		t.Fatalf("miss: %+v %v, draws %d", result, err, rng.at-before)
	}
}
