package sim

import "encoding/json"

type manaCrystal struct {
	Maker CharacterID `json:"maker"`
	Mana  int         `json:"mana"`
}

func (e *Engine) crystalReady(s SpellProfile) bool {
	if e.commerce.Product == nil || e.automaticTransfers == nil || s.Harmful || s.Drain != 2 || s.DrainMS != 1000 {
		return false
	}
	v, ok := e.commerce.Product(ManaCrystalID)
	return ok && !v.Currency
}

// Absence permits creation. An invalid existing charge must never be
// overwritten or redeemed, even after an offline ownership change.
func (p *entity) viewCrystal() (PlayerInventoryItemState, int, error) {
	var current PlayerInventoryItemState
	var charge manaCrystal
	for _, it := range p.durable.Items {
		if it.ProtoID != ManaCrystalID {
			continue
		}
		if current.ID != 0 || it.ID <= 0 || it.Slot != "pack" || it.Qty != 1 || json.Unmarshal(it.Enchants, &charge) != nil || charge.Maker != p.characterID || charge.Mana < 1 || charge.Mana > 250 {
			return PlayerInventoryItemState{}, 0, ErrActionDenied
		}
		current = it
	}
	return current, charge.Mana, nil
}

func (e *Engine) chargeCrystal(p *entity, song *areaSpell) error {
	it, mana, err := p.viewCrystal()
	if err != nil {
		return err
	}
	roll, _ := rollBounded(e.rng, 1, 99)
	mana++
	if roll <= song.power {
		mana++
	}
	capacity := min(250, min(250, p.vitals.MaxMana)*130/100)
	if capacity <= 0 {
		return ErrActionDenied
	}
	attr, _ := json.Marshal(manaCrystal{Maker: p.characterID, Mana: min(mana, capacity)})
	plan := e.spellItems(p, p)
	v, cost, err := LoseMana(p.vitals, song.spell.Drain)
	if err != nil || cost != song.spell.Drain {
		return ErrActionDenied
	}
	plan.Players[0].Status.Vitals = v
	if it.ID == 0 {
		err = plan.conjure(PlayerInventoryItemState{ProtoID: ManaCrystalID, Qty: 1, Enchants: attr})
	} else {
		it.Enchants = attr
		err = plan.modify(0, it)
	}
	if err != nil {
		return err
	}
	if err = e.beginSpellTransfer(p, nil, plan); err != nil {
		return err
	}
	e.transfers[p.change.transfer].pulse = song
	return nil
}

func (e *Engine) useCrystal(p *entity, id int64) (PlayerChange, error) {
	it, mana, err := p.viewCrystal()
	if err != nil || it.ID != id {
		return PlayerChange{}, ErrActionDenied
	}
	after := p.view()
	if _, err := after.extractRoot(id); err != nil {
		return PlayerChange{}, err
	}
	v, _, err := GainMana(p.vitals, min(mana, max(0, 250-p.vitals.Mana)), false)
	if err != nil {
		return PlayerChange{}, err
	}
	after.Status.Vitals = v
	change, err := p.holdChange(after, p.stomachAnchorTick, []StackDebit{{ItemID: id, ProtoID: ManaCrystalID, Before: 1, Amount: 1}})
	if err == nil {
		p.change.interrupt = true
	}
	return change, err
}
