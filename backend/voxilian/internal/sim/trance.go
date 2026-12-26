package sim

import "github.com/dlukt/voxilian/internal/world"

// CombatEffect values are the stable opcode 210 assignments (§9.7.1).
type CombatEffect uint16

const (
	EffectMiss CombatEffect = iota + 1
	EffectHit
	EffectLethal
	EffectCastStarted
	EffectCastFailed
	EffectCastResolved
	EffectInterrupted
	EffectHeal
)

type CombatEvent struct {
	Tick           uint32
	Effect         CombatEffect
	Source, Target EntityID
	Position       world.Vec3
	Spell          uint16
	Amount         int
}

// CombatObserver runs synchronously on the owner. It must not block or
// reenter the engine. IDs are translated by each recipient's gateway.
type CombatObserver func(CombatEvent)

func (e *Engine) combatEffect(effect CombatEffect, source EntityID, target *entity, spell uint16, amount int) {
	if e.combatEvents != nil {
		e.combatEvents(CombatEvent{Tick: e.CurrentTick(), Effect: effect, Source: source, Target: target.id, Position: target.position, Spell: spell, Amount: amount})
	}
}

func (e *Engine) startPaidCast(a *entity, c *pendingCast) {
	if c.spell.Harmful && !c.spell.selfCast() {
		if target, err := e.registry.lookup(c.target); err == nil {
			e.markAggression(a, target)
		}
	}
	e.stopChannel(a.id)
	delete(a.conditions, "fade")
	if c.spell.Effect != "attack" && c.spell.Effect != "drain" {
		delete(a.conditions, "mana_focus")
	}
	if !c.success {
		e.combatEffect(EffectCastFailed, a.id, a, c.spell.ID, 0)
		return
	}
	c.start = e.CurrentTick()
	a.trance = c
	if c.spell.formSpell() && c.duration > 0 {
		e.notify(a.id, "Speak a creature key to choose a form, or wait for a random form.")
	}
	e.combatEffect(EffectCastStarted, a.id, a, c.spell.ID, 0)
	if c.spell.Effect == "distill" {
		e.prompt(a, c, "Say the spell to distill within 30 seconds.", nil, 30)
		return
	}
	if c.spell.Effect == "elusion" {
		e.beginElusion(a, c)
		return
	}
	e.stepTrance(a, c.start)
}

func (e *Engine) breakTrance(a *entity) {
	e.stopChannel(a.id)
	delete(a.conditions, "fade")
	delete(a.conditions, "mana_focus")
	if c := a.trance; c != nil {
		if c.choice != nil {
			e.notify(a.id, "The spell ended before you could finish.")
		}
		a.trance = nil
		e.combatEffect(EffectInterrupted, a.id, a, c.spell.ID, 0)
	}
}

func (e *Engine) stepTrance(a *entity, tick uint32) {
	c := a.trance
	if c == nil {
		return
	}
	if c.choice != nil && c.choice.answer == "" {
		if e.elapsedTicks >= c.choice.deadline {
			e.breakTrance(a)
		}
		return
	}
	if !e.updateWarp(a, c, tick) {
		e.breakTrance(a)
		return
	}
	if tick-c.start < c.duration {
		return
	}
	if a.lifeState != PlayerLifeAlive || a.vitals.HP <= 0 {
		e.breakTrance(a)
		return
	}
	b, check, err := e.checkCast(a, c)
	if err != nil || check.Unlawful && !c.unlawful || c.origin == OriginItem && !check.ClearSight {
		e.breakTrance(a)
		return
	}
	if c.spell.Effect == "hunt" && c.choice == nil && e.rituals[e.prismFor(a, c.spell)] == nil {
		e.prompt(a, c, "Speak the name of the player to hunt.", nil, 10)
		return
	}
	a.trance = nil
	if c.spell.Target == "corpse" {
		if err := e.castOnCorpse(a, c); err != nil {
			e.combatEffect(EffectCastFailed, a.id, a, c.spell.ID, 0)
		}
		return
	}
	if c.spell.Harmful && !c.spell.selfCast() && e.bossCounter(a, b, c.spell.School) {
		e.combatEffect(EffectInterrupted, a.id, a, c.spell.ID, 0)
		return
	}
	if err := e.resolvePaidSpell(a, b, c); err != nil {
		e.combatEffect(EffectCastFailed, a.id, a, c.spell.ID, 0)
		return
	}
	if c.origin == OriginItem || c.spell.ritualGoal() != 0 || a.change != nil && a.change.release == c {
		return
	}
	e.schoolFeedback(a, c.spell)
	if c.spell.Effect == "reveal" {
		return
	}
	if !b.bramble() && c.spell.Effect != "forget" && a.lifeState == PlayerLifeAlive && a.vitals.HP > 0 {
		use := practiceUse{ref: AbilityRef{ID: c.spell.ID, Spell: true}}
		if b.mob != nil {
			use.targetLevel = b.mob.slot.profile.Level
		}
		e.train(a, use)
	}
}

