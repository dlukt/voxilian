package sim

import (
	"cmp"
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

func (s SpellProfile) selfCast() bool {
	if s.Target == "self" || s.Target == "room" || s.Target == "wall" {
		return true
	}
	switch s.Effect {
	case "blink", "earthquake", "fire_wall", "lightning_wall", "illusion_wall", "touch":
		return true
	}
	return false
}

func (s SpellProfile) targetsMob() bool {
	if !s.Harmful || s.Target == "player" {
		return false
	}
	switch s.Effect {
	case "wand_fire", "wand_vampire", "seduce", "apparition", "ring_of_flames", "attack", "drain", "illusion", "enfeeble", "mark_of_dishonor", "hold", "blind", "dazzle":
		return true
	}
	return false
}

func (e *Engine) spellTarget(a, b *entity, s SpellProfile, power int) (TargetResolution, error) {
	if e.magicBlocked(a, power) || s.song() && !e.canPerform(a, s, power) {
		return TargetResolution{}, ErrActionDenied
	}
	if s.finiteField(power).unit != 0 && (s.Target != "room" || s.Drain != 0 || !e.areaReady(a, s)) {
		return TargetResolution{}, ErrActionDenied
	}
	if s.Effect == "mana_bomb" && a.vitals.Mana < 12 {
		return TargetResolution{}, ErrActionDenied
	}
	if s.ritualGoal() != 0 && e.prismFor(a, s) == 0 {
		return TargetResolution{}, ErrActionDenied
	}
	var unlawful bool
	switch s.Effect {
	case "remove_curse", "brittle", "shatter", "swap":
		if !e.inventorySpellReady(a, b, s) {
			return TargetResolution{}, ErrActionDenied
		}
	case "create_weapon", "spiritual_hammer":
		if s.Target != "self" || s.Harmful || !e.weaponReady(s.Effect == "spiritual_hammer") {
			return TargetResolution{}, ErrActionDenied
		}
	case "distill":
		if s.Target != "self" || s.Harmful || e.potionRecipe == nil || e.notice == nil || e.automaticTransfers == nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "create_food":
		if s.Target != "self" || s.Harmful || !e.foodReady() {
			return TargetResolution{}, ErrActionDenied
		}
	case "seduce":
		if s.Target != "combatant" || !s.Harmful || s.Duration != 0 || !e.canSeduce(b) {
			return TargetResolution{}, ErrActionDenied
		}
	case "apparition":
		if s.Target != "combatant" || !s.Harmful {
			return TargetResolution{}, ErrActionDenied
		}
		if _, err := e.apparition(a, b, power, false); err != nil {
			return TargetResolution{}, err
		}
	case "reflection", "evil_twin":
		if s.Effect == "reflection" {
			if s.Target != "self" || s.Harmful || !PKEligible(a.vitals.BaseMaxHP, a.durable.Flags) {
				return TargetResolution{}, ErrActionDenied
			}
		} else if s.Target != "player" || !s.Harmful || !b.isPlayer || a == b || b.morph(e.CurrentTick()) != nil {
			return TargetResolution{}, ErrActionDenied
		}
		if !e.canSummon(a, copyAt(b, s.Effect, power)) {
			return TargetResolution{}, ErrActionDenied
		}
	case "summon_cow":
		if s.Harmful || s.Target != "self" || !e.canSummon(a, cowAt(a)) {
			return TargetResolution{}, ErrActionDenied
		}
	case "hunt":
		if s.Target != "self" || !s.Harmful || e.notice == nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "illusionary_form", "morph":
		if s.Harmful || s.Target != "self" || a.condition("morph", e.CurrentTick()) != nil || s.Effect == "illusionary_form" && a.condition("illusionary_form", e.CurrentTick()) != nil || e.formTotal(power, s.Effect == "morph") == 0 {
			return TargetResolution{}, ErrActionDenied
		}
	case "denial":
		if s.Harmful || s.Target != "self" || a.vitals.HP >= a.healthLimit() || a.condition("denial", e.CurrentTick()) != nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "seance":
		if s.Harmful || s.Target != "room" || e.murderer() == nil || e.notice == nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "foresight":
		if !s.Harmful || s.Target != "player" || !b.isPlayer || e.notice == nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "dispel_illusion":
		if s.Harmful || s.Target != "room" || s.Range != 20 || !PKEligible(a.vitals.BaseMaxHP, a.durable.Flags) {
			return TargetResolution{}, ErrActionDenied
		}
	case "feign_death":
		if s.Harmful || s.Target != "self" || s.Duration != 0 || s.Drain != 5 || s.DrainMS != 5000 || !e.areaReady(a, s) || len(a.durable.Items) != 0 && e.automaticTransfers == nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "eavesdrop":
		if a != b || s.Harmful || s.Target != "self" || s.Drain != 1 || s.DrainMS != 500 || s.Duration != 0 || !e.areaReady(a, s) {
			return TargetResolution{}, ErrActionDenied
		}
	case "sweep":
		if a != b || s.Target != "ground" || s.Harmful || s.Range != 3 || e.automaticTransfers == nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "spore_burst":
		if !s.Harmful || s.Target != "wall" {
			return TargetResolution{}, ErrActionDenied
		}
	case "bramble_wall":
		if !s.Harmful || s.Target != "wall" || !e.canGrow(a.id) {
			return TargetResolution{}, ErrActionDenied
		}
	case "ring_of_flames":
		if s.Target != "combatant" || !s.Harmful {
			return TargetResolution{}, ErrActionDenied
		}
	case "elusion":
		if a != b || s.Target != "self" || s.Harmful || len(e.destinations(a)) == 0 {
			return TargetResolution{}, ErrActionDenied
		}
	case "rescue":
		if a != b || s.Target != "self" || s.Harmful || a.rescueDue != 0 || !e.mayTravel(a) || !e.legalTransit(e.deathRuntime.Home) {
			return TargetResolution{}, ErrActionDenied
		}
	case "nodeburst":
		if _, _, err := e.burstState(a); err != nil || a != b || s.Harmful || s.Target != "self" {
			return TargetResolution{}, ErrActionDenied
		}
	case "final_rites":
		if s.Range != 20 {
			return TargetResolution{}, ErrActionDenied
		}
		var err error
		unlawful, err = e.checkHostileField(a, s)
		if err != nil {
			return TargetResolution{}, err
		}
	case "bait", "holy_symbol":
		if s.Harmful || s.Target != "room" {
			return TargetResolution{}, ErrActionDenied
		}
	case "discordance":
		if !e.canDisrupt(a, s) {
			return TargetResolution{}, ErrActionDenied
		}
	case "truce":
		if !e.canTruce(a, s) {
			return TargetResolution{}, ErrActionDenied
		}
	case "silence":
		interval, err := CastTicks(s.DrainMS, e.tickHz)
		if s.Drain <= 0 || s.Drain > 65535 || err != nil || interval <= 0 || interval >= 1<<31 || s.Duration != 0 || !e.areaReady(a, s) {
			return TargetResolution{}, ErrActionDenied
		}
		fallthrough
	case "staff_of_jolting", "mana_bomb", "heat", "sandstorm", "flash", "spellbane", "qorbane", "shalillebane":
		var err error
		unlawful, err = e.checkHostileField(a, s)
		if err != nil {
			return TargetResolution{}, err
		}
	}
	if b.mob != nil && !s.targetsMob() {
		return TargetResolution{}, ErrActionDenied
	}
	if key, _, _ := spellAilment(s.Effect, power); key != "" {
		if !s.Harmful || b.condition(key, e.CurrentTick()) != nil {
			return TargetResolution{}, ErrActionDenied
		}
	}
	if _, ward := personalWard(s.Effect, power); ward {
		if s.Harmful || b.condition(s.Effect, e.CurrentTick()) != nil {
			return TargetResolution{}, ErrActionDenied
		}
	}
	switch s.Effect {
	case "mark_of_dishonor":
		if !s.Harmful || b.condition(s.Effect, e.CurrentTick()) != nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "blind", "dazzle":
		if !s.Harmful || !b.canBlind(s.Effect, e.CurrentTick()) {
			return TargetResolution{}, ErrActionDenied
		}
	case "hold":
		if !s.Harmful || !b.canHold(e.CurrentTick()) {
			return TargetResolution{}, ErrActionDenied
		}
	case "purify", "purge":
		negative := s.Effect == "purify"
		if negative != (a == b) || negative == s.Harmful || len(b.dispellable(negative, e.CurrentTick())) == 0 {
			return TargetResolution{}, ErrActionDenied
		}
	case "cure_poison", "cure_disease":
		if s.Harmful || !b.needsCure(s.Effect, e.CurrentTick()) {
			return TargetResolution{}, ErrActionDenied
		}
	case "mana_focus":
		if a != b || s.Harmful || a.condition(s.Effect, e.CurrentTick()) != nil {
			return TargetResolution{}, ErrActionDenied
		}
	case "mystic_touch":
		if s.Target != "player" || s.Mana != mysticTouchMana || a.trance == nil && a.vitals.Mana <= s.Mana+5 {
			return TargetResolution{}, ErrActionDenied
		}
		fallthrough
	case "breath_of_life", "relay":
		if _, err := e.planVitalTransfer(a, b, s.Effect, power); err != nil || s.Harmful {
			return TargetResolution{}, ErrActionDenied
		}
	case "wand_heal":
		if (e.collision.VolumeFlagsAt(a.position)^e.collision.VolumeFlagsAt(b.position))&world.Arena != 0 {
			return TargetResolution{}, ErrActionDenied
		}
		fallthrough
	case "heal", "hospice", "major_heal":
		if s.Harmful || s.Target == "player" && b.vitals.HP >= b.healthLimit() {
			return TargetResolution{}, ErrActionDenied
		}
	}
	if s.Effect == "forget" && (!s.Harmful || !e.canForget(b)) {
		return TargetResolution{}, ErrActionDenied
	}
	if s.selfCast() {
		if a != b || s.Harmful && e.collision.VolumeFlagsAt(a.position)&world.NoCombat != 0 {
			return TargetResolution{}, ErrActionDenied
		}
	}
	check, err := e.checkTarget(a, b, TargetCheck{Reach: s.Range, Hostile: s.Harmful && !s.selfCast(), Magic: true})
	if s.Effect == "ring_of_flames" && !check.ClearSight {
		return TargetResolution{}, ErrActionDenied
	}
	check.Unlawful = check.Unlawful || unlawful
	return check, err
}

// nearby reads only intersecting cells and returns a stable owner
// worklist. Iterate cells in X/Z order and entities by ID within a cell.
func (e *Engine) nearby(center world.Vec3, radius float64) []*entity {
	cell, err := world.CellForPosition(center)
	if err != nil {
		return nil
	}
	bound := int64(math.Ceil(radius / world.CellSizeMeters))
	var list []*entity
	for x := max(int64(math.MinInt32), int64(cell.X)-bound); x <= min(int64(math.MaxInt32), int64(cell.X)+bound); x++ {
		for z := max(int64(math.MinInt32), int64(cell.Z)-bound); z <= min(int64(math.MaxInt32), int64(cell.Z)+bound); z++ {
			c := e.registry.cells[world.CellCoord{X: int32(x), Z: int32(z)}]
			if c == nil {
				continue
			}
			start := len(list)
			for _, p := range c.entities {
				if distanceSquared(center, p.position) <= radius*radius {
					list = append(list, p)
				}
			}
			slices.SortFunc(list[start:], func(a, b *entity) int { return cmp.Compare(a.id, b.id) })
		}
	}
	return list
}

// relocate keeps identity, handoff generation and presence together.
func (e *Engine) relocate(p *entity, dest world.Vec3) error {
	if err := e.placeStopped(p, dest); err != nil {
		return err
	}
	e.publishRelocation(p)
	return nil
}

// Placement can fail. Compound operations publish the stopped sample
// only after their remaining infallible state changes are complete.
func (e *Engine) placeStopped(p *entity, dest world.Vec3) error {
	if err := e.placeRemap(p, dest); err != nil {
		return err
	}
	p.activeHeldDirs, p.activeRun, p.hasPending = 0, false, false
	p.pending = MoveIntent{}
	return nil
}

func (e *Engine) placeRemap(p *entity, dest world.Vec3) error {
	cell, err := world.CellForPosition(dest)
	if err != nil {
		return err
	}
	if cell != p.cell {
		tok, err := e.registry.beginHandoff(p.id, OwnerRef{Cell: p.cell, Generation: p.generation}, cell, dest)
		if err != nil {
			return err
		}
		if _, err = e.registry.commitHandoff(tok); err != nil {
			e.registry.abortHandoff(p.id)
			return err
		}
	} else {
		p.position = dest
	}
	p.history.Reset()
	return nil
}

func (e *Engine) publishRelocation(p *entity) {
	update := e.finalize(p, e.CurrentTick(), 0, false, false)
	update.Remapped = true
	if e.movement != nil {
		e.movement.OnMovement(update)
	}
}

func (e *Engine) blink(a *entity, c *pendingCast) error {
	flags := e.collision.VolumeFlagsAt(a.position)
	for range 16 {
		yaw, _ := rollBounded(e.rng, 0, int(MaxYaw))
		dist, _ := rollBounded(e.rng, 1, 8)
		dx, dz, _ := heldDirectionVector(MoveDirForward, uint16(yaw))
		p := a.position
		p.X += float64(dist) * dx
		p.Z += float64(dist) * dz
		if e.collision.SolidAt(p) || e.collision.VolumeFlagsAt(p) != flags {
			continue
		}
		if err := e.relocate(a, p); err != nil {
			return err
		}
		e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, 0)
		return nil
	}
	return ErrActionDenied
}

