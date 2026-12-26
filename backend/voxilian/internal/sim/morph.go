package sim

import "math"

func restoreMorph(v PlayerVitals, delta int) PlayerVitals {
	if delta != 0 {
		v.MaxHP = int(min(int64(math.MaxInt), max(int64(minMaxHP), satAddSigned(int64(v.MaxHP), -int64(delta)))))
	}
	return v
}

func (e *Engine) applyMorph(p *entity, c *pendingCast, m *MobProfile) error {
	scale, _ := rollBounded(e.rng, 90, 110)
	level := max(1, m.Level*scale/100)
	current := p.vitals.MaxHP
	diff := level - current
	// Compute the signed percentage without overflowing at large HP.
	after, delta, err := AdjustMaxHP(p.vitals, diff/100*c.power+diff%100*c.power/100)
	if err != nil {
		return err
	}
	roll, _ := rollBounded(e.rng, 80, 120)
	base := satMul(int64(current), int64(60+3*c.power)) / int64(level)
	ms := satMul(max(1, satMul(base, int64(roll))/100), 1000)
	if ms > math.MaxInt {
		return ErrInvalidCastTiming
	}
	if err = e.enchant(p, p, c, int(ms), delta); err != nil {
		return err
	}
	p.conditions["morph"].form = m
	e.endCondition(p, "illusionary_form", e.CurrentTick())
	e.commitRuntimeVitals(p, after, "morph")
	e.reconcileHealth(p, e.CurrentTick())
	e.notify(p.id, "You transform into "+m.Key+".")
	return nil
}

func (p *entity) morph(tick uint32) *MobProfile {
	if c := p.condition("morph", tick); c != nil {
		return c.form
	}
	return nil
}

func (m *MobProfile) formRating(bonus int) (int, error) {
	rating, err := MonsterRating(m.Level, m.Difficulty)
	if err != nil {
		return 0, err
	}
	return min(maxMonsterRating, max(minCombatRating, rating+bonus)), nil
}
