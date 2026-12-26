package sim

import "errors"

var ErrCombatCooldown = errors.New("sim: combat cooldown")

type SwingResult struct {
	Pending             bool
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

// prepareSwing stages a paid shot or resolves an ordinary swing.
func (e *Engine) prepareSwing(source, target EntityID) (SwingResult, error) {
	return e.resolveSwing(source, target, nil)
}

// A committed shot rechecks both participants, sight, current defense
// and legality. Its cooldown and costs were already applied on admission.
func (e *Engine) resolveSwing(source, target EntityID, paid *pendingShot) (SwingResult, error) {
	var result SwingResult
	a, err := e.combatPlayer(source)
	if err != nil {
		return result, err
	}
	if a.cannotAttack(e.CurrentTick()) {
		return result, ErrActionDenied
	}
	if paid == nil {
		now := e.CurrentTick()
		ready, err := SwingReady(a.hasSwung, a.lastSwing, now, e.tickHz)
		if err != nil {
			return result, err
		}
		if !ready {
			return result, ErrCombatCooldown
		}
		a.hasSwung, a.lastSwing = true, now
	}
	b, err := e.combatTarget(target)
	if err != nil {
		return result, err
	}
	attack, err := e.loadout(a)
	if err != nil {
		return result, err
	}
	if paid != nil {
		if paid.target != b.id || paid.weaponID != attack.weaponItem.ID || a.touch != nil || !compatibleAmmo(attack.weapon, paid.ammo) {
			return result, ErrActionDenied
		}
		attack.ammo = paid.ammo
	}
	if attack.weapon.NoDamage && a.touch == nil {
		return result, ErrActionDenied
	}
	s := attack.stroke(a)
	aim := e.weatherAim(a)
	if attack.weapon.Ranged {
		s.attr = aim
	}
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
		defense, err = e.defenderLoadout(a, b)
		if err != nil {
			return result, err
		}
	}
	result.Stroke, result.Proficiency = s.ability, s.proficiency
	result.Unlawful = check.Unlawful
	eagle := a.condition("eagle_eyes", e.CurrentTick())
	if a.touch != nil || !attack.weapon.Ranged {
		eagle = nil
	}
	if eagle != nil {
		hitMod += eagle.amount
	}
	if !attack.weapon.Ranged || paid != nil || a.touch != nil {
		e.updateListener(a)
	}
	if light := e.roomAt(a, "forces_of_light"); light != nil && a.karma() > 0 {
		hitMod += 50 + light.power
	}
	mood := e.moodBoost(a, b)
	if mood {
		hitMod += 100
	}
	if attack.form != nil && a.touch == nil {
		result.Stroke, result.Proficiency = 0, 0
		result.Offense, err = attack.form.formRating(hitMod + a.battleOffense(e.CurrentTick()))
	} else {
		result.Offense, err = PlayerOffense(PlayerOffenseInput{Stroke: strokePower, Proficiency: profPower, Aim: aim, BaseMaxHP: a.vitals.BaseMaxHP, WeaponHitMod: hitMod, ExtraMods: a.battleOffense(e.CurrentTick())})
	}
	if err != nil {
		return result, err
	}
	if b.mob != nil {
		stats, lookupErr := e.mobMeleeStats(b, a.touch != nil || !attack.weapon.Ranged)
		if lookupErr != nil {
			return result, lookupErr
		}
		result.Defense = stats.defense
	} else {
		result.Defense, err = defense.defenseRating(b, a.touch != nil || !attack.weapon.Ranged)
	}
	if err != nil {
		return result, err
	}
	// All three default strokes skip the HasVigor gate.
	if attack.weapon.Ranged && a.touch == nil && paid == nil {
		if err = e.beginShot(a, b, attack, s.cost, check.Unlawful); err != nil {
			return result, err
		}
		result.Pending = true
		return result, nil
	}
	if s.cost > 0 && paid == nil {
		if _, err = e.PlayerApplyExertion(source, int64(s.cost), false); err != nil {
			return result, err
		}
	}
	if check.Unlawful {
		a.durable.Flags |= FlagOutlaw
	}
	e.disruptAttack(a)
	a.actedSinceEntry = true
	if err = e.PlayerStopResting(source); err != nil {
		return result, err
	}
	if paid != nil && e.bossCounter(a, b, 0) {
		return result, ErrActionDenied
	}
	if paid != nil && e.spoiledShot(a) {
		return result, nil
	}
	e.gaze(a, b, attack.weapon.Ranged && a.touch == nil)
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
	} else if m := attack.form; m != nil {
		sig = m.Attack
		result.Raw, err = RollMobDamage(e.rng, m.Level, m.MinDamage, m.MaxDamage)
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
	if eagle != nil {
		result.Raw++
	}
	if result.Raw, err = e.battleDamage(a, result.Raw); err != nil {
		return result, err
	}
	if e.roomAt(a, "killing_fields") != nil {
		bonus, err := rollBounded(e.rng, 2, 5)
		if err != nil {
			return result, err
		}
		result.Raw += bonus
	}
	if mood {
		bonus, err := rollBounded(e.rng, 1, 5)
		if err != nil {
			return result, err
		}
		result.Raw += bonus
	}
	if b.mob != nil {
		result.Damage, err = b.mob.mitigate(result.Raw, sig)
	} else {
		result.Damage, result.Block, err = defense.mitigate(e.rng, a, b, result.Raw, sig)
	}
	return result, err
}
