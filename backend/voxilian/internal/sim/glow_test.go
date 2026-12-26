package sim

import (
	"encoding/json"
	"testing"
)

func TestWeaponGlowAdmissionAndDeadline(t *testing.T) {
	var tr Transfer
	now := int64(100)
	rolls := &scriptRNG{vals: []uint64{17, 0, 3, 0}}
	s := equipmentSpell("glow", 153)
	e, p, _ := gearFixture(t, EngineDeps{RNG: rolls, AutomaticTransfers: func(r Transfer) bool { tr = r; return true }, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}}, s)
	p.durable.Items[0].Enchants = []byte(`{"glow":{"until":99,"power":45},"bonus":"old","hit":3}`)
	payEquipment(t, e, p, 1, s.ID)
	if len(tr.Moves) != 1 || e.personalLight(p) != 0 || rolls.at != 3 {
		t.Fatal(tr.Moves, e.personalLight(p), rolls.at)
	}
	var data struct {
		Glow struct {
			Until int64
			Power int
		}
		Bonus string
		Hit   int
	}
	if err := json.Unmarshal(tr.Moves[0].Item.Enchants, &data); err != nil || data.Glow.Until != 100+18*3600 || data.Glow.Power != 34 || data.Hit != 3 || data.Bonus != "old" {
		t.Fatal(data, err)
	}
	if err := e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if got := e.perceive(p).Light(); got != neutralLight+34 {
		t.Fatal(got)
	}
	steps(t, e, 40)
	if _, err := e.BeginCastItem(p.id, 1, 153); err == nil {
		t.Fatal("weaker replacement accepted")
	}
	p.conditions = map[string]*timedSpell{"night_vision": {amount: 50, duration: 100}}
	if e.personalLight(p) != 50 {
		t.Fatal("stacked light")
	}
	delete(p.conditions, "night_vision")
	p.durable.Items[0].Slot = "pack"
	if e.personalLight(p) != 0 {
		t.Fatal("unworn glow")
	}
	p.durable.Items[0].Slot = "hand"
	now = data.Glow.Until
	if e.personalLight(p) != 0 {
		t.Fatal("expired glow")
	}
}
func TestGlowOnlyWorkingEnchantableWeapons(t *testing.T) {
	for _, proto := range []int32{1, 2, 3, 2008, 2010, 2012, 2013} {
		e, p, _ := gearFixture(t, EngineDeps{AutomaticTransfers: func(Transfer) bool { return false }, Equipment: func(id int32) (Equipment, bool) {
			if id > 3 {
				return testEquipment(1)
			}
			return testEquipment(id)
		}}, equipmentSpell("glow", 153))
		p.durable.Items[0].ProtoID = proto
		p.durable.Items[0].Slot = "pack"
		if proto == 1 {
			p.durable.Items[0].Hits = 0
		}
		if _, err := e.BeginCastItem(p.id, 1, 153); err == nil {
			t.Fatal(proto)
		}
	}
}
