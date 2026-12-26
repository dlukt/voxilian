package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"reflect"
	"testing"
)

func inventoryFixture(t *testing.T) (*Engine, EntityID, EntityID) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, Container: func(proto int32) bool { return proto == 6 || proto == 8 || proto == 12 }, Equipment: testEquipment})
	b := basketBoot()
	b.Position.X = 31
	b.Durable.Items = append(b.Durable.Items, gearItem(1, "hand"), gearItem(3, "pack"), reagentStack(99, 5, 50))
	snap, err := e.AddPlayerEntityWithRecovery(b)
	if err != nil {
		t.Fatal(err)
	}
	other := fighter(t, e, 3, world.Vec3{X: 33}, 20, PlayerDurableState{})
	return e, snap.ID, other
}
func TestItemActionProposals(t *testing.T) {
	e, id, other := inventoryFixture(t)
	before, _ := e.PlayerView(id)
	for _, tc := range []struct {
		kind            ItemActionKind
		item, container int64
		qty             uint16
		ok              bool
		direct, inside  int
	}{
		{PutItem, 12, 6, 0, true, 4, 4},
		{PutItem, 8, 6, 0, false, 0, 0},
		{PutItem, 8, 8, 0, false, 0, 0},
		{PutItem, 1, 3, 0, false, 0, 0},
		{PutItem, 6, 12, 0, false, 0, 0},
		{UnpackItem, 4, 8, 0, false, 0, 0},
		{UnpackItem, 4, 6, 0, true, 6, 2},
		{UnpackItem, 6, 8, 0, true, 6, 2},
		{GiveItem, 99, 0, 5, true, 5, 3},
		{GiveItem, 99, 0, 51, false, 0, 0},
		{GiveItem, 8, 0, 1, true, 4, 1},
		{GiveItem, 99, 0, 0, false, 0, 0},
		{DropItem, 8, 0, 0, true, 4, 1},
		{EquipItem, 1, 0, 0, true, 5, 3},
		{EquipItem, 3, 0, 0, true, 5, 3},
		{EquipItem, 99, 0, 0, false, 0, 0},
	} {
		r := ItemAction{Kind: tc.kind, Actor: id, Item: tc.item, Container: tc.container, Qty: tc.qty}
		if tc.kind == GiveItem {
			r.Target = other
			if _, err := e.planItemAction(r); err == nil {
				t.Fatal("gift without consent")
			}
			if err := e.SetGifts(other, true); err != nil {
				t.Fatal(err)
			}
		}
		p, err := e.planItemAction(r)
		if (err == nil) != tc.ok {
			t.Fatal(tc, p, err)
		}
		if err == nil {
			v := p.Players[0]
			if len(v.Durable.Items) != tc.direct || len(v.Contents) != tc.inside || len(p.Moves) != 1 || ValidateInventory(v.Durable.Items, v.Contents) != nil {
				t.Fatal(tc, p)
			}
			if tc.kind == GiveItem && tc.item == 8 && len(p.Players[1].Contents) != 2 {
				t.Fatal("gift lost children")
			}
			if tc.kind == DropItem && (len(p.drops) != 1 || len(p.drops[0].Contents) != 2 || p.drops[0].Item.Slot != "") {
				t.Fatal("drop lost children")
			}
		}
		if tc.kind == GiveItem {
			_ = e.SetGifts(other, false)
		}
		after, _ := e.PlayerView(id)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("proposal leaked %+v", tc)
		}
	}
}

func TestPickupPKReachAndSight(t *testing.T) {
	for _, tc := range []struct {
		victim   CharacterID
		until    int64
		flags    int32
		dist     float64
		wall, ok bool
	}{
		{3, 101, 0, 1, false, false}, {2, 101, 0, 2, false, true}, {3, 100, 0, 2, false, true}, {3, 101, FlagPKEnabled, 1, false, true},
		{0, 0, 0, 2.1, false, false}, {0, 0, 0, 2, true, false},
	} {
		e, id, _ := inventoryFixture(t)
		a, _ := e.registry.lookup(id)
		a.durable.Flags |= tc.flags
		e.collision = &fakeCollision{solid: func(p world.Vec3) bool { return tc.wall && p.X >= 32 }}
		o := GroundObject{ID: 40, Kind: KindGroundItem, Position: world.Vec3{X: 31 + tc.dist}, Item: gearItem(40, ""), Victim: tc.victim, ProtectedUntil: tc.until}
		if err := e.InstallGround([]GroundObject{o}); err != nil {
			t.Fatal(err)
		}
		p, err := e.planItemAction(ItemAction{Kind: PickupItem, Actor: id, Ground: 3})
		if (err == nil) != tc.ok || err == nil && len(p.Players[0].Durable.Items) != 6 {
			t.Fatal(tc, p, err)
		}
	}
}

func TestEquipSwapAndGiveReach(t *testing.T) {
	e, id, other := inventoryFixture(t)
	a, _ := e.registry.lookup(id)
	next := gearItem(1, "pack")
	next.ID = 70
	a.durable.Items = append(a.durable.Items, next)
	p, err := e.planItemAction(ItemAction{Kind: EquipItem, Actor: id, Item: 70})
	if err != nil || len(p.Moves) != 2 || p.Players[0].direct(70).Slot != "hand" || p.Players[0].direct(1).Slot != "pack" {
		t.Fatal(p, err)
	}
	if err = e.SetGifts(other, true); err != nil {
		t.Fatal(err)
	}
	if err = e.SetPosition(other, world.Vec3{X: 33.01}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.planItemAction(ItemAction{Kind: GiveItem, Actor: id, Item: 1, Qty: 1, Target: other}); err == nil {
		t.Fatal("out of reach")
	}
	if err = e.SetGifts(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err = e.planItemAction(ItemAction{Kind: GiveItem, Actor: id, Item: 1, Qty: 1, Target: id}); err == nil {
		t.Fatal("self gift")
	}
}
