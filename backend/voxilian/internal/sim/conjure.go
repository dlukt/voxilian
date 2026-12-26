package sim

import "github.com/dlukt/voxilian/internal/world"

type islandRegion interface{ IslandAt(world.Vec3) bool }

func (e *Engine) foodReady() bool {
	if e.food == nil || e.automaticTransfers == nil {
		return false
	}
	for _, proto := range [...]int32{3, 3001, 3009, 3005, 3002, 3008, 3003} {
		if _, ok := e.food(proto); !ok {
			return false
		}
	}
	return true
}
func foodTemplate(draw, bonus int) int32 {
	switch {
	case draw < 30:
		return 3
	case draw < 40:
		return 3001
	case draw < 60:
		return 3009
	case draw < 70:
		return 3005
	case draw < 80:
		return 3002
	case draw >= 95 && bonus == 1:
		return 3003
	default:
		return 3008
	}
}

func (e *Engine) createFood(a *entity, c *pendingCast) error {
	draw, err := rollBounded(e.rng, c.power/2, c.power)
	if err != nil {
		return err
	}
	bonus := 0
	if draw >= 95 {
		bonus, err = rollBounded(e.rng, 1, 3)
		if err != nil {
			return err
		}
	}
	it := PlayerInventoryItemState{ProtoID: foodTemplate(draw, bonus), Qty: 1, Enchants: []byte("{}")}
	if island, ok := e.collision.(islandRegion); it.ProtoID == 3009 && ok && island.IslandAt(a.position) {
		it.Qty = 5
	}
	return e.issueProduct(a, c, it)
}
func (e *Engine) issueProduct(a *entity, c *pendingCast, it PlayerInventoryItemState) error {
	plan := e.spellItems(a, a)
	if err := plan.conjure(it); err != nil {
		return err
	}
	return e.beginSpellTransfer(a, c, plan)
}
