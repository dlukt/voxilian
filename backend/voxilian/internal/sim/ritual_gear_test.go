package sim

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBondFollowsEquipment(t *testing.T) {
	e, p, b := gearFixture(t, EngineDeps{Container: func(id int32) bool { return id == 3 }})
	target, err := e.heldEquipment(p, 1)
	if err != nil {
		t.Fatal(err)
	}
	target.attrs["hit"] = json.RawMessage("20")
	if err := target.applyRitual("bond", e.rng); err != nil {
		t.Fatal(err)
	}
	if target.ritualReady("bond") || !strings.Contains(target.description(false), "bond") || string(target.attrs["hit"]) != "20" {
		t.Fatal(target.description(false))
	}
	item := &p.durable.Items[0]
	item.Enchants, _ = json.Marshal(target.attrs)
	death := e.lethalInput(p, DeathKillerIdentity{})
	if death.Items[0].DropOnDeath || !death.Items[1].DropOnDeath || !e.prizeAllowed(*item, true) {
		t.Fatal(death.Items)
	}
	if _, err = e.planItemAction(ItemAction{Kind: PutItem, Actor: p.id, Item: 1, Container: 3}); err == nil {
		t.Fatal("hidden in bag")
	}
	if _, err = e.planItemAction(ItemAction{Kind: DropItem, Actor: p.id, Item: 1}); err != nil {
		t.Fatal(err)
	}
	if err = e.SetGifts(b, true); err != nil {
		t.Fatal(err)
	}
	plan, err := e.planItemAction(ItemAction{Kind: GiveItem, Actor: p.id, Target: b, Item: 1, Qty: 1})
	if err != nil || !e.keepOnDeath(plan.Players[1].Durable.Items[0]) {
		t.Fatal(err)
	}
	p.durable.Items = p.durable.Items[:1]
	if err = e.feign(p, &pendingCast{spell: feignProfile(), power: 50}); err != nil || e.channel(p.id) == nil {
		t.Fatal(err)
	}
}

func TestBloodInheritanceAndWornCurse(t *testing.T) {
	for roll := 1; roll <= 10; roll++ {
		e, p, _ := gearFixture(t, EngineDeps{})
		target, _ := e.heldEquipment(p, 1)
		rng := d100Rolls(roll, 1, 65, 84)
		if err := target.applyRitual("blood_inheritance", rng); err != nil {
			t.Fatal(err)
		}
		if target.ritualReady("blood_inheritance") {
			t.Fatal("repeated inheritance")
		}
		item := &p.durable.Items[0]
		item.Enchants, _ = json.Marshal(target.attrs)
		if roll < 4 {
			label := []string{"", "vampirism", "blinding", "paralysis"}[roll]
			if rng.at != 1 || !strings.Contains(target.description(false), label) || e.curseLocked(*item) {
				t.Fatal(roll, rng.at, target.description(false))
			}
			continue
		}
		e.deathRuntime.NowSeconds = func() int64 { return 1000000000000 }
		curse, active := e.gearEffect(*item, "curse")
		if rng.at != 4 || !active || curse.Power != 6 || !e.curseLocked(*item) || strings.Contains(target.description(false), "cursed") || !target.reveal(10) || !strings.Contains(target.description(false), "cursed") {
			t.Fatal(roll, curse, rng.at, target.description(false))
		}
		load, err := e.loadout(p)
		if err != nil || load.hitMod != -25 || load.damageBonus != -4 {
			t.Fatal(err, load)
		}
	}
}

func TestInheritedCurseStrictBoundaries(t *testing.T) {
	for i, roll := range []int{18, 19, 36, 51, 64, 75, 84, 91, 96, 99, 100} {
		if got := inheritancePower(2003, d100Rolls(roll)); got != i%10 {
			t.Fatal(roll, got)
		}
	}
	for id, n := range map[int32]int{1: 3, 2004: 3, 2001: 2, 2002: 2, 2005: 1} {
		rng := d100Rolls(19, 51, 96)
		if v := inheritancePower(id, rng); rng.at != n || v != []int{0, 1, 3, 8}[n] {
			t.Fatal(id, v, rng.at)
		}
	}
}

func TestRitualGearRejections(t *testing.T) {
	e, p, _ := gearFixture(t, EngineDeps{})
	for _, raw := range []string{`{"shroud":{"power":10,"until":110}}`, `{"made_until":105}`} {
		p.durable.Items[0].Enchants = []byte(raw)
		target, _ := e.heldEquipment(p, 1)
		if target.ritualReady("bond") || target.ritualReady("blood_inheritance") {
			t.Fatal(raw)
		}
	}
	shield, _ := e.heldEquipment(p, 2)
	if !shield.ritualReady("bond") || shield.ritualReady("blood_inheritance") {
		t.Fatal("shield")
	}
	p.durable.Items[0].Enchants = []byte(`{"hit":9}`)
	target, _ := e.heldEquipment(p, 1)
	if target.ritualReady("blood_inheritance") {
		t.Fatal("enchanted")
	}
	delete(target.attrs, "hit")
	target.gear.Ranged = true
	if target.ritualReady("blood_inheritance") {
		t.Fatal("bow")
	}
}
