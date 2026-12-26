package gateway

import (
	"cmp"
	"errors"
	"slices"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

// ShopCatalog is shared by the entry baseline and subsequent AOI changes.
// Rows are frozen at world load. Wire vendor handles are always local.
type ShopCatalog struct {
	rows map[uint16][]proto.ShopListingEntry
}

func NewShopCatalog(profiles []sim.MobProfile) (*ShopCatalog, error) {
	c := &ShopCatalog{rows: make(map[uint16][]proto.ShopListingEntry)}
	seen := make(map[uint16]bool)
	for _, m := range profiles {
		if seen[m.ID] || m.Validate() != nil {
			return nil, sim.ErrMobProfile
		}
		seen[m.ID] = true
		var rows []proto.ShopListingEntry
		switch m.Role {
		case "vendor":
			for _, l := range m.Listings {
				rows = append(rows, proto.ShopListingEntry{Listing: l.ID, Qty: l.Qty, Price: l.Price})
			}
		case "trainer":
			for _, ref := range m.Lessons {
				rows = append(rows, proto.ShopListingEntry{Listing: ref.Listing(), Qty: 1})
			}
		default:
			continue
		}
		if len(rows) > proto.MaxArrayCount {
			return nil, sim.ErrMobProfile
		}
		slices.SortFunc(rows, func(a, b proto.ShopListingEntry) int { return cmp.Compare(a.Listing, b.Listing) })
		for i, l := range rows {
			if l.Listing == 0 || i > 0 && rows[i-1].Listing == l.Listing {
				return nil, sim.ErrMobProfile
			}
		}
		if len(rows) > 0 {
			c.rows[m.ID] = rows
		}
	}
	return c, nil
}

func (c *ShopCatalog) List(handle NetEntityID, kind uint8, id uint16) (proto.ShopList, bool) {
	if c == nil || kind != sim.KindNPC || handle == 0 || len(c.rows[id]) == 0 {
		return proto.ShopList{}, false
	}
	return proto.ShopList{Vendor: uint32(handle), Listings: slices.Clone(c.rows[id])}, true
}

func (r *FanoutRuntime) InstallShops(shops *ShopCatalog) error {
	if shops == nil || !r.shops.CompareAndSwap(nil, shops) {
		return errors.New("gateway: invalid or already installed shops")
	}
	return nil
}

// Send 220 only after this recipient has the vendor's entity handle.
func (r *FanoutRuntime) emitShop(sid session.ID, p EntityPresentation, h NetEntityID) error {
	msg, ok := r.shops.Load().List(h, p.Kind, p.Proto)
	if !ok {
		return nil
	}
	return r.privateFrame(sid, proto.OpcodeShopList, msg.Encode)
}
