package sim

import (
	"cmp"
	"slices"
)

// The channel and the personal defense share one lifetime. No ground
// corpse, life transition, death receipt or respawn timer is involved.
func (e *Engine) playDead(p *entity, c *pendingCast) error {
	ch, err := e.startChannel(p, c)
	if err != nil {
		return err
	}
	e.endCondition(p, "morph", e.CurrentTick())
	e.endCondition(p, "illusionary_form", e.CurrentTick())
	if p.conditions == nil {
		p.conditions = make(map[string]*timedSpell)
	}
	ch.amount = 3 * c.power
	p.conditions["feign_death"] = &ch.timedSpell
	return nil
}

func (e *Engine) feign(p *entity, c *pendingCast) error {
	plan := itemPlan{Players: []PlayerView{p.view()}}
	if e.deathRuntime.NowSeconds != nil {
		plan.At = e.deathRuntime.NowSeconds()
	}
	items := slices.Clone(p.durable.Items)
	slices.SortFunc(items, func(a, b PlayerInventoryItemState) int { return cmp.Compare(a.ID, b.ID) })
	chance := min(10, max(1, 10-c.power/10))
	for _, item := range items {
		if item.ProtoID == 2009 || e.deathRuntime.KeepItem != nil && e.deathRuntime.KeepItem(item.ProtoID) {
			continue
		}
		if item.Slot != "head" && item.Slot != "hand" {
			roll, _ := RollD100(e.rng)
			if roll >= chance {
				continue
			}
		}
		if err := plan.dropRoot(item.ID); err != nil {
			return err
		}
	}
	if len(plan.drops) == 0 {
		return e.playDead(p, c)
	}
	return e.beginSpellTransfer(p, c, plan)
}
