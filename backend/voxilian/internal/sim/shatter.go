package sim

import (
	"cmp"
	"encoding/json"
	"math/bits"
	"slices"
)

// These comparison values are never a quote or a settlement amount.
func (c Commerce) prizeValue(it PlayerInventoryItemState) int64 {
	prod, ok := c.Product(it.ProtoID)
	if !ok || it.Qty < 1 {
		return 0
	}
	unit := int64(prod.UnitPrice)
	if prod.Currency {
		return int64(it.Qty)
	}
	if prod.Hits > 0 {
		var bonus bonuses
		if json.Unmarshal(it.Enchants, &bonus) != nil {
			return 0
		}
		maximum := prod.Hits
		if bonus.MaxHits > 0 {
			maximum = min(maximum, bonus.MaxHits)
		}
		// Divide the exact product even for the largest int32 prototype.
		hi, lo := bits.Mul64(100, uint64(maximum)*uint64(min(prod.Hits, max(0, it.Hits))))
		percent, _ := bits.Div64(hi, lo, uint64(prod.Hits)*uint64(prod.Hits))
		unit = min(unit, max(10, unit*int64(percent)/100))
	}
	return unit * int64(it.Qty)
}

func (e *Engine) prizeAllowed(it PlayerInventoryItemState, swap bool) bool {
	if !e.canHandOff(it) || e.resistantGear(it) || e.container != nil && e.container(it.ProtoID) || e.deathRuntime.KeepItem != nil && e.deathRuntime.KeepItem(it.ProtoID) {
		return false
	}
	switch it.ProtoID {
	case 2406, 2501:
		return false
	case 2311, 2312, 2313, 2314:
		return swap
	}
	return !swap || it.ProtoID < 7001 || it.ProtoID > 7007
}

// Sample with replacement. Shatter skips protected draws. Swap tests
// protection on the winners, without a second selection.
func (e *Engine) drawPrize(v PlayerView, count int, swap bool) (PlayerInventoryItemState, bool) {
	items := slices.Clone(v.Durable.Items)
	if len(items) == 0 {
		return PlayerInventoryItemState{}, false
	}
	slices.SortFunc(items, func(a, b PlayerInventoryItemState) int { return cmp.Compare(a.ID, b.ID) })
	var winner PlayerInventoryItemState
	var best int64
	for range count {
		n, _ := rollBounded(e.rng, 0, len(items)-1)
		it := items[n]
		if !swap && !e.prizeAllowed(it, false) {
			continue
		}
		if value := e.commerce.prizeValue(it); value > best {
			winner, best = it, value
		}
	}
	return winner, best > 0
}

func (e *Engine) shatter(plan *itemPlan, power int) error {
	extra, _ := rollBounded(e.rng, 0, power/33)
	it, ok := e.drawPrize(plan.Players[1], 1+extra, false)
	if !ok {
		return ErrActionDenied
	}
	qty := int32(1)
	if it.Qty > 1 {
		m := min(70, max(20, power-29))
		pct, _ := rollBounded(e.rng, m/2, m+30)
		qty = int32(max(1, int64(it.Qty)*int64(pct)/100))
	}
	return plan.expend(1, it.ID, qty)
}
