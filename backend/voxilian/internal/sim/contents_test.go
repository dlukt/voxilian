package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func basketBoot() PlayerRecoveryBootstrap {
	return PlayerRecoveryBootstrap{CharacterID: 2, Vitals: testVitals(), RuntimeInputs: testRuntimeInputs(), Combat: CombatAttributes{Might: 15, Aim: 10, Intellect: 10, Agility: 10}, Durable: PlayerDurableState{Advancement: []byte("{}"), Items: []PlayerInventoryItemState{gearItem(8, "pack"), gearItem(12, "pack")}},
		Contents: []ContainedItem{{RootID: 8, ParentID: 8, Item: gearItem(6, "pack")}, {RootID: 8, ParentID: 6, Item: gearItem(4, "pack")}, {RootID: 12, ParentID: 12, Item: gearItem(7, "pack")}}}
}
func TestPrivateTreeRecoveryAndDeath(t *testing.T) {
	var refresh PlayerView
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Refresh: func(v PlayerView) { refresh = v }})
	for _, f := range []func([]ContainedItem){
		func(c []ContainedItem) { c[0].ParentID = 4 },
		func(c []ContainedItem) { c[0].ParentID = 88 },
		func(c []ContainedItem) { c[1].RootID = 12 },
		func(c []ContainedItem) { c[0].Item.ID = 12 },
		func(c []ContainedItem) { c[1].Item.Qty = 65536 },
	} {
		b := basketBoot()
		f(b.Contents)
		if _, err := e.AddPlayerEntityWithRecovery(b); err == nil {
			t.Fatal("invalid contents")
		}
	}
	b := basketBoot()
	p, err := e.AddPlayerEntityWithRecovery(b)
	if err != nil || p.ID != 1 {
		t.Fatal(p, err)
	}
	b.Contents[0].Item.Enchants[0] = 'x'
	view, err := e.PlayerView(p.ID)
	if err != nil || len(view.Contents) != 3 || string(view.Contents[0].Item.Enchants) != "{}" {
		t.Fatal(view, err)
	}
	view.Contents[0].Item.Enchants[0] = 'x'
	view, err = e.PlayerView(p.ID)
	if err != nil || string(view.Contents[0].Item.Enchants) != "{}" {
		t.Fatal("caller alias")
	}
	if _, _, err = e.PlayerLoseHealth(p.ID, view.Status.Vitals.HP, false); err != nil {
		t.Fatal(err)
	}
	token := beginDeath(t, e, p.ID)
	d := view.Durable
	d.Items = d.Items[1:]
	_, _, err = e.PlayerAcceptImmediateDeathCompletion(ImmediateDeathCompletion{Token: token, Placement: world.Vec3{X: 512}, Vitals: testVitals(), Durable: d, RuntimeInputs: testRuntimeInputs()})
	if err != nil || len(refresh.Contents) != 1 || refresh.Contents[0].RootID != 12 {
		t.Fatal(refresh, err)
	}
}

func TestGroundTreeValidation(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	b := basketBoot()
	g := GroundObject{Kind: KindGroundItem, ID: 8, Item: gearItem(8, ""), Contents: b.Contents}
	if err := e.InstallGround([]GroundObject{g}); err == nil {
		t.Fatal("wrong root")
	}
	g.Contents = b.Contents[:2]
	if err := e.InstallGround([]GroundObject{g}); err != nil {
		t.Fatal(err)
	}
	b.Contents[1].Item.Enchants[0] = 'x'
	got, _ := e.GroundObject(1)
	if len(got.Contents) != 2 || string(got.Contents[1].Item.Enchants) != "{}" {
		t.Fatal(got)
	}
}
