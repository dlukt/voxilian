package sim

import "slices"

// Eligibility is shared with direct pickup. Sweep changes only reach
// and selection. A ground event alone never authorizes possession.
func (e *Engine) mayPickUp(a *entity, o GroundObject, reach int, at int64) bool {
	if o.Kind != KindGroundItem || o.ProtectedUntil > at && o.Victim != a.characterID && !PKEligible(a.vitals.BaseMaxHP, a.durable.Flags) {
		return false
	}
	d := distanceSquared(a.position, o.Position)
	return d <= float64(reach*reach) && e.clearSight(a.position, o.Position, d)
}

func (p *itemPlan) pickup(id EntityID, o GroundObject) {
	v := &p.Players[0]
	p.pickups = append(p.pickups, id)
	v.addPack(parcel{item: o.Item, contents: o.Contents})
	p.move(PickupItem, o.Item, ItemPlace{Position: o.Position}, packPlace(v.Entity.CharacterID), o.Item.Qty)
}

func (e *Engine) sweep(a *entity, c *pendingCast) error {
	p := itemPlan{Players: []PlayerView{a.view()}}
	if e.deathRuntime.NowSeconds != nil {
		p.At = e.deathRuntime.NowSeconds()
	}
	var available []EntityID
	for _, cell := range areaCells(a.position, c.spell.Range) {
		for id := range e.ground.cells[cell] {
			if e.ground.claims[id] == 0 && e.mayPickUp(a, e.ground.objects[id], c.spell.Range, p.At) {
				available = append(available, id)
			}
		}
	}
	slices.Sort(available)
	limit := min(15, max(2, c.power/6))
	free := InventoryLimit - len(a.durable.Items) - len(a.contents)
	for len(available) > 0 && len(p.pickups) < limit && free > 0 {
		i, err := rollBounded(e.rng, 0, len(available)-1)
		if err != nil {
			return err
		}
		id := available[i]
		available[i] = available[0]
		available = available[1:]
		obj := e.ground.objects[id]
		if n := 1 + len(obj.Contents); n <= free {
			p.pickup(id, obj.clone())
			free -= n
		}
	}
	if len(p.pickups) == 0 {
		e.combatEffect(EffectCastResolved, a.id, a, c.spell.ID, 0)
		return nil
	}
	return e.beginSpellTransfer(a, c, p)
}

// A spell transfer can hold two participants. Only the original caster
// receives its release and training event.
func (e *Engine) beginSpellTransfer(a *entity, c *pendingCast, p itemPlan) error {
	if e.automaticTransfers == nil {
		return ErrPlayerBusy
	}
	if len(p.Players) == 0 || p.Players[0].Entity.ID != a.id {
		return ErrActionDenied
	}
	for _, v := range p.Players {
		if v.Status.Vitals.Validate() != nil {
			return ErrActionDenied
		}
		if err := ValidateInventory(v.Durable.Items, v.Contents); err != nil {
			return err
		}
	}
	tr, err := e.holdTransfer(p)
	if err != nil {
		return err
	}
	if !e.automaticTransfers(tr) {
		_ = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeAborted)
		return ErrPlayerBusy
	}
	a.change.release = c
	e.transfers[tr.ID].caster = a.id
	e.transfers[tr.ID].release = c
	return nil
}
