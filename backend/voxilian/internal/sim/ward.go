package sim

// Order is stable when multiple enchantments contribute to one loadout.
// A ward adds one ordinary spell resistance entry. The existing resolver
// merges equipment and all active wards exactly once.
type wardRule struct {
	key               string
	tag               ResistanceTag
	divisor, bonus    int
	seconds, perPower int
}

var resistanceWards = [...]wardRule{
	{"resist_acid", ResistSpellAcid, 2, 15, 300, 6},
	{"resist_cold", ResistSpellCold, 2, 5, 300, 6},
	{"resist_shock", ResistSpellShock, 2, 25, 180, 3},
	{"resist_fire", ResistSpellFire, 2, 25, 180, 6},
	{"holy_resolve", ResistSpellUnholy, 2, 15, 300, 6},
	{"unholy_resolve", ResistSpellHoly, 2, 15, 300, 6},
	{"resist_magic", ResistSpellAll, 3, 7, 40, 2},
}

func resistanceWard(effect string) (wardRule, bool) {
	for _, rule := range resistanceWards {
		if rule.key == effect {
			return rule, true
		}
	}
	return wardRule{}, false
}

// variableEnchantment samples the half-to-full interval in milliseconds.
// Exact test or catalog durations never consume an extra random draw.
func (e *Engine) variableEnchantment(a, b *entity, c *pendingCast, ms, amount int) error {
	if c.spell.Duration == 0 {
		var err error
		ms, err = rollBounded(e.rng, ms/2, ms)
		if err != nil {
			return err
		}
	}
	return e.enchant(a, b, c, ms, amount)
}

func (l *loadout) addWards(p *entity, tick uint32) {
	for _, rule := range resistanceWards {
		if t := p.condition(rule.key, tick); t != nil {
			l.resists = append(l.resists, ResistanceEntry{IsSpell: true, Tag: rule.tag, Value: t.amount})
		}
	}
}
