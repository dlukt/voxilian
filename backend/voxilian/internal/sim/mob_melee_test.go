package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestPunchAndMobStrikeHaveIndependentDamageAndTiming(t *testing.T) {
	var events []CombatEvent
	e := mustEngine(t, 20, EngineDeps{
		Clock: newManualClock(), RNG: &scriptRNG{}, Equipment: testEquipment,
		CombatEvents: func(ev CombatEvent) { events = append(events, ev) },
	})
	rat := creature(1071, 0)
	rat.Level, rat.Difficulty, rat.Flags = 23, 1, MobAggressive|MobFast|MobSwitch
	if err := e.InstallPopulation([]MobProfile{rat}); err != nil {
		t.Fatal(err)
	}
	id := fighter(t, e, 2, world.Vec3{X: 1}, 20, PlayerDurableState{})
	before, err := e.Mob(1)
	if err != nil {
		t.Fatal(err)
	}
	punch, err := e.PlayerAttack(id, 1)
	if err != nil || punch.Applied == 0 || punch.Stroke != 430 {
		t.Fatal("expected a landed punch", punch, err)
	}
	after, err := e.Mob(1)
	if err != nil || before.HP-after.HP != punch.Applied {
		t.Fatal("punch damage", before.HP, after.HP, punch, err)
	}
	check := func(wantEvents, wantHP, damage int, source, target EntityID) {
		t.Helper()
		player, err := e.PlayerView(id)
		if err != nil || player.Status.Vitals.HP != wantHP || len(events) != wantEvents {
			t.Fatalf("HP %d, events %+v, err %v", player.Status.Vitals.HP, events, err)
		}
		last := events[len(events)-1]
		if last.Source != source || last.Target != target || last.Effect != EffectHit || last.Amount != damage {
			t.Fatal("wrong combat result", last)
		}
	}
	// Target acquisition from a punch cannot deal damage. Only advancing
	// the simulation to the monster's next attack can hurt the player.
	check(1, 20, punch.Applied, id, 1)
	e.Step()
	check(2, 18, 2, 1, id)
	steps(t, e, 19)
	check(2, 18, 2, 1, id)
	e.Step() // A second strike lands even with no further player input.
	check(3, 16, 2, 1, id)
}

func TestMobMeleeUsesEquipmentAndCooldown(t *testing.T) {
	for _, test := range []struct {
		name string
		gear []PlayerInventoryItemState
		roll uint64
		want int
	}{
		{"normal", nil, 0, 10},
		{"armor", []PlayerInventoryItemState{gearItem(3, "chest")}, 0, 6},
		{"miss", nil, 99, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var events []CombatEvent
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{vals: []uint64{0, test.roll, 0, 0}}, Clock: newManualClock(), Equipment: testEquipment, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }})
			m := creature(1, 0)
			m.Flags = MobAggressive
			m.MinDamage = 10
			m.MaxDamage = 10
			m.Attack = DamageSignature{Weapon: uint32(ResistWeaponBludgeon)}
			if err := e.InstallPopulation([]MobProfile{m}); err != nil {
				t.Fatal(err)
			}
			id := fighter(t, e, 2, world.Vec3{X: 2}, 40, PlayerDurableState{Items: test.gear})
			steps(t, e, 20)
			v, err := e.PlayerView(id)
			if err != nil || len(events) != 1 || events[0].Amount != test.want || events[0].Target != id || events[0].Source != 1 || v.Status.Vitals.HP != 40-test.want {
				t.Fatalf("v=%+v events=%+v %v", v, events, err)
			}
			if test.want == 0 && v.Durable.Flags&evadedAttack == 0 || test.want > 0 && v.Durable.Flags&tookDamage == 0 {
				t.Fatal("missing defense flags")
			}
			e.Step()
			if len(events) != 2 || events[1].Tick != 21 {
				t.Fatal(events)
			}
		})
	}
}

func TestMobMeleeDamageCapAndDeathHandoff(t *testing.T) {
	var r *fakeDeathReservation
	var events []CombatEvent
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), DeathRuntime: DeathRuntime{Cost: 90, NowSeconds: func() int64 { return 1000 }, Underworld: world.Vec3{X: 512}, Reserve: func() (ImmediateDeathWorkReservation, error) { return r, nil }}, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }})
	m := creature(193, 0)
	m.Flags = MobAggressive
	m.MinDamage = 40
	m.MaxDamage = 40
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	id := fighter(t, e, 1, world.Vec3{X: 1}, 20, PlayerDurableState{})
	r = newFakeReservation(e, id)
	e.Step()
	if len(events) != 1 || events[0].Amount != 7 {
		t.Fatalf("cap %+v", events)
	}
	steps(t, e, 70)
	if r.activateCalls != 1 || r.gotCapture.Killer != (DeathKillerIdentity{Kind: DeathKillerMob, MobID: 193}) || len(events) != 3 || events[2].Effect != EffectLethal {
		t.Fatalf("handoff %+v, events %+v", r.gotCapture, events)
	}
	if life, _, _ := e.PlayerLifeStateOf(id); life != PlayerLifeDeathPersisting {
		t.Fatal(life)
	}
}
