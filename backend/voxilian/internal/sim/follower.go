package sim

import "github.com/dlukt/voxilian/internal/world"

func (p *entity) controller(tick uint32) (owner, target EntityID) {
	if s := p.mob.summon; s != nil {
		switch s.kind {
		case "apparition", "reflection", "evil_twin", "animate":
			return s.owner, s.target
		}
	}
	if c := p.condition("seduce", tick); c != nil {
		return c.source, 0
	}
	return 0, 0
}

func (e *Engine) allyOpponent(p, owner *entity, fixed EntityID) (*entity, bool) {
	id := fixed
	if id == 0 {
		id = owner.killTarget
	}
	if id == 0 || id == p.id || id == owner.id {
		return nil, false
	}
	b, err := e.combatTarget(id)
	if err != nil || !p.mob.inLeash(b.position) || !e.mobAllowed(p.position) || !e.mobAllowed(b.position) || e.preventsMobCombat(p) || e.preventsMobCombat(b) || e.afraidOf(p.mob, b) {
		return nil, false
	}
	if b.mob != nil {
		if master, _ := b.controller(e.CurrentTick()); master == owner.id {
			return nil, false
		}
	} else if b.condition("feign_death", e.CurrentTick()) != nil || e.collision.VolumeFlagsAt(p.position)&world.NoPK != 0 {
		return nil, false
	}
	check, err := e.checkTarget(owner, b, TargetCheck{Reach: 32, Hostile: true})
	if err != nil {
		return nil, false
	}
	return b, check.Unlawful
}

func (e *Engine) stepAlly(p *entity, tick uint32) bool {
	master, fixed := p.controller(tick)
	if master == 0 {
		return false
	}
	chase, _, attack := e.mobDeadlines(p.mob, tick)
	if !chase && !attack {
		return true
	}
	ai := &p.mob.ai
	ai.activity, ai.target = MobWaiting, 0
	owner, err := e.combatPlayer(master)
	if err != nil || p.blinded(tick) || !p.mob.inLeash(owner.position) {
		e.mobMove(p, tick, mobDecision{})
		return true
	}
	target, unlawful := e.allyOpponent(p, owner, fixed)
	ai.goal = owner.position
	if target != nil {
		ai.target, ai.goal = target.id, target.position
	}
	if distanceSquared(p.position, ai.goal) > 4 {
		ai.activity = MobPursuing
	} else if target != nil {
		ai.activity = MobFighting
	}
	e.mobMove(p, tick, mobDecision{move: chase && ai.activity == MobPursuing && p.mob.slot.profile.Flags&MobImmobile == 0, target: target})
	if attack && target != nil {
		d := distanceSquared(p.position, target.position)
		if d <= 4 && e.clearSight(p.position, target.position, d) {
			e.allyStrike(p, owner, target, unlawful)
		}
	}
	return true
}

// Resolve the follower's physical contact, but route the final blow
// through the responsible player for PK flags, kill credit and loot.
func (e *Engine) allyStrike(p, owner, b *entity, unlawful bool) {
	var defense loadout
	var rating int
	if b.mob != nil {
		stats, err := e.mobMeleeStats(b, true)
		if err != nil {
			return
		}
		rating = stats.defense
	} else {
		var err error
		defense, err = e.defenderLoadout(p, b)
		if err != nil {
			return
		}
		rating, err = defense.defenseRating(b, true)
		if err != nil {
			return
		}
	}
	attack, err := e.mobMeleeStats(p, true)
	if err != nil || attack.original != nil && attack.original.change != nil {
		return
	}
	if unlawful {
		owner.durable.Flags |= FlagOutlaw
	}
	hit, err := RollHit(e.rng, p.palsyAdjusted(attack.offense, e.CurrentTick()), rating)
	if err != nil {
		return
	}
	if !hit.Landed {
		_, _ = e.routeDamage(owner, b, damageIntent{miss: true})
		return
	}
	raw, err := e.mobHitDamage(attack, b)
	if err != nil {
		return
	}
	raw = p.palsyAdjusted(raw, e.CurrentTick())
	var damage int
	if b.mob != nil {
		damage, err = b.mob.mitigate(raw, attack.sig)
	} else {
		damage, _, err = defense.mitigate(e.rng, p, b, raw, attack.sig)
	}
	if err != nil {
		return
	}
	result, err := e.routeDamage(owner, b, damageIntent{amount: damage, unlawful: unlawful})
	if err == nil && result.Applied > 0 && !result.Killed && b.isPlayer {
		e.expose(owner, b, attack.profile.Exposures)
	}
}
