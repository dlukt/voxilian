package sim

import "strings"

func formWeight(power, level int, morph bool) int {
	w := power
	if !morph {
		w = w * 130 / 100
	}
	weight := level
	if level > w {
		weight = w - 2*(level-w)
	}
	if !morph && weight < -99 {
		return 0
	}
	return min(100, max(1, weight))
}

func (e *Engine) formTotal(power int, morph bool) int {
	if e.population == nil {
		return 0
	}
	total := 0
	for _, m := range e.population.forms {
		total += formWeight(power, m.Level, morph)
	}
	return total
}

// A named template can steer an unfinished trance. Invalid or too
// difficult choices stay private and leave its original deadline alone.
func (e *Engine) steerForm(a *entity, c *pendingCast, text string) {
	if e.population == nil {
		return
	}
	key := strings.TrimSpace(text)
	morph := c.spell.Effect == "morph"
	for _, m := range e.population.forms {
		if !strings.EqualFold(key, m.Key) {
			continue
		}
		penalty, _ := rollBounded(e.rng, 0, 10)
		if c.power <= m.Level+penalty && !(morph && c.power == 99) {
			return
		}
		c.form = m.ID
		c.duration = 0
		e.stepTrance(a, e.CurrentTick())
		return
	}
}

func (e *Engine) chooseForm(c *pendingCast) *MobProfile {
	morph := c.spell.Effect == "morph"
	if e.population == nil {
		return nil
	}
	if c.form != 0 {
		m := e.population.profiles[c.form]
		if m == nil || m.Flags&MobMorphable == 0 {
			return nil
		}
		return m
	}
	total := e.formTotal(c.power, morph)
	if total == 0 {
		return nil
	}
	n, _ := rollBounded(e.rng, 0, total)
	for _, m := range e.population.forms {
		weight := formWeight(c.power, m.Level, morph)
		if weight == 0 {
			continue
		}
		n -= weight
		if n <= 0 {
			return m
		}
	}
	return nil
}

func (e *Engine) castForm(a *entity, c *pendingCast) error {
	m := e.chooseForm(c)
	if m == nil {
		return ErrActionDenied
	}
	if c.spell.Effect == "morph" {
		return e.applyMorph(a, c, m)
	}
	if err := e.variableEnchantment(a, a, c, (90+2*c.power)*1000, int(m.ID)); err != nil {
		return err
	}
	e.notify(a.id, "You take the form of "+m.Key+".")
	return nil
}

func (s SpellProfile) formSpell() bool { return s.Effect == "illusionary_form" || s.Effect == "morph" }
