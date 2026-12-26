package sim

import (
	"fmt"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func madeItem(id, until int64, slot string) PlayerInventoryItemState {
	it := gearItem(id, slot)
	it.ProtoID = 1
	it.Enchants = []byte(fmt.Sprintf(`{"made_until":%d,"hit":8}`, until))
	return it
}

func TestTemporaryWeaponDeadline(t *testing.T) {
	for _, offline := range []bool{false, true} {
		now := int64(100)
		if offline {
			now = 101
		}
		var admitted []Transfer
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: testEquipment, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, AutomaticTransfers: func(tr Transfer) bool { admitted = append(admitted, tr); return len(admitted) > 1 }})
		a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{madeItem(1, 101, "hand"), madeItem(2, 101, "pack"), madeItem(3, 105, "pack"), gearItem(4, "pack")}})
		p, _ := e.registry.lookup(a)
		if !offline {
			e.Step()
			if l, err := e.loadout(p); err != nil || !l.armed || len(admitted) != 0 {
				t.Fatal(l, err, admitted)
			}
			now = 101
		}
		if l, err := e.loadout(p); err != nil || l.armed {
			t.Fatal("armed past deadline", l, err)
		}
		e.Step()
		if len(admitted) != 1 || p.change != nil || len(p.durable.Items) != 4 {
			t.Fatal(admitted, p.change)
		}
		e.Step()
		if len(admitted) != 2 || p.change == nil || len(p.durable.Items) != 4 {
			t.Fatal(admitted, p.change)
		}
		for _, tr := range admitted {
			if len(tr.Moves) != 2 || tr.Moves[0].Kind != ExpendItem || tr.Moves[0].Item.ID != 1 || tr.Moves[1].Item.ID != 2 {
				t.Fatal(tr.Moves)
			}
		}
		if err := e.FinishTransfer(TransferReceipt{ID: admitted[1].ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		e.Step()
		if len(admitted) != 2 || len(p.durable.Items) != 2 {
			t.Fatal(admitted, p.durable)
		}
		now = 105
		e.Step()
		if len(admitted) != 3 || len(admitted[2].Moves) != 1 || admitted[2].Moves[0].Item.ID != 3 {
			t.Fatal(admitted)
		}
	}
}
func TestTemporaryWeaponPossession(t *testing.T) {
	e, a, b := inventoryFixture(t)
	p, _ := e.registry.lookup(a)
	p.durable.Items = append(p.durable.Items, madeItem(42, 102, "pack"))
	for _, kind := range []ItemActionKind{DropItem, PutItem} {
		if _, err := e.BeginItemAction(ItemAction{Actor: a, Kind: kind, Item: 42, Container: 8}); err == nil {
			t.Fatal(kind)
		}
	}
	tr, err := e.BeginItemAction(ItemAction{Actor: a, Kind: EquipItem, Item: 42})
	if err != nil || e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted) != nil {
		t.Fatal(err)
	}
	if l, err := e.loadout(p); err != nil || l.weaponItem.ID != 42 {
		t.Fatal(l, err)
	}
	if err = e.SetGifts(b, true); err != nil {
		t.Fatal(err)
	}
	tr, err = e.BeginItemAction(ItemAction{Actor: a, Kind: GiveItem, Target: b, Item: 42, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.deathRuntime.NowSeconds = func() int64 { return 102 }
	if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	v, _ := e.PlayerView(b)
	if it := v.direct(42); it == nil || it.madeUntil() != 102 || it.Slot != "pack" {
		t.Fatal(it)
	}
	if _, err = e.BeginItemAction(ItemAction{Actor: b, Kind: EquipItem, Item: 42}); err == nil {
		t.Fatal("expired toggle")
	}
	if _, err = e.ApplyTrade(TradeRequest{Action: OpenTrade, Actor: b, Target: a, Items: []int64{42}}); err == nil {
		t.Fatal("expired trade")
	}
	e, a = market(t)
	p, _ = e.registry.lookup(a)
	p.durable.Items = append(p.durable.Items, madeItem(42, 102, "pack"))
	if _, err = e.Quote(ServiceRequest{Kind: VaultStore, Actor: a, NPC: 3, Item: 42}); err == nil {
		t.Fatal("temporary vault")
	}
}

func TestTemporaryWeaponTradeAndDeath(t *testing.T) {
	e, a, b, events := tradePair(t)
	p, _ := e.registry.lookup(a)
	p.durable.Items = append(p.durable.Items, madeItem(42, 102, "pack"))
	tradeUpdate(t, e, TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: []int64{42}})
	e.deathRuntime.NowSeconds = func() int64 { return 102 }
	e.Step()
	if len(*events) != 2 || (*events)[1].Stage != TradeCanceled {
		t.Fatal(*events)
	}
	e, a, _ = spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}}, feignProfile())
	p, _ = e.registry.lookup(a)
	p.durable.Items = []PlayerInventoryItemState{madeItem(1, 102, "hand")}
	if input := e.lethalInput(p, DeathKillerIdentity{}); len(input.Items) != 1 || input.Items[0].DropOnDeath {
		t.Fatal(input.Items)
	}
	if err := e.feign(p, &pendingCast{spell: feignProfile(), power: 30}); err != nil || e.channel(a) == nil {
		t.Fatal(err)
	}
}
