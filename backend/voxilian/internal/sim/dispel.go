package sim

import (
	"cmp"
	"slices"
)

type dispelTarget struct {
	id  uint16
	key string
}

func (p *entity) dispellable(negative bool, tick uint32) []dispelTarget {
	var out []dispelTarget
	for key, t := range p.conditions {
		if t.spell.Harmful == negative && p.condition(key, tick) != nil {
			out = append(out, dispelTarget{t.spell.ID, key})
		}
	}
	if t := p.touch; !negative && t != nil && tick-t.start < t.duration {
		out = append(out, dispelTarget{t.spell.ID, "touch"})
	}
	if negative && p.heldAt(tick) {
		out = append(out, dispelTarget{p.hold.spell.ID, "hold"})
	}
	slices.SortFunc(out, func(a, b dispelTarget) int {
		if a.id == b.id {
			return cmp.Compare(a.key, b.key)
		}
		return cmp.Compare(a.id, b.id)
	})
	return out
}

func (e *Engine) dispel(a, b *entity, c *pendingCast) error {
	return e.routeEffect(a, b, func(target *entity) error {
		now := e.CurrentTick()
		candidates := target.dispellable(c.spell.Effect == "purify", now)
		if len(candidates) == 0 {
			return ErrActionDenied
		}
		guaranteed := -1
		if len(candidates) >= 2 && c.power >= 60 {
			guaranteed, _ = rollBounded(e.rng, 0, len(candidates)-1)
		}
		removed := 0
		for i, t := range candidates {
			if i != guaranteed {
				roll, err := RollD100(e.rng)
				if err != nil {
					return err
				}
				if roll >= c.power {
					continue
				}
			}
			switch t.key {
			case "touch":
				target.touch = nil
			case "hold":
				target.hold = nil
			default:
				e.endCondition(target, t.key, now)
			}
			removed++
		}
		target.refreshAttributes(now)
		e.combatEffect(EffectCastResolved, a.id, target, c.spell.ID, removed)
		return nil
	})
}
