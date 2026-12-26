package sim

import (
	"encoding/json"
	"testing"
)

func equipmentSpell(key string, id uint16) SpellProfile {
	return SpellProfile{ID: id, School: 1, Level: 1, Target: "equipment", Effect: key, Mana: 4}
}
func gearFixture(t *testing.T, deps EngineDeps, profiles ...SpellProfile) (*Engine, *entity, EntityID) {
	t.Helper()
	if deps.Equipment == nil {
		deps.Equipment = func(id int32) (Equipment, bool) {
			gear, ok := testEquipment(id)
			gear.InitialHits = 200
			if id == 1 {
				gear.Attack = DamageSignature{Weapon: uint32(ResistWeaponNonMagic | ResistWeaponBludgeon)}
			}
			return gear, ok
		}
	}
	if deps.DeathRuntime.NowSeconds == nil {
		deps.DeathRuntime.NowSeconds = func() int64 { return 100 }
	}
	e, a, b := spellPair(t, deps, profiles...)
	p, _ := e.registry.lookup(a)
	p.durable.Items = []PlayerInventoryItemState{gearItem(1, "hand"), gearItem(2, "offhand"), gearItem(3, "pack")}
	return e, p, b
}
func payEquipment(t *testing.T, e *Engine, p *entity, item int64, spell uint16) CastPlan {
	t.Helper()
	cast, err := e.BeginCastItem(p.id, item, spell)
	if err != nil || !cast.Roll.Success {
		t.Fatal(err, cast)
	}
	if _, err = e.FinishPlayerChange(cast.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	return cast
}
func TestMendMaximumAndOwnership(t *testing.T) {
	var tr Transfer
	s := equipmentSpell("mend", 13)
	e, p, b := gearFixture(t, EngineDeps{AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}, s)
	for _, target := range []EntityID{0, p.id, b} {
		if _, err := e.BeginCast(p.id, target, s.ID); err == nil {
			t.Fatal("world target", target)
		}
		steps(t, e, 40)
	}
	if _, err := e.BeginCastItem(b, 1, s.ID); err == nil {
		t.Fatal("foreign target")
	}
	p.durable.Items[0].Enchants = []byte(`{"foreign":1234567890123456789,"hit":7,"max_hits":120}`)
	payEquipment(t, e, p, 1, 13)
	if len(tr.Moves) != 1 || tr.Moves[0].Kind != ModifyItem || tr.Moves[0].Item.ID != 1 || tr.Moves[0].Item.Hits != 99 || p.durable.Items[0].Hits != 10 {
		t.Fatal(tr.Moves)
	}
	if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	var attrs map[string]json.RawMessage
	if err := json.Unmarshal(p.durable.Items[0].Enchants, &attrs); err != nil || string(attrs["max_hits"]) != "99" || string(attrs["foreign"]) != "1234567890123456789" || string(attrs["hit"]) != "7" {
		t.Fatal(attrs, err)
	}
	steps(t, e, 40)
	if _, err := e.BeginCastItem(p.id, 1, 13); err == nil {
		t.Fatal("fully mended")
	}
	steps(t, e, 40)
	p.durable.Items[0].Hits = 0
	if _, err := e.BeginCastItem(p.id, 1, 13); err == nil {
		t.Fatal("broken")
	}
}
func TestMendCannotRetargetAfterPayment(t *testing.T) {
	var issued bool
	s := equipmentSpell("mend", 13)
	s.CastMS = 500
	e, p, _ := gearFixture(t, EngineDeps{AutomaticTransfers: func(r Transfer) bool { issued = true; return true }}, s)
	plan := payEquipment(t, e, p, 3, 13)
	p.durable.Items[2].ID = 999
	steps(t, e, int(plan.TranceTicks))
	if issued || p.trance != nil || p.vitals.Mana >= 20 || p.durable.Items[2].Hits != 10 {
		t.Fatal(issued, p.trance, p.durable)
	}
}

func TestMendRangedHitRatio(t *testing.T) {
	var tr Transfer
	e, p, _ := gearFixture(t, EngineDeps{Equipment: rangedEquipment, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }}, equipmentSpell("mend", 13))
	p.durable.Items = []PlayerInventoryItemState{gearItem(10, "hand"), gearItem(12, "quiver")}
	if _, err := e.BeginCastItem(p.id, 12, 13); err == nil {
		t.Fatal("mended ammo")
	}
	steps(t, e, 40)
	payEquipment(t, e, p, 10, 13)
	if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	// The worn bow supplies a -25 casting penalty. Power 17 yields a 78-hit ceiling.
	if l, err := e.loadout(p); err != nil || l.weapon.InitialHits != 78 || l.hitMod != 100 {
		t.Fatal(l, err)
	}
	p.durable.Items[0].Hits = 41
	if l, err := e.loadout(p); err != nil || l.hitMod != 52 {
		t.Fatal(l, err)
	}
}
