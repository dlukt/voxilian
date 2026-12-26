package gateway

import (
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"testing"
)

func TestVendorPurchaseWebSocketPG(t *testing.T) {
	g := newPairGameWithMarket(t, true)
	for _, r := range []*wsRecorder{g.attacker, g.victim} {
		eventually(t, "shop", func() bool { return r.count(220) >= 1 })
		_, d, _ := proto.DecodeFrame(r.of(220)[0].raw)
		shop, err := proto.DecodeShopList(d)
		if err != nil || shop.Vendor != entityHandle(t, r, 30004) || len(shop.Listings) != 1 || shop.Listings[0] != (proto.ShopListingEntry{Listing: 7, Price: 25, Qty: 3}) {
			t.Fatal(shop, err)
		}
	}
	vendor := entityHandle(t, g.attacker, 30004)
	buy := proto.Buy{Vendor: vendor, Listing: 7, Qty: 2}
	sendIntent(t, g.left, 114, 1, buy.Encode)
	eventually(t, "purchase", func() bool { return g.attacker.count(211) == 2 })
	after := lastItems(t, g.attacker)
	if after[3].Item == 0 || after[3].Qty != 6 || after[3].Slot != "pack" || after[2].Qty != 450 {
		t.Fatal(after)
	}
	for i, b := range []proto.Buy{
		{Vendor: vendor, Listing: 7, Qty: 19},
		{Vendor: vendor, Listing: 7, Qty: 65535},
		{Vendor: vendor, Listing: 8, Qty: 1},
		{Vendor: entityHandle(t, g.attacker, 30001), Listing: 7, Qty: 1},
	} {
		sendIntent(t, g.left, 114, uint32(i+2), b.Encode)
		expectDenial(t, g.attacker, i+1, proto.ErrorCodeActionDenied)
	}
	buy.Vendor = after[3].Item
	sendIntent(t, g.left, 114, 6, buy.Encode)
	expectDenial(t, g.attacker, 5, proto.ErrorCodeInvalidHandle)
	if g.attacker.count(211) != 2 || g.victim.count(211) != 1 {
		t.Fatal("unconfirmed or leaked inventory")
	}
	v, err := g.st.LoadPlayerBootstrapRecovery(t.Context(), g.a)
	if err != nil || len(v.Items) != 5 || v.Items[1].Qty != 450 || v.Items[4].ProtoID != 3 || v.Items[4].Qty != 6 {
		t.Fatal(v, err)
	}
}

func TestShopRosters(t *testing.T) {
	profiles := []sim.MobProfile{
		{ID: 3, Role: "trainer", Level: 1, Difficulty: 1, Lessons: []sim.AbilityRef{{ID: 421}, {ID: 8, Spell: true}}},
		{ID: 4, Role: "vendor", Level: 1, Difficulty: 1, Listings: []sim.ShopListing{{ID: 3, Item: 2, Price: 99, Qty: 5}}},
	}
	shops, err := NewShopCatalog(profiles)
	if err != nil {
		t.Fatal(err)
	}
	profiles[1].Listings[0].Price = 1
	trainer, ok := shops.List(10, sim.KindNPC, 3)
	if !ok || len(trainer.Listings) != 2 || trainer.Listings[0] != (proto.ShopListingEntry{Listing: 8, Qty: 1}) || trainer.Listings[1].Listing != 32768+421 {
		t.Fatal(trainer)
	}
	vendor, ok := shops.List(11, sim.KindNPC, 4)
	if !ok || vendor.Listings[0].Price != 99 {
		t.Fatal(vendor)
	}
	vendor.Listings[0].Price = 2
	if v, _ := shops.List(11, sim.KindNPC, 4); v.Listings[0].Price != 99 {
		t.Fatal(v)
	}
	for _, kind := range []uint8{sim.KindHostile, sim.KindGroundItem, sim.KindPlayer} {
		if _, ok := shops.List(12, kind, 3); ok {
			t.Fatal(kind)
		}
	}
	if _, err := NewShopCatalog(append(profiles, profiles[0])); err == nil {
		t.Fatal("duplicate roster")
	}
}

func TestSaltwindFletcherWebSocketPG(t *testing.T) {
	g := newPairGameWithEquipment(t, false, nil, 2022)
	for _, r := range []*wsRecorder{g.attacker, g.victim} {
		eventually(t, "shipped fletcher", func() bool { return r.count(220) == 1 })
		_, d, _ := proto.DecodeFrame(r.of(220)[0].raw)
		shop, err := proto.DecodeShopList(d)
		if err != nil || shop.Vendor != entityHandle(t, r, 2022) || len(shop.Listings) != 10 || shop.Listings[5] != (proto.ShopListingEntry{Listing: 2201, Price: 200, Qty: 20}) {
			t.Fatal(shop, err)
		}
	}
	buy := proto.Buy{Vendor: entityHandle(t, g.attacker, 2022), Listing: 2201, Qty: 2}
	sendIntent(t, g.left, 114, 1, buy.Encode)
	eventually(t, "two arrow lots", func() bool { return g.attacker.count(211) == 2 })
	after := lastItems(t, g.attacker)
	if after[2201].Qty != 40 || after[2201].Item == 0 || after[2].Qty != 100 || g.victim.count(211) != 1 {
		t.Fatal(after)
	}
	v, err := g.st.LoadPlayerBootstrapRecovery(t.Context(), g.a)
	if err != nil || len(v.Items) != 5 || v.Items[1].Qty != 100 || v.Items[4].ProtoID != 2201 || v.Items[4].Qty != 40 {
		t.Fatal(v, err)
	}
}
