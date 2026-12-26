package sim

// A successful weapon blow supplies the only hit check. Effects use
// the same wards and timed conditions as the corresponding spells.
func (e *Engine) inheritedHit(a, b *entity, out AttackResult) {
	if out.inheritance == "" || !out.Hit.Landed || b.bramble() {
		return
	}
	roll, err := RollD100(e.rng)
	if err != nil {
		return
	}
	switch out.inheritance {
	case "vampirism":
		if roll <= 10 && out.Raw > 0 {
			_, gained, err := e.PlayerGainHealthNormal(a.id, min(out.Raw, 8))
			if err == nil && gained > 0 {
				e.combatEffect(EffectHeal, a.id, a, 0, gained)
			}
		}
	case "blinding":
		if roll < 15 && !out.Killed && b.canBlind("blind", e.CurrentTick()) {
			_ = e.castBlind(a, b, &pendingCast{spell: SpellProfile{ID: 46, Effect: "blind", Harmful: true}, power: 50})
		}
	case "paralysis":
		if roll <= 15 && !out.Killed && b.canHold(e.CurrentTick()) {
			_ = e.castHold(a, b, &pendingCast{spell: SpellProfile{ID: holdSpell, Effect: "hold", Harmful: true}, power: 99})
		}
	}
}
