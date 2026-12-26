package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"slices"
)

func (e *Engine) resistantGear(it PlayerInventoryItemState) bool {
	switch it.ProtoID {
	case 2008, 2010, 2012, 2013:
		return true
	}
	_, protected := e.gearEffect(it, "shroud")
	return protected
}

func (e *Engine) inventorySpellReady(a, b *entity, s SpellProfile) bool {
	if s.Target != "player" || !b.isPlayer || b.portalInFlight || e.automaticTransfers == nil || e.deathRuntime.NowSeconds == nil {
		return false
	}
	if s.Effect == "remove_curse" {
		return !s.Harmful && slices.ContainsFunc(b.durable.Items, e.curseLocked)
	}
	if !s.Harmful || a == b || (e.collision.VolumeFlagsAt(a.position)|e.collision.VolumeFlagsAt(b.position))&world.Arena != 0 {
		return false
	}
	switch s.Effect {
	case "swap", "shatter":
		return e.commerce.Product != nil
	case "brittle":
		l, err := e.loadout(b)
		return err == nil && l.armed && l.weaponItem.Hits > 0 && !e.resistantGear(l.weaponItem)
	}
	return false
}

func (e *Engine) inventorySpell(a, b *entity, c *pendingCast) error {
	plan := e.spellItems(a, b)
	index := len(plan.Players) - 1
	v := &plan.Players[index]
	switch c.spell.Effect {
	case "swap":
		if err := e.swapPrizes(&plan, c.power); err != nil {
			return err
		}
	case "shatter":
		if err := e.shatter(&plan, c.power); err != nil {
			return err
		}
	case "remove_curse":
		// Force unuse without modifying the curse on the instance.
		for j, it := range v.Durable.Items {
			if e.curseLocked(it) {
				plan.move(EquipItem, it, directPlace(b.characterID, it), packPlace(b.characterID), it.Qty)
				v.Durable.Items[j].Slot = "pack"
			}
		}
	case "brittle":
		l, err := e.loadout(b)
		if err != nil || !l.armed {
			return ErrActionDenied
		}
		it := l.weaponItem
		roll, _ := rollBounded(e.rng, 1, max(1, c.power/2))
		it.Hits = max(1, it.Hits-10-int32(roll))
		if err = plan.modify(index, it); err != nil {
			return err
		}
	default:
		return ErrActionDenied
	}
	return e.beginSpellTransfer(a, c, plan)
}

func (e *Engine) swapPrizes(plan *itemPlan, power int) error {
	a, b := &plan.Players[0], &plan.Players[1]
	left, ok := e.drawPrize(*a, 1, true)
	if !ok {
		return ErrActionDenied
	}
	right, ok := e.drawPrize(*b, 1+power/25, true)
	if !ok || !e.prizeAllowed(left, true) || !e.prizeAllowed(right, true) || left.ID == right.ID {
		return ErrActionDenied
	}
	// Validate both trees before either extraction. Every operation below
	// touches the detached prediction only until both owners commit.
	if _, err := plan.spellRoot(0, left.ID); err != nil {
		return err
	}
	if _, err := plan.spellRoot(1, right.ID); err != nil {
		return err
	}
	out, err := a.extractRoot(left.ID)
	if err != nil {
		return err
	}
	in, err := b.extractRoot(right.ID)
	if err != nil {
		return err
	}
	a.addPack(in)
	b.addPack(out)
	plan.move(SwapItem, left, directPlace(a.Entity.CharacterID, left), packPlace(b.Entity.CharacterID), left.Qty)
	plan.move(SwapItem, right, directPlace(b.Entity.CharacterID, right), packPlace(a.Entity.CharacterID), right.Qty)
	return nil
}
