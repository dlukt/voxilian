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
	case "shatter":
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
