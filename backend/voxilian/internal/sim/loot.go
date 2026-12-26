package sim

// LootDrop is a resolved entry, before the store assigns an item ID.
// Zero strength means no enchantment. The persistence path never rolls.
type LootDrop struct {
	ProtoID, Qty, Hits, Strength int32
}

// RollLoot draws each entry in source order. Two successful entries
// for the same prototype become two independently owned item roots.
func RollLoot(rng RNG, profile MobProfile) ([]LootDrop, error) {
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	return profile.loot(rng)
}

func (m MobProfile) loot(rng RNG) ([]LootDrop, error) {
	var drops []LootDrop
	for _, entry := range m.Loot {
		chance, err := rollBounded(rng, 1, 10000)
		if err != nil {
			return nil, err
		}
		if chance > entry.Chance {
			continue
		}
		lo, hi := int(entry.Min), int(entry.Max)
		if entry.CoinsByLevel {
			lo, hi = m.Level/2, 3*m.Level/2
		}
		qty, err := rollBounded(rng, lo, hi)
		if err != nil {
			return nil, err
		}
		if entry.CoinsByLevel {
			qty = 2 * max(1, qty)
		}
		drop := LootDrop{ProtoID: int32(entry.Item), Qty: int32(qty), Hits: entry.Hits}
		if entry.Equipment && m.EnchantChance > 0 {
			if roll, _ := RollD100(rng); roll <= m.EnchantChance {
				strength, _ := rollBounded(rng, 1, m.EnchantStrength)
				drop.Strength = int32(strength)
			}
		}
		drops = append(drops, drop)
	}
	return drops, nil
}
