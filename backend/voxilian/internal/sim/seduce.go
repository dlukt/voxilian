package sim

func (e *Engine) canSeduce(b *entity) bool {
	if b.isPlayer {
		return e.notice != nil
	}
	if b.mob == nil || b.bramble() || b.mob.summon != nil || b.condition("seduce", e.CurrentTick()) != nil {
		return false
	}
	m := b.mob.slot.profile
	if !m.Hostile() || m.Flags&(mobBossControls|MobRevenant) != 0 {
		return false
	}
	switch m.ID {
	case 1026, 1044, 1059, 1069: // Ghost, Orc Pit Boss, Spider Queen and Yeti.
		return false
	}
	return true
}

func (m *liveMob) resetAllegiance(tick uint32) {
	m.path = mobPath{}
	m.ai.target, m.ai.activity, m.ai.wanderDue = 0, MobWaiting, tick
}

func (e *Engine) seduce(a, b *entity, c *pendingCast) error {
	return e.routeEffect(a, b, func(target *entity) error {
		if target.isPlayer {
			e.notify(a.id, "You send a fleeting vision of affection.")
			e.notify(target.id, "A fleeting vision of affection passes before you.")
		} else {
			bonus, err := rollBounded(e.rng, 0, 25)
			if err != nil {
				return err
			}
			hp := a.vitals.MaxHP
			strength := min(2*hp, (hp/2+a.combat.Intellect+bonus)*min(100, max(25, c.power))/100)
			switch {
			case strength > target.mob.maxHP:
				now := e.CurrentTick()
				e.breakTrance(target)
				target.mob.resetAllegiance(now)
				e.mobMove(target, now, mobDecision{})
				if target.conditions == nil {
					target.conditions = make(map[string]*timedSpell)
				}
				target.conditions["seduce"] = &timedSpell{source: a.id, spell: c.spell, power: c.power, start: now, amount: target.mob.slot.profile.Level / 10, next: now + uint32(2*e.tickHz)}
			case strength < target.mob.maxHP/4:
				e.retaliate(target, a)
			}
		}
		e.combatEffect(EffectCastResolved, a.id, target, c.spell.ID, 0)
		return nil
	})
}

func (e *Engine) stepSeduction(p *entity, tick uint32) {
	c := p.conditions["seduce"]
	if c == nil {
		return
	}
	owner, err := e.registry.lookup(c.source)
	if err != nil || !owner.isPlayer || owner.lifeState != PlayerLifeAlive || owner.recoveryRequired || owner.vitals.HP <= 0 || distanceSquared(p.position, owner.position) > 400 {
		e.endCondition(p, "seduce", tick)
		return
	}
	if !slotDue(c.next, tick) || owner.change != nil {
		return
	}
	if c.amount > 0 {
		if owner.vitals.Mana < c.amount {
			e.endCondition(p, "seduce", tick)
			return
		}
		if _, _, err := e.PlayerLoseMana(owner.id, c.amount); err != nil {
			e.endCondition(p, "seduce", tick)
			return
		}
	}
	c.next = tick + uint32(2*e.tickHz)
}
