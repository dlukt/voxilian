package sim

import "github.com/dlukt/voxilian/internal/world"

// Rebuild from unmodified attributes. Clamping a temporary loss at one
// and later adding the full penalty back would create permanent points.
func (p *entity) refreshAttributes(tick uint32) {
	if !p.isPlayer || !p.naturalCombat.valid() {
		return
	}
	effective := p.naturalCombat
	if x := p.condition("super_strength", tick); x != nil {
		effective.Might += x.amount
	}
	if x := p.condition("palsy", tick); x != nil {
		effective.Might = max(1, effective.Might-x.amount)
	}
	if x := p.condition("dementia", tick); x != nil {
		effective.Intellect = max(1, effective.Intellect-x.amount)
	}
	if x := p.condition("vertigo", tick); x != nil {
		effective.Might = max(1, effective.Might-x.amount)
		effective.Aim = max(1, effective.Aim-x.amount)
		effective.Agility = max(1, effective.Agility-x.amount)
	}
	effective.Might = min(70, effective.Might)
	p.combat = effective
}

func (e *Engine) expose(a, b *entity, exposures []Exposure) {
	for _, x := range exposures {
		if b.condition(x.Kind, e.CurrentTick()) != nil {
			continue
		}
		roll, err := rollBounded(e.rng, 1, x.OneIn)
		if err != nil || roll != 1 {
			continue
		}
		_ = e.applyExposure(a, b, x)
	}
}

func (e *Engine) resistsPoison(b *entity) bool {
	if resist := b.condition("resist_poison", e.CurrentTick()); resist != nil {
		roll, err := RollD100(e.rng)
		return err != nil || roll < resist.amount
	}
	return false
}

func (e *Engine) applyExposure(a, b *entity, x Exposure) error {
	if !b.isPlayer || b.changeError() != nil || b.vitals.HP <= 0 || b.lifeState != PlayerLifeAlive || !x.valid() {
		return ErrActionDenied
	}
	var id uint16
	amount := x.Amount
	switch x.Kind {
	case "poison":
		if e.resistsPoison(b) {
			return nil
		}
		id = 15
	case "palsy":
		id = 16
		amount = min(amount, b.naturalCombat.Might-1)
	case "dementia":
		id = 69
		amount = min(amount, b.combat.Intellect-1)
	}
	c := &pendingCast{spell: SpellProfile{ID: id, Effect: x.Kind, Duration: x.Seconds, Harmful: true}, target: b.id}
	return e.enchant(a, b, c, 0, amount)
}

func (e *Engine) startCondition(p *entity, c *timedSpell) {
	switch c.spell.Effect {
	case "spider_web":
		e.stopBoundMovement(p, c.start)
	case "mark_of_dishonor":
		e.startDishonor(p, c)
	case "blind", "dazzle":
		e.breakTrance(p)
		if p.mob != nil {
			ai := &p.mob.ai
			ai.target, ai.activity, ai.wanderDue = 0, MobWaiting, c.start
		}
	case "poison":
		c.next = c.start + uint32(10*e.tickHz)
		v := p.vitals
		v.Vigor = max(1, v.Vigor-20)
		e.commitRuntimeVitals(p, v, "poison vigor")
	case "palsy":
		delete(p.conditions, "super_strength")
		if p.isPlayer {
			c.amount = min(c.amount, p.naturalCombat.Might-1)
		}
		p.refreshAttributes(c.start)
	case "dementia":
		c.amount = min(c.amount, p.naturalCombat.Intellect-1)
		p.refreshAttributes(c.start)
	case "super_strength", "vertigo":
		p.refreshAttributes(c.start)
	}
}

// Expiry always wins over a simultaneous pulse. A protected or busy
// player never accumulates a backlog of damage.
func (e *Engine) expireConditions(p *entity, tick uint32) {
	changed := false
	for key, c := range p.conditions {
		if c.duration != 0 && tick-c.start >= c.duration {
			e.endCondition(p, key, tick)
			changed = true
		}
	}
	if changed {
		p.refreshAttributes(tick)
	}
}

func (e *Engine) stepConditions(p *entity, tick uint32) {
	poison := p.conditions["poison"]
	if poison == nil || !slotDue(poison.next, tick) {
		return
	}
	poison.next = tick + uint32(10*e.tickHz)
	if p.lifeState != PlayerLifeAlive || p.vitals.HP <= 1 || e.collision.VolumeFlagsAt(p.position)&(world.NoCombat|world.SafeDeath) != 0 {
		return
	}
	loss := min(poison.amount/1000, p.vitals.HP-1)
	if loss > 0 {
		_, result, err := e.PlayerLoseHealth(p.id, loss, false)
		if err == nil {
			e.combatEffect(EffectHit, poison.source, p, poison.spell.ID, result.Applied)
		}
	}
}

// A spell and creature contact may inflict the same disease. Preserve
// the casting spell number for combat events but share the condition.
func spellAilment(effect string, p int) (key string, ms, amount int) {
	switch effect {
	case "enfeeble":
		return "palsy", (300 + 16*p) * 100, 1 + p/3
	case "dement":
		return "dementia", (300 + 16*p) * 100, 1 + p/3
	case "vertigo":
		return "vertigo", (10 + p/2) * 250, 15 + p/10
	}
	return "", 0, 0
}

func (p *entity) palsyAdjusted(value int, tick uint32) int {
	if p.condition("palsy", tick) != nil {
		return max(1, value*3/4)
	}
	return value
}
