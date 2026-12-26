package sim

import (
	"fmt"
	"testing"
)

func TestWeaponCurseBindsOnlyWhileWorn(t *testing.T) {
	var tr Transfer
	now := int64(100)
	e, p, b := gearFixture(t, EngineDeps{RNG: &scriptRNG{vals: []uint64{0, 1, 0}}, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}, equipmentSpell("curse_weapon", 85))
	other := gearItem(1, "pack")
	other.ID = 8
	p.durable.Items = append(p.durable.Items, other)
	baseline, _ := e.loadout(p)
	payEquipment(t, e, p, 1, 85)
	if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	// Power 42 rolls strength 3 and a ten hour plus one second duration.
	l, err := e.loadout(p)
	if err != nil || l.hitMod != baseline.hitMod-100 || l.damageBonus != baseline.damageBonus-2 {
		t.Fatal(l, err)
	}
	if err = e.SetGifts(b, true); err != nil {
		t.Fatal(err)
	}
	for _, r := range []ItemAction{{Actor: p.id, Kind: EquipItem, Item: 1}, {Actor: p.id, Kind: EquipItem, Item: 8}, {Actor: p.id, Kind: GiveItem, Item: 1, Qty: 1, Target: b}, {Actor: p.id, Kind: DropItem, Item: 1}} {
		if _, err = e.BeginItemAction(r); err == nil {
			t.Fatal("moved cursed item", r)
		}
	}
	if _, err = e.ApplyTrade(TradeRequest{Actor: p.id, Target: b, Action: OpenTrade, Items: []int64{1}}); err == nil {
		t.Fatal("trade")
	}
	if e.keepOnDeath(p.durable.Items[0]) {
		t.Fatal("curse granted permanent keep")
	}
	tr = Transfer{}
	peer, _ := e.registry.lookup(b)
	e.disarmPlayer(peer, p, 100, 0)
	if tr.ID != 0 || p.change != nil {
		t.Fatal("disarmed cursed weapon")
	}
	now += 36001
	if l, err = e.loadout(p); err != nil || l.hitMod != baseline.hitMod || l.damageBonus != baseline.damageBonus {
		t.Fatal(l, err)
	}
	if _, err = e.BeginItemAction(ItemAction{Actor: p.id, Kind: EquipItem, Item: 8}); err != nil {
		t.Fatal(err)
	}
}
func TestWeaponCurseStrengths(t *testing.T) {
	for strength, want := range [][2]int{{100, 0}, {0, 2}, {200, 0}, {100, 2}, {0, 4}, {200, 2}, {100, 4}, {300, 0}, {200, 4}, {0, 6}} {
		e, p, _ := gearFixture(t, EngineDeps{})
		baseline, _ := e.loadout(p)
		it := &p.durable.Items[0]
		it.Enchants = []byte(fmt.Sprintf(`{"curse":{"until":300,"power":%d}}`, strength))
		l, err := e.loadout(p)
		if err != nil || baseline.hitMod-l.hitMod != want[0] || baseline.damageBonus-l.damageBonus != want[1] {
			t.Fatal(strength, l, err)
		}
		it.Slot = "pack"
		if !e.canHandOff(*it) {
			t.Fatal("pack curse binds")
		}
	}
}

func TestCursedHandCannotBypassViaBankOrFeignedDeath(t *testing.T) {
	e, a := market(t)
	e.deathRuntime.NowSeconds = func() int64 { return 100 }
	p, _ := e.registry.lookup(a)
	weapon := gearItem(1, "hand")
	weapon.Enchants = []byte(`{"curse":{"until":300,"power":0}}`)
	p.durable.Items = append(p.durable.Items, weapon)
	if _, err := e.Quote(ServiceRequest{Kind: VaultStore, Actor: a, NPC: 3, Item: 1}); err == nil {
		t.Fatal("stored curse")
	}
	e.container = func(id int32) bool { return id == 3 }
	if _, err := e.BeginItemAction(ItemAction{Actor: a, Kind: PutItem, Item: 1, Container: 4}); err == nil {
		t.Fatal("put in bag")
	}
	p.durable.Items = []PlayerInventoryItemState{weapon}
	if err := e.feign(p, &pendingCast{spell: feignProfile(), power: 60}); err != nil || e.channel(a) == nil {
		t.Fatal("dropped cursed hand", err)
	}
}
