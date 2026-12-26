package sim

// Keep the recipient's life identity, not a pointer to a mutable
// field. Death completion can arrive after either player has moved.
type deathLink struct {
	source EntityID
	epoch  uint64
	spell  uint16
}
type linkGains struct {
	hp, mana int
	spell    uint16
}

func (e *Engine) captureDeathLink(victim *entity) {
	f := e.roomAt(victim, "death_link")
	if f == nil || f.source == victim.id {
		return
	}
	p, err := e.registry.lookup(f.source)
	if err != nil || !p.isPlayer || p.lifeState != PlayerLifeAlive {
		return
	}
	victim.linkAtDeath = deathLink{p.id, p.deathEpoch, f.spell.ID}
}

func (e *Engine) grantDeathLink(victim *entity) {
	link := victim.linkAtDeath
	victim.linkAtDeath = deathLink{}
	if link.source == 0 {
		return
	}
	p, err := e.registry.lookup(link.source)
	if err != nil || p.lifeState != PlayerLifeAlive || p.deathEpoch != link.epoch || p.recoveryRequired {
		return
	}
	factor := 1
	if victim.isPlayer {
		factor = 4
	}
	hp, _ := rollBounded(e.rng, 1, 5)
	mana, _ := rollBounded(e.rng, 1, 5)
	// Aggregate while a player image is locked. The two gains are
	// capped so a long payment cannot grow an unbounded queue.
	p.linkReward.hp = min(p.vitals.MaxHP, p.linkReward.hp+factor*hp)
	p.linkReward.mana = min(p.vitals.MaxMana, p.linkReward.mana+factor*mana)
	p.linkReward.spell = link.spell
	e.applyLinkGains(p)
}

func (e *Engine) applyLinkGains(p *entity) {
	g := p.linkReward
	if g.spell == 0 || p.changeError() != nil || p.lifeState != PlayerLifeAlive {
		return
	}
	p.linkReward = linkGains{}
	_, hp, _ := e.PlayerGainHealthNormal(p.id, g.hp)
	_, _, _ = e.PlayerGainMana(p.id, g.mana, true)
	e.combatEffect(EffectHeal, p.id, p, g.spell, hp)
}
