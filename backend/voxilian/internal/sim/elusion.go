package sim

import "strings"

// A spoken choice belongs to the paid trance that opened it. Normal
// interruption discards it without any separate mailbox or timer.
type spokenChoice struct {
	options  []string
	answer   string
	deadline uint64
}

func (e *Engine) prompt(a *entity, c *pendingCast, text string, options []string, seconds int) {
	c.choice = &spokenChoice{options: options, deadline: e.elapsedTicks + uint64(e.tickHz*seconds)}
	e.notify(a.id, text)
}
func (e *Engine) notify(id EntityID, text string) {
	if e.notice != nil {
		e.notice(id, text)
	}
}

func (e *Engine) answerSpell(a *entity, text string) bool {
	c := a.trance
	if c != nil && c.spell.Effect == "illusionary_form" {
		e.steerForm(a, c, text)
		return true
	}
	if c == nil || c.choice == nil {
		return false
	}
	if e.elapsedTicks >= c.choice.deadline {
		e.breakTrance(a)
		return true
	}
	c.choice.answer = strings.TrimSpace(text)
	c.duration = 0
	e.stepTrance(a, e.CurrentTick())
	return true
}

func (e *Engine) destinations(a *entity) []string {
	if !e.mayTravel(a) || e.notice == nil {
		return nil
	}
	local := false
	var names []string
	for _, s := range e.travelSites {
		if !e.legalTransit(s.Position) {
			continue
		}
		if distanceSquared(a.position, s.Position) <= 144 {
			local = true
		} else {
			names = append(names, s.Name)
		}
	}
	if !local {
		return nil
	}
	return names
}

func (e *Engine) beginElusion(a *entity, c *pendingCast) {
	options := e.destinations(a)
	if len(options) == 0 {
		e.breakTrance(a)
		return
	}
	count := min(len(options), max(1, c.power/16))
	for i := range count {
		j, _ := rollBounded(e.rng, i, len(options)-1)
		options[i], options[j] = options[j], options[i]
	}
	options = options[:count]
	e.prompt(a, c, "Say a destination within 30 seconds. Choose "+strings.Join(options, ", ")+".", options, 30)
}

func (e *Engine) elude(a *entity, c *pendingCast) error {
	for _, option := range c.choice.options {
		if strings.EqualFold(option, c.choice.answer) {
			for _, site := range e.travelSites {
				if site.Name == option && distanceSquared(a.position, site.Position) > 144 && e.travel(a, site.Position) == nil {
					e.notify(a.id, "You arrive in "+site.Name+".")
					e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, c.power)
					return nil
				}
			}
		}
	}
	e.notify(a.id, "That destination is unavailable.")
	return ErrActionDenied
}
