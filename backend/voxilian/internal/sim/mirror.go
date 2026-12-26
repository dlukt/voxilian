package sim

// A copy holds only an entity identity. Resolve the original's current
// statistics on each use without equipping, wearing or firing its items.
type mobStroke struct {
	offense, defense int
	sig              DamageSignature
	profile          *MobProfile
	original         *entity
	gear             loadout
	stroke           stroke
}

func (e *Engine) mobMeleeStats(p *entity, parry bool) (mobStroke, error) {
	m := p.mob
	out := mobStroke{offense: m.rating, defense: m.rating, sig: m.slot.profile.Attack, profile: m.slot.profile}
	if m.summon == nil || m.summon.original == 0 {
		return out, nil
	}
	original, err := e.registry.lookup(m.summon.original)
	if err != nil || !original.isPlayer || original.durable == nil || original.lifeState != PlayerLifeAlive || original.recoveryRequired {
		return out, ErrActionDenied
	}
	l, err := e.loadout(original)
	if err != nil {
		return out, err
	}
	out.defense, err = l.defenseRating(original, parry)
	if err != nil {
		return out, err
	}
	if l.form != nil {
		out.offense, err = l.form.formRating(original.battleOffense(e.CurrentTick()))
		out.profile, out.sig = l.form, l.form.Attack
		return out, err
	}
	if l.weapon.Ranged {
		l = loadout{}
	}
	s := l.stroke(original)
	out.original, out.gear, out.stroke = original, l, s
	out.offense, err = PlayerOffense(PlayerOffenseInput{Stroke: original.skill(s.ability), Proficiency: original.skill(s.proficiency), Aim: e.weatherAim(original), BaseMaxHP: original.vitals.BaseMaxHP, WeaponHitMod: l.hitMod, ExtraMods: original.battleOffense(e.CurrentTick())})
	out.sig = DamageSignature{Weapon: uint32(s.tag)}
	if l.weapon.Attack != (DamageSignature{}) {
		out.sig = l.weapon.Attack
	}
	return out, err
}

func (e *Engine) mobHitDamage(s mobStroke, target *entity) (int, error) {
	if s.original != nil {
		raw, err := e.rollWeapon(s.gear, s.original, target, s.stroke)
		if err != nil {
			return 0, err
		}
		return e.battleDamage(s.original, raw)
	}
	return RollMobDamage(e.rng, s.profile.Level, s.profile.MinDamage, s.profile.MaxDamage)
}
