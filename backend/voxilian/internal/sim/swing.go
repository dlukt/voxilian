package sim

import "errors"

var ErrCombatCooldown = errors.New("sim: combat cooldown")

type SwingResult struct {
	Stroke, Proficiency uint16
	Offense, Defense    int
	Hit                 HitResolution
	Block               BlockOutcome
	Raw, Damage         int
	Unlawful            bool
}

type stroke struct {
	ability, proficiency      uint16
	factor, attr, reach, cost int
	tag                       ResistanceTag
}

func (l loadout) stroke(attacker *entity) stroke {
	if !l.armed {
		return stroke{430, 450, 100, attacker.combat.Might, 2, 5000, ResistWeaponUnarmed | ResistWeaponPunch}
	}
	w := l.weapon
	if w.Ranged {
		return stroke{425, w.Proficiency, 90, attacker.combat.Aim, w.Range, StandardSwingExertionCost, ResistanceTag(l.ammo.Attack.Weapon)}
	}
	tag := [...]ResistanceTag{ResistWeaponBludgeon, ResistWeaponThrust, ResistWeaponSlash}[w.Family] | ResistWeaponNonMagic
	if w.Quality == WeaponQualityNerudite {
		tag |= ResistWeaponNerudite
	}
	return stroke{421, w.Proficiency, 80, attacker.combat.Might, w.Range, StandardSwingExertionCost, tag}
}

func (e *Engine) rollWeapon(l loadout, a, b *entity, s stroke) (int, error) {
	var base int
	var err error
	if l.weapon.Ranged {
		base, err = projectileBase(e.rng, l.weapon, l.ammo, b.mob != nil && b.mob.slot.profile.Flags&MobUndead != 0)
	} else if l.armed {
		base, err = RollWeaponBase(e.rng, l.weapon.Family, l.weapon.Quality)
	} else {
		base, err = rollBounded(e.rng, 1, 4)
	}
	if err != nil {
		return 0, err
	}
	return RawWeaponDamage(RawDamageInput{WeaponBaseDamage: base, DamageBonus: l.damageBonus, DamageFactor: s.factor, Proficiency: a.skill(s.proficiency), MaxProfDamage: 5, Attr: s.attr})
}

// prepareSwing performs the attempt and pays its cost. Damage is
// consumed immediately by the caller in the same owner turn.
func (e *Engine) prepareSwing(source, target EntityID) (SwingResult, error) {
	var result SwingResult
	a, err := e.combatPlayer(source)
	if err != nil {
		return result, err
	}
	now := e.CurrentTick()
	ready, err := SwingReady(a.hasSwung, a.lastSwing, now, e.tickHz)
	if err != nil {
		return result, err
	}
	if !ready {
		return result, ErrCombatCooldown
	}
	a.hasSwung, a.lastSwing = true, now
	b, err := e.combatTarget(target)
	if err != nil {
		return result, err
	}
	attack, err := e.loadout(a)
	if err != nil {
		return result, err
	}
	// Ranged attacks must enter through an ammunition debit.
	if (attack.weapon.NoDamage || attack.weapon.Ranged) && a.touch == nil {
		return result, ErrActionDenied
	}
	s := attack.stroke(a)
	strokePower, profPower, hitMod := a.skill(s.ability), a.skill(s.proficiency), attack.hitMod
	if a.touch != nil {
		s = stroke{ability: a.touch.spell.ID, reach: 2, tag: ResistWeaponUnarmed | ResistWeaponPunch}
		hitMod = 0
		strokePower = a.spell(s.ability)
		if strokePower == 0 {
			return result, ErrActionDenied
		}
		profPower, err = TouchProficiency(a.skill(430), a.runtimeInputs.EffectiveMysticism)
		if err != nil {
			return result, err
		}
	}
	check, err := e.checkTarget(a, b, TargetCheck{Reach: s.reach, Hostile: true})
	if err != nil {
		return result, err
	}
	var defense loadout
	if b.mob == nil {
		defense, err = e.loadout(b)
		if err != nil {
			return result, err
		}
	}
	result.Stroke, result.Proficiency = s.ability, s.proficiency
	result.Unlawful = check.Unlawful
	result.Offense, err = PlayerOffense(PlayerOffenseInput{Stroke: strokePower, Proficiency: profPower, Aim: a.combat.Aim, BaseMaxHP: a.vitals.BaseMaxHP, WeaponHitMod: hitMod})
	if err != nil {
		return result, err
	}
	if b.mob != nil {
		result.Defense = b.mob.rating
	} else {
		result.Defense, err = defense.defenseRating(b, a.touch != nil || !attack.weapon.Ranged)
	}
	if err != nil {
		return result, err
	}
	// All three default strokes skip the HasVigor gate.
	if s.cost > 0 {
		if _, err = e.PlayerApplyExertion(source, int64(s.cost), false); err != nil {
			return result, err
		}
	}
	if check.Unlawful {
		a.durable.Flags |= FlagOutlaw
	}
	e.breakTrance(a)
	a.actedSinceEntry = true
	if err = e.PlayerStopResting(source); err != nil {
		return result, err
	}
	result.Hit, err = RollHit(e.rng, result.Offense, result.Defense)
	if err != nil || !result.Hit.Landed {
		return result, err
	}
	sig := DamageSignature{Weapon: uint32(s.tag)}
	if a.touch != nil {
		var karma int
		var undead bool
		if b.mob != nil {
			karma = b.mob.slot.profile.Karma
			undead = b.mob.slot.profile.Flags&MobUndead != 0
		} else {
			karma = int(b.durable.Karma)
		}
		result.Raw, err = a.touch.touchDamage(e.rng, karma, undead)
		sig.Spell = uint32(ResistSpellAll | a.touch.spell.Damage)
	} else {
		if attack.weapon.Ranged {
			sig = attack.ammo.Attack
		} else if attack.weapon.Attack != (DamageSignature{}) {
			sig = attack.weapon.Attack
		}
		result.Raw, err = e.rollWeapon(attack, a, b, s)
	}
	if err != nil {
		return result, err
	}
	if b.mob != nil {
		result.Damage, err = b.mob.mitigate(result.Raw, sig)
	} else {
		result.Damage, result.Block, err = defense.mitigate(e.rng, b, result.Raw, sig)
	}
	return result, err
}
