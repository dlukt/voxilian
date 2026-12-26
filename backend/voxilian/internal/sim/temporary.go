package sim

import "encoding/json"

// Direct ownership changes and magic edits install a new durable image.
// Cache the first deadline for that image so ordinary gear needs no
// per-tick scan. Wear and ammunition may decrease in place.
type equipmentTimer struct {
	image *PlayerDurableState
	next  int64
}

func (it PlayerInventoryItemState) madeUntil() int64 {
	if len(it.Enchants) <= 2 {
		return 0
	}
	var attrs struct {
		Until int64 `json:"made_until"`
	}
	if json.Unmarshal(it.Enchants, &attrs) != nil {
		return 0
	}
	return attrs.Until
}

func (e *Engine) expired(it PlayerInventoryItemState) bool {
	until := it.madeUntil()
	return until != 0 && (e.deathRuntime.NowSeconds == nil || e.deathRuntime.NowSeconds() >= until)
}

func (e *Engine) expireEquipment(p *entity) bool {
	if p.durable == nil || e.automaticTransfers == nil || e.deathRuntime.NowSeconds == nil {
		return false
	}
	timer := &p.equipmentTimer
	if timer.image != p.durable {
		*timer = equipmentTimer{image: p.durable}
		for _, it := range p.durable.Items {
			if until := it.madeUntil(); until != 0 && (timer.next == 0 || until < timer.next) {
				timer.next = until
			}
		}
	}
	if timer.next == 0 || timer.next > e.deathRuntime.NowSeconds() {
		return false
	}
	plan := e.spellItems(p, p)
	for _, it := range p.durable.Items {
		if until := it.madeUntil(); until != 0 && until <= plan.At {
			if err := plan.expend(0, it.ID, it.Qty); err != nil {
				return false
			}
		}
	}
	if len(plan.Moves) == 0 {
		timer.image = nil
		return false
	}
	return e.beginSpellTransfer(p, nil, plan) == nil
}

// Timed items must remain directly visible to an owner's expiry scan.
func (it PlayerInventoryItemState) directOnly() bool {
	return it.ProtoID == ManaCrystalID || it.madeUntil() != 0
}

func (e *Engine) canHandOff(it PlayerInventoryItemState) bool {
	return it.ProtoID != ManaCrystalID && !e.expired(it) && !e.curseLocked(it)
}

func (e *Engine) keepOnDeath(it PlayerInventoryItemState) bool {
	return it.directOnly() || it.bonded() || e.deathRuntime.KeepItem != nil && e.deathRuntime.KeepItem(it.ProtoID)
}

func (e *Engine) curseLocked(it PlayerInventoryItemState) bool {
	if it.Slot != "hand" {
		return false
	}
	_, ok := e.gearEffect(it, "curse")
	return ok
}
