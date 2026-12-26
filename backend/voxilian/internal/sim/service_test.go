package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func testCommerce() Commerce {
	return Commerce{Coins: 2, Product: func(id int32) (Product, bool) {
		return Product{Hits: 15, Version: 2, Bulk: 3, Currency: id == 2}, id > 0 && id < 50
	}}
}
func market(t *testing.T) (*Engine, EntityID) {
	t.Helper()
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Commerce: testCommerce(), Progression: testTraining(func(PlayerChange) bool { return false })})
	bank, vendor, other, trainer := creature(1, 3), creature(2, 2), creature(3, 3), creature(4, 2)
	bank.Role, bank.Version, bank.Bank, bank.Vault, bank.Flags = "banker", 4, "mainland", "mainland", MobLawful
	other.Role, other.Version, other.Bank, other.Vault = "banker", 8, "island", "island"
	vendor.Role, vendor.Version, vendor.Flags = "vendor", 5, MobLawful
	vendor.Listings = []ShopListing{{ID: 7, Item: 3, Qty: 5, Price: 100}, {ID: 8, Item: 4, Qty: 1, Price: math.MaxUint32}}
	trainer.Role, trainer.Version, trainer.Flags, trainer.Lessons = "trainer", 1, MobLawful, []AbilityRef{{ID: 421}}
	if err := e.InstallPopulation([]MobProfile{bank, vendor, other, trainer}); err != nil {
		t.Fatal(err)
	}
	vendor.Listings[0].Price = 1
	id := fighter(t, e, 7, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{reagentStack(8, 2, 500), reagentStack(7, 2, 50), reagentStack(4, 3, 7)}})
	return e, id
}

func TestServiceQuoteAndCoinOrder(t *testing.T) {
	e, id := market(t)
	r := ServiceRequest{Kind: Purchase, Actor: id, NPC: 2, Listing: 7, Qty: 5}
	q, err := e.Quote(r)
	if err != nil || q.Proto != 3 || q.Cost != 500 || q.Qty != 25 || q.Service != 2 || q.Owner != 7 || q.Version != 5 || q.Hits != 15 || q.ProductVersion != 2 {
		t.Fatal(q, err)
	}
	v, _ := e.PlayerView(id)
	d, err := q.Payment(v)
	if err != nil || len(d) != 2 || d[0].ItemID != 7 || d[0].Amount != 50 || d[1].ItemID != 8 || d[1].Amount != 450 || v.direct(8).Qty != 500 {
		t.Fatal(d, err)
	}
	r.Listing, r.Qty = 8, math.MaxUint16
	q, err = e.Quote(r)
	if err != nil || q.Cost != int64(math.MaxUint32)*math.MaxUint16 {
		t.Fatal(q, err)
	}
	if _, err = q.Payment(v); err == nil {
		t.Fatal("overspend")
	}
	r.Listing = 7
	if _, err = e.Quote(r); err == nil {
		t.Fatal("lot overflow")
	}
	for _, bad := range []ServiceRequest{
		{Kind: Purchase, Actor: id, NPC: 2, Listing: 7}, {Kind: Purchase, Actor: id, NPC: 1, Listing: 7, Qty: 1},
		{Kind: Purchase, Actor: id, NPC: 2, Listing: 10, Qty: 1}, {Kind: BankDeposit, Actor: id, NPC: 2, Qty: 1},
		{Kind: BankDeposit, Actor: id, NPC: 1}, {Kind: VaultStore, Actor: id, NPC: 1, Item: 404},
	} {
		if _, err = e.Quote(bad); err == nil {
			t.Fatal(bad)
		}
	}
	bank := ServiceRequest{Kind: BankDeposit, Actor: id, NPC: 1, Qty: 550}
	q, err = e.Quote(bank)
	if err != nil || q.Scope != "mainland" || q.Cost != 550 {
		t.Fatal(q, err)
	}
	v.direct(7).Slot = "hand"
	if _, err = q.Payment(v); err == nil {
		t.Fatal("equipped coins")
	}
	v.direct(7).Slot = "pack"
	v.Contents = []ContainedItem{{RootID: 8, ParentID: 8, Item: gearItem(11, "pack")}}
	if _, err = q.Payment(v); err == nil {
		t.Fatal("occupied coins")
	}
	for _, tc := range []struct {
		npc   EntityID
		fee   int64
		scope string
	}{{1, 21, "mainland"}, {3, 42, "island"}} {
		q, err = e.Quote(ServiceRequest{Kind: VaultStore, Actor: id, NPC: tc.npc, Item: 4})
		if err != nil || q.Cost != tc.fee || q.Scope != tc.scope {
			t.Fatal(q, err)
		}
	}
}

func TestServiceVisibilityAndLaw(t *testing.T) {
	e, id := market(t)
	req := ServiceRequest{Kind: BankBalance, Actor: id, NPC: 1}
	p, _ := e.registry.lookup(id)
	p.durable.Flags |= FlagMurderer
	if _, err := e.Quote(req); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if _, err := e.BeginLesson(Lesson{id, 4, 0x8000 + 421, 1}); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	req.NPC = 3
	if _, err := e.Quote(req); err != nil {
		t.Fatal(err)
	}
	req.NPC = 1
	p.durable.Flags = FlagOutlaw
	if _, err := e.Quote(req); err != nil {
		t.Fatal(err)
	}
	e.collision = &fakeCollision{solid: func(p world.Vec3) bool { return p.X > 1 && p.X < 2 }}
	if _, err := e.Quote(req); err == nil {
		t.Fatal("through wall")
	}
	e.collision = openCollision{}
	if err := e.SetPosition(1, world.Vec3{X: 3.01}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Quote(req); err == nil {
		t.Fatal("out of range")
	}
}
