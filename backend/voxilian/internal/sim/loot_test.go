package sim

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

func lootTable() MobProfile {
	m := creature(1, 0)
	m.LootTID = "TID_GUARD"
	m.EnchantChance = 25
	m.EnchantStrength = 4
	m.Loot = []LootEntry{{Item: 1, Min: 1, Max: 1, Chance: 2000, Equipment: true, Hits: 10}, {Item: 1, Min: 1, Max: 1, Chance: 5000, Equipment: true, Hits: 12}, {Item: 2, Min: 2, Max: 6, Chance: 10000}}
	return m
}
func TestLootOrderedIndependentBounds(t *testing.T) {
	m := lootTable()
	rng := &scriptRNG{vals: []uint64{1999, 0, 24, 3, 4999, 0, 25, 9999, 4}}
	got, err := RollLoot(rng, m)
	want := []LootDrop{{1, 1, 10, 4}, {1, 1, 12, 0}, {2, 6, 0, 0}}
	if err != nil || !reflect.DeepEqual(got, want) || rng.at != 9 {
		t.Fatal(got, err, rng.at)
	}
	got, err = RollLoot(&scriptRNG{vals: []uint64{2000, 5000, 0, 0}}, m)
	if err != nil || !reflect.DeepEqual(got, []LootDrop{{2, 2, 0, 0}}) {
		t.Fatal(got, err)
	}
	if got, err := RollLoot(nil, creature(1, 0)); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if _, err := RollLoot(nil, m); !errors.Is(err, ErrNilRNG) {
		t.Fatal(err)
	}
	m.Loot[2].Chance = 0
	if _, err := RollLoot(rng, m); !errors.Is(err, ErrMobProfile) || rng.at != 9 {
		t.Fatal(err, rng.at)
	}
}
func TestLootFrequency(t *testing.T) {
	m := lootTable()
	const samples = 100000
	var first, second, gear, enchant, strength, qty int
	rng := rand.New(rand.NewPCG(1234, 5678))
	for range samples {
		rows, err := RollLoot(rng, m)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ProtoID == 2 {
				qty += int(row.Qty)
				continue
			}
			if row.Hits == 10 {
				first++
			} else {
				second++
			}
			gear++
			if row.Strength != 0 {
				enchant++
				strength += int(row.Strength)
			}
		}
	}
	for _, v := range []struct {
		n, total      int
		expected, tol float64
	}{{first, samples, .2, .01}, {second, samples, .5, .01}, {enchant, gear, .25, .01}, {strength, enchant, 2.5, .04}, {qty, samples, 4, .03}} {
		observed := float64(v.n) / float64(v.total)
		t.Logf("observed %.5f expected %.5f", observed, v.expected)
		if math.Abs(observed-v.expected) > v.tol {
			t.Fatal(v)
		}
	}
}
