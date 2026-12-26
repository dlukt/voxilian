package sim

import (
	"encoding/json"
	"math"
	"slices"
)

// ManaCrystalID is reserved for caster-owned mana charges.
const ManaCrystalID = 3060

// These are server-only ledger operations. They cannot be requested
// through the ordinary item-action opcodes.
const (
	ConjureItem ItemActionKind = 20 + iota
	ModifyItem
	ExpendItem
	SwapItem
)

func (m ItemMove) CreatesInstance() bool {
	return m.Kind == ConjureItem || m.Kind == GiveItem && m.Qty < m.Item.Qty
}

func (e *Engine) spellItems(a, b *entity) itemPlan {
	p := itemPlan{Players: []PlayerView{a.view()}, container: e.container}
	if b != a {
		p.Players = append(p.Players, b.view())
	}
	if e.deathRuntime.NowSeconds != nil {
		p.At = e.deathRuntime.NowSeconds()
	}
	return p
}

func validSpellItem(it PlayerInventoryItemState) bool {
	var obj map[string]json.RawMessage
	return it.ProtoID > 0 && it.ProtoID <= math.MaxUint16 && it.Qty > 0 && it.Qty <= math.MaxUint16 && it.Hits >= 0 && json.Unmarshal(it.Enchants, &obj) == nil && obj != nil
}

// Keep the product outside inventory until a confirmed database ID
// exists. Capacity is measured after any ingredient debits.
func (p *itemPlan) conjure(it PlayerInventoryItemState) error {
	if len(p.Players) == 0 || it.ID != 0 || it.Slot != "" && it.Slot != "pack" || !validSpellItem(it) || inventorySpace(p.Players[0]) < 1 || p.container != nil && p.container(it.ProtoID) {
		return ErrActionDenied
	}
	if slices.ContainsFunc(p.Moves, func(m ItemMove) bool { return m.Kind == ConjureItem }) {
		return ErrActionDenied
	}
	it.Slot = "pack"
	it.Enchants = slices.Clone(it.Enchants)
	p.move(ConjureItem, it, ItemPlace{}, packPlace(p.Players[0].Entity.CharacterID), it.Qty)
	return nil
}

func (p *itemPlan) spellRoot(index int, id int64) (*PlayerInventoryItemState, error) {
	if index < 0 || index >= len(p.Players) || id <= 0 || slices.ContainsFunc(p.Moves, func(m ItemMove) bool { return m.Item.ID == id }) {
		return nil, ErrActionDenied
	}
	v := &p.Players[index]
	it := v.direct(id)
	if it == nil || p.container != nil && p.container(it.ProtoID) || slices.ContainsFunc(v.Contents, func(c ContainedItem) bool { return c.RootID == id }) {
		return nil, ErrActionDenied
	}
	return it, nil
}

func (p *itemPlan) modify(index int, next PlayerInventoryItemState) error {
	old, err := p.spellRoot(index, next.ID)
	if err != nil || !validSpellItem(next) || next.Slot != old.Slot || next.ProtoID != old.ProtoID || next.Qty != old.Qty {
		return ErrActionDenied
	}
	next.Enchants = slices.Clone(next.Enchants)
	*old = next
	loc := directPlace(p.Players[index].Entity.CharacterID, next)
	p.move(ModifyItem, next, loc, loc, next.Qty)
	return nil
}

func (p *itemPlan) expend(index int, id int64, amount int32) error {
	it, err := p.spellRoot(index, id)
	if err != nil || amount <= 0 || amount > it.Qty {
		return ErrActionDenied
	}
	v := &p.Players[index]
	p.move(ExpendItem, *it, directPlace(v.Entity.CharacterID, *it), ItemPlace{}, amount)
	if it.Qty == amount {
		_, err = v.extractRoot(id)
		return err
	}
	it.Qty -= amount
	return nil
}