func (e *Engine) areaHit(a, b *entity, c *pendingCast, value int, sig DamageSignature) (DamageResult, error) {
	if b.mob != nil {
		damage, err := b.mob.mitigate(value, sig)
		if err != nil {
			return DamageResult{}, err
		}
		return e.routeDamage(a, b, damageIntent{amount: damage, spell: c.spell.ID})
	}
	l, err := e.loadout(b)
	if err != nil {
		return DamageResult{}, err
	}
	damage, _, err := l.mitigate(e.rng, a, b, value, sig)
	if err != nil {
		return DamageResult{}, err
	}
	if c.spell.Effect == "sandstorm" {
		damage = min(damage, b.vitals.HP-1)
	}
	if c.unlawful {
		a.durable.Flags |= FlagOutlaw
	}
	return e.routeDamage(a, b, damageIntent{amount: damage, spell: c.spell.ID, unlawful: c.unlawful})
}

func (e *Engine) earthquake(a *entity, c *pendingCast) error {
	severity, err := EarthquakeSeverity(c.power)
	if err != nil {
		return err
	}
	candidates := e.nearby(a.position, 20)
	candidates = append(candidates, a)
	for idx, b := range candidates {
		if b == a && idx != len(candidates)-1 {
			continue
		}
		if _, err := e.combatTarget(b.id); err != nil {
			continue
		}
		local := *c
		if a != b {
			check, err := e.checkTarget(a, b, TargetCheck{Reach: 20, Magic: true, Hostile: true})
			if err != nil {
				continue
			}
			local.unlawful = check.Unlawful
		}
		percent, err := EarthquakeDamagePercent(int(distanceSquared(a.position, b.position)))
		if err != nil || percent == 0 {
			continue
		}
		var raw int
		if b == a && c.origin == OriginItem {
			raw, err = EarthquakeItemSelfDamage(severity)
		} else {
			raw, err = RollEarthquakeDamage(e.rng, severity, percent)
		}
		if err != nil {
			return err
		}
		if _, err := e.areaHit(a, b, &local, raw, EarthquakeSignature()); err != nil && b == a {
			return err
		}
	}
	return nil
}
