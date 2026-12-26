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
	if t := p.condition("armor_of_gort", tick); t != nil {
		l.gort = t.amount
	}
	if t := p.condition("umbrella", tick); t != nil {
		l.umbrella = t.amount
		l.defense = append(l.defense, DefenseModifier{DefensePower: 250})
	}
	for _, key := range []string{"magic_shield", "shadow_form", "invisibility", "feign_death"} {
		if t := p.condition(key, tick); t != nil {
			l.defense = append(l.defense, DefenseModifier{DefensePower: t.amount})
		}
	}
	for _, rule := range resistanceWards {
		if t := p.condition(rule.key, tick); t != nil {
			l.resists = append(l.resists, ResistanceEntry{IsSpell: true, Tag: rule.tag, Value: t.amount})
		}
	}
}

type personalEffect struct {
	ms, amount int
	variable   bool
}

// A single definition controls admission, duplicate checks and release.
func personalWard(key string, p int) (personalEffect, bool) {
	if rule, ok := resistanceWard(key); ok {
		return personalEffect{(rule.seconds + rule.perPower*p) * 1000, p/rule.divisor + rule.bonus, true}, true
	}
	switch key {
	case "resist_poison":
		return personalEffect{900000, min(99, max(10, p)), true}, true
	case "magic_shield":
		return personalEffect{60000 * (1 + (p+5)/10), 50 + 2*p, false}, true
	case "armor_of_gort":
		return personalEffect{60000 * (1 + p/8), p, false}, true
	case "umbrella":
		return personalEffect{(40 + 6*p) * 1000, p, true}, true
	case "bless":
		return personalEffect{(40 + 6*p) * 1000, p, true}, true
	case "karahols_curse":
		return personalEffect{(40 + p/2) * 1000, p, false}, true
	case "super_strength":
		return personalEffect{(300 + 6*p) * 1000, 1 + p/5, true}, true
	case "gaze_of_the_basilisk":
		return personalEffect{1000 * p, p, false}, true
	case "haste":
		return personalEffect{(5 + 15*p/100) * 60000, p, true}, true
	case "free_action":
		return personalEffect{(180 + 3*p) * 1000, min(50, max(10, 5+p/2)), true}, true
	case "eagle_eyes":
		return personalEffect{(120 + 2*p) * 1000, min(100, max(10, p+1)), true}, true
	case "deflect":
		return personalEffect{(20 + p) * 1000, min(75, max(10, 3*p/4)), true}, true
	case "detect_good", "detect_evil", "detect_invisible":
		return personalEffect{2400 * (100 + p), 0, true}, true
	case "anonymity":
		return personalEffect{60000 * (1 + p/10), 0, false}, true
	case "fade":
		return personalEffect{(120 + 5*p) * 1000, 0, false}, true
	case "cloak":
		return personalEffect{(300 + 33*p) * 1000, min(50, max(10, p/2+5)), true}, true
	case "invisibility":
		return personalEffect{(20 + 2*p) * 1000, 25 + p, true}, true
	case "night_vision":
		return personalEffect{(1500 + 25*p) * 1000, 50 + p, true}, true
	case "shadow_form":
		return personalEffect{(60 + 3*p) * 1000, 30, false}, true
	}
	return personalEffect{}, false
}

// Magical protection follows worn defenses and precedes resistance.
// The attacker supplies the undead trait. Neither the client's claim
// nor the damage mask by itself can trigger Umbrella.
func (l loadout) magicalReduction(rng RNG, source *entity, damage int, class DamageClass) (int, error) {
	if damage == 0 {
		return 0, nil
	}
	if l.gort > 0 {
		absorb, err := rollBounded(rng, 0, l.gort/25)
		if err != nil {
			return 0, err
		}
		absorb = min(4, max(1, absorb))
		limit := 15
		switch class {
		case DamageClassWeaponSpell:
			absorb, limit = absorb/2, 20
		case DamageClassSpell:
			absorb, limit = 0, 25
		}
		damage = min(limit, max(1, damage-absorb))
	}
	if l.umbrella > 0 && source != nil && source.mob != nil && source.mob.slot.profile.Flags&MobUndead != 0 {
		fraction := l.umbrella / 20
		damage = max(1, damage-(damage/10*fraction+damage%10*fraction/10))
	}
	return damage, nil
}
