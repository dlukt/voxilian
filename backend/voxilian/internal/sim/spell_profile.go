package sim

// Executable reports whether a player cast has a live resolution path.
// An unimplemented effect must never arm cooldowns or take payment.
func (s SpellProfile) Executable() bool {
	switch s.Effect {
	case "purge", "purify":
		return true
	case "cure_poison", "cure_disease", "resist_poison":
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
	case "animate", "anonymity", "antimagic_aura", "apparition", "armor_of_gort", "artifice",
		"bait", "bless", "blind", "blood_inheritance", "bond", "bramble_wall",
		"brittle", "civility", "cloak", "conciliation", "create_food", "create_weapon",
		"crystalize_mana", "curse_weapon", "darkness", "dazzle",
		"death_link", "defile", "deflect", "dement", "denial", "detect_evil", "detect_good",
		"detect_invisible", "discordance", "disharmony", "dispel_illusion", "distill",
		"eagle_eyes", "eavesdrop", "elusion", "enchant_weapon", "enfeeble", "evil_twin", "fade",
		"feign_death", "final_rites", "flash", "fog", "forces_of_light", "foresight",
		"free_action", "gaze_of_the_basilisk", "glow", "haste", "heat", "hold", "holy_resolve",
		"holy_symbol", "holy_weapon", "hunt", "identify", "illusionary_form",
		"invigorate", "invisibility", "jig", "karahols_curse", "killing_fields", "light",
		"magic_shield", "mana_bomb", "mana_convergence",
		"mark_of_dishonor", "martyrs_battleground", "melancholy", "mend", "mirth", "morph",
		"mystic_touch", "night_vision", "nodeburst", "poison_fog", "portal_of_life",
		"profane_resonance", "qorbane", "reflection", "rejuvenate",
		"remove_curse", "rescue", "resist_acid", "resist_cold", "resist_fire", "resist_magic",
		"resist_shock", "restorate", "reveal", "ring_of_flames",
		"sacred_resonance", "sandstorm", "seance", "seduce", "shadow_form", "shadow_rift",
		"shalillebane", "shatter", "shatterlock", "shroud", "silence", "spellbane", "spider_web",
		"spiritual_hammer", "spore_burst", "summon_cow", "super_strength", "swap", "sweep",
		"truce", "truth", "umbrella", "unholy_resolve", "unholy_weapon", "vertigo", "warp_time",
		"winds":
		return true
	}
	return false
}