func (e *Engine) resolvePaidSpell(a, b *entity, c *pendingCast) error {
	s := c.spell
	if c.equipment != nil {
		return e.castEquipment(a, c)
	}
	if s.ritualGoal() != 0 {
		return e.joinRitual(a, c)
	}
	if d := s.finiteField(c.power); d.unit != 0 {
		return e.castField(a, c, d)
	}
	if s.song() {
		return e.performSong(a, c)
	}
	if key, ms, amount := spellAilment(s.Effect, c.power); key != "" {
		disease := *c
		disease.spell.Effect = key
		return e.variableEnchantment(a, b, &disease, ms, amount)
	}
	if spec, ok := personalWard(s.Effect, c.power); ok {
		if spec.variable {
			return e.variableEnchantment(a, b, c, spec.ms, spec.amount)
		}
		return e.enchant(a, b, c, spec.ms, spec.amount)
	}
	switch s.Effect {
	case "remove_curse", "brittle", "shatter", "swap":
		return e.inventorySpell(a, b, c)
	case "create_weapon", "spiritual_hammer":
		return e.createWeapon(a, c)
	case "distill":
		return e.distill(a, c)
	case "create_food":
		return e.createFood(a, c)
	case "seduce":
		return e.seduce(a, b, c)
	case "apparition":
		return e.castApparition(a, b, c)
	case "reflection", "evil_twin":
		return e.summonCopy(a, b, c)
	case "illusionary_form", "morph":
		return e.castForm(a, c)
	case "denial":
		return e.denyWounds(a, c)
	case "seance":
		return e.seance(a, c)
	case "foresight":
		return e.foresight(a, b, c)
	case "dispel_illusion":
		return e.dispelIllusion(a, c)
	case "feign_death":
		return e.feign(a, c)
	case "eavesdrop":
		local := *c
		local.spell.DrainMS += 100 * (c.power / 10)
		_, err := e.startChannel(a, &local)
		return err
	case "final_rites":
		return e.finalRites(a, c)
	case "bait", "holy_symbol":
		return e.influenceMonsters(a, c)
	case "sweep":
		return e.sweep(a, c)
	case "elusion":
		return e.elude(a, c)
	case "rescue":
		return e.scheduleRescue(a, c)
	case "nodeburst":
		return e.nodeburst(a, c)
	case "mana_bomb":
		return e.manaBomb(a, c)
	case "flash":
		return e.flash(a, c)
	case "discordance":
		return e.discordance(a, c)
	case "silence":
		return e.castSilence(a, c)
	case "mark_of_dishonor":
		return e.markDishonor(a, b, c)
	case "blind", "dazzle":
		return e.castBlind(a, b, c)
	case "hold":
		return e.castHold(a, b, c)
	case "purge", "purify":
		return e.dispel(a, b, c)
	case "cure_poison", "cure_disease":
		return e.cure(a, b, c)
	case "mana_focus":
		return e.enchant(a, b, c, 0, c.power)
	case "forget":
		return e.routeEffect(a, b, func(target *entity) error { return e.beginForget(a, target, c) })
	case "blink":
		return e.blink(a, c)
	case "earthquake":
		return e.earthquake(a, c)
	case "spore_burst", "bramble_wall", "fog", "spider_web", "poison_fog", "fire_wall", "lightning_wall", "illusion_wall", "ring_of_flames":
		return e.castWall(a, b, c)
	case "mystic_touch", "breath_of_life", "relay":
		return e.transferVitals(a, b, c)
	case "wand_fire", "wand_vampire":
		return e.strikeWithWand(a, b, c)
	case "staff_of_jolting":
		return e.jolt(a, c)
	case "wand_heal", "heal", "hospice", "major_heal":
		return e.healPlayer(a, b, c)
	case "attack", "drain":
		return e.attackSpell(a, b, c)
	case "touch":
		return e.startTouch(a, c)
	case "illusion":
		return e.illusionSpell(a, b, c)
	default:
		return ErrActionDenied
	}
}
