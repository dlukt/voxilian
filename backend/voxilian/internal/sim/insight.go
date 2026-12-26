package sim

import (
	"fmt"
	"slices"
	"strings"
)

func (s SpellProfile) personalChannel() bool {
	return s.Effect == "eavesdrop" || s.Effect == "feign_death"
}

func (e *Engine) eavesdropping(id EntityID) bool {
	a := e.channel(id)
	return a != nil && !a.suspended && a.spell.Effect == "eavesdrop"
}

func foresightBand(percent int16) string {
	for i, limit := range [...]int16{16, 32, 48, 64, 80, 90} {
		if percent < limit {
			return [...]string{"knows of", "adequate", "mediocre", "good", "practitioner", "great"}[i]
		}
	}
	return "master"
}

func (e *Engine) foresight(a, b *entity, c *pendingCast) error {
	type ability struct {
		kind string
		PlayerAbilityState
	}
	list := make([]ability, 0, len(b.durable.Spells)+len(b.durable.Skills))
	for _, s := range b.durable.Spells {
		list = append(list, ability{"spell", s})
	}
	for _, s := range b.durable.Skills {
		list = append(list, ability{"skill", s})
	}
	// Mirror the original prepended list and one-based alternating swaps.
	slices.Reverse(list)
	last := len(list) - 1
	for i := 1; i < last/2; i += 2 {
		j := last - i
		list[i-1], list[j-1] = list[j-1], list[i-1]
	}
	n := min(len(list), max(1, min(10, c.power/4)))
	var parts []string
	pos := 0
	for range n {
		hop, _ := rollBounded(e.rng, 1, len(list)/n)
		pos += hop
		v := list[pos-1]
		parts = append(parts, fmt.Sprintf("%s %d (%s)", v.kind, v.ID, foresightBand(v.Ability)))
	}
	if n == 0 {
		e.notify(a.id, "You sense no learned abilities.")
	} else {
		e.notify(a.id, "You sense "+strings.Join(parts, ", ")+".")
	}
	e.combatEffect(EffectCastResolved, a.id, b, c.spell.ID, 0)
	return nil
}
