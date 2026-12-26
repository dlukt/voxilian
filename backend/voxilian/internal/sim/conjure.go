package sim

import (
	"encoding/json"
	"math"

	"github.com/dlukt/voxilian/internal/world"
)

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

func (e *Engine) weaponReady(spiritual bool) bool {
	if e.deathRuntime.NowSeconds == nil || e.equipment == nil || e.automaticTransfers == nil {
		return false
	}
	protos := []int32{1, 2004, 2002, 2001, 2003, 2005, 2006}
	if spiritual {
		protos = []int32{2010}
	}
	for _, proto := range protos {
		gear, ok := e.equipment(proto)
		if !ok || gear.Kind != EquipWeapon || gear.Slot != "hand" || gear.InitialHits < 2 {
			return false
		}
	}
	return true
}

func weaponTemplate(draw int) int32 {
	switch {
	case draw < 20:
		return 1
	case draw < 30:
		return 2004
	case draw < 45:
		return 2002
	case draw < 60:
		return 2001
	case draw < 75:
		return 2003
	case draw < 95:
		return 2005
	default:
		return 2006
	}
}

func (e *Engine) createWeapon(a *entity, c *pendingCast) error {
	it := PlayerInventoryItemState{ProtoID: 2010, Qty: 1}
	var attr struct {
		Until int64 `json:"made_until"`
		Hit   int   `json:"hit,omitempty"`
	}
	minutes := 10 + c.power/2
	if c.spell.Effect == "create_weapon" {
		draw, err := rollBounded(e.rng, c.power/3, c.power)
		if err != nil {
			return err
		}
		it.ProtoID = weaponTemplate(draw)
		minutes = 2 * c.power
	} else {
		attr.Hit = 3 * c.power / 2
	}
	gear, ok := e.equipment(it.ProtoID)
	now := e.deathRuntime.NowSeconds()
	seconds := int64(minutes) * 60
	if !ok || now < 0 || seconds <= 0 || now > math.MaxInt64-seconds {
		return ErrActionDenied
	}
	attr.Until = now + seconds
	it.Hits = gear.InitialHits
	if it.ProtoID != 2010 {
		it.Hits = int32(int64(it.Hits) * int64(c.power+100) / 200)
	}
	it.Enchants, _ = json.Marshal(attr)
	return e.issueProduct(a, c, it)
}
