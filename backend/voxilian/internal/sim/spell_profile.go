package sim

// Executable reports whether a player cast has a live resolution path.
// An unimplemented effect must never arm cooldowns or take payment.
func (s SpellProfile) Executable() bool {
	if s.song() {
		return true
	}
	if _, ok := personalWard(s.Effect, 1); ok {
		return true
	}
	switch s.Effect {
	case "bond", "blood_inheritance":
		return true
	case "swap":
		return true
	case "shatter":
		return true
	case "remove_curse", "brittle":
		return true
	case "identify", "reveal", "shroud", "artifice":
		return true
	case "curse_weapon":
		return true
	case "enchant_weapon", "holy_weapon", "unholy_weapon":
		return true
	case "glow":
		return true
	case "mend":
		return true
	case "distill":
		return true
	case "create_weapon", "spiritual_hammer":
		return true
	case "create_food":
		return true
	case "defile":
		return true
	case "animate":
		return true
	case "portal_of_life":
		return true
	case "final_rites":
		return true
	case "seduce":
		return true
	case "apparition":
		return true
	case "reflection", "evil_twin":
		return true
	case "summon_cow":
		return true
	case "dispel_illusion":
		return true
	case "feign_death":
		return true
	case "morph":
		return true
	case "illusionary_form":
		return true
	case "denial":
		return true
	case "hunt":
		return true
	case "seance":
		return true
	case "eavesdrop", "foresight":
		return true
	case "shadow_rift":
		return true
	case "elusion":
		return true
	case "rescue":
		return true
	case "mystic_touch", "spore_burst":
		return true
	case "sweep":
		return true
	case "bramble_wall":
		return true
	case "fog", "spider_web", "poison_fog":
		return true
	case "ring_of_flames":
		return true
	case "nodeburst":
		return true
	case "bait", "holy_symbol":
		return true
	case "mana_bomb":
		return true
	case "heat", "sandstorm":
		return true
	case "winds":
		return true
	case "flash":
		return true
	case "light", "darkness":
		return true
	case "martyrs_battleground":
		return true
	case "death_link":
		return true
	case "discordance":
		return true
	case "truce", "killing_fields", "forces_of_light":
		return true
	case "qorbane", "shalillebane":
		return true
	case "antimagic_aura":
		return true
	case "silence":
		return true
	case "mark_of_dishonor":
		return true
	case "blind", "dazzle":
		return true
	case "hold":
		return true
	case "enfeeble", "dement", "vertigo":
		return true
	case "purge", "purify":
		return true
	case "cure_poison", "cure_disease":
		return true
	case "mana_focus":
		return true
	case "breath_of_life", "relay":
		return true
	case "hospice", "major_heal":
		return true
	case "heal", "touch", "attack", "drain", "illusion", "blink", "earthquake", "fire_wall",
		"lightning_wall", "illusion_wall", "forget":
		return true
	}
	return false
}

// KnownSpellEffect also admits catalog entries awaiting integration.
// Keep this list separate from eligibility for player or monster casts.
func KnownSpellEffect(effect string) bool {
	if (SpellProfile{Effect: effect}).Executable() {
		return true
	}
	switch effect {
	case "civility", "conciliation", "disharmony", "profane_resonance",
		"sacred_resonance", "shatterlock", "truth":
		return true
	}
	return false
}
