package sim

import "testing"

func consumablePair(t *testing.T, proto int32, s SpellProfile) (*Engine, *entity) {
	t.Helper()
	e, id, _ := spellPair(t, EngineDeps{ItemSpell: func(v int32) (SpellProfile, bool) { return s, v == proto }})
	p, _ := e.registry.lookup(id)
	p.durable.Items = []PlayerInventoryItemState{{ID: 88, ProtoID: proto, Qty: 1, Slot: "pack", Enchants: []byte("{}")}}
	p.vitals.Mana = 0
	return e, p
}

func TestPotionOriginAndStomach(t *testing.T) {
	s := restoreProfile("haste", 116)
	s.School, s.Level = 2, 4
	s.CastMS, s.Mana, s.Exertion = 10000, 70, 2000
	s.Reagents = []ReagentCost{{ProtoID: 1002, Qty: 20}}
	for _, tc := range []struct {
		raw  string
		draw uint64
		want int
	}{
		{"{}", 0, 20}, {"{}", 40, 60}, {`{"maker":7,"skill":75,"potency":77,"labelled":true}`, 99, 77},
	} {
		e, p := consumablePair(t, 4013, s)
		p.durable.Items[0].Enchants = []byte(tc.raw)
		p.vitals.Stomach = 90
		e.rng = &scriptRNG{vals: []uint64{tc.draw}}
		if _, err := e.BeginItemUse(p.id, 88, true); err == nil {
			t.Fatal("food action consumed magic")
		}
		change, err := e.BeginItemUse(p.id, 88, false)
		if err != nil || change.After.Status.Vitals.Stomach != 100 || len(change.After.Durable.Items) != 0 || len(change.Debits) != 1 || change.Debits[0].ItemID != 88 || p.vitals.Stomach != 90 || p.condition("haste", 0) != nil {
			t.Fatal(err, change)
		}
		if _, err = e.FinishPlayerChange(change.Token, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		effect := p.condition("haste", 0)
		if p.trance != nil || effect == nil || effect.power != tc.want || p.vitals.Mana != 0 || p.vitals.Vigor != 100 || p.vitals.Stomach != 100 {
			t.Fatal(tc, p.vitals, effect)
		}
	}
}

func TestPotionAbortAndEligibility(t *testing.T) {
	s := restoreProfile("haste", 116)
	e, p := consumablePair(t, 4013, s)
	p.durable.Items[0].Qty = 2
	change, err := e.BeginItemUse(p.id, 88, false)
	if err != nil || change.After.Durable.Items[0].Qty != 1 {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(change.Token, ChangeAborted); err != nil || p.durable.Items[0].Qty != 2 || p.vitals.Stomach != 0 || p.condition("haste", 0) != nil {
		t.Fatal("aborted use", err)
	}
	if _, err = e.BeginItemUse(p.id, 88, false); err != ErrCombatCooldown {
		t.Fatal("cooldown", err)
	}
	for _, which := range []string{"full", "worn", "corrupt", "trance", "base", "inactive"} {
		profile := s
		if which == "base" {
			profile.MinHP = 41
		}
		if which == "inactive" {
			profile.Effect = "truth"
		}
		e, p := consumablePair(t, 4013, profile)
		switch which {
		case "full":
			p.vitals.Stomach = 91
		case "worn":
			p.durable.Items[0].Slot = "hand"
		case "corrupt":
			p.durable.Items[0].Enchants = []byte(`{"potency":150}`)
		case "trance":
			p.trance = &pendingCast{spell: s}
		}
		if _, err = e.BeginItemUse(p.id, 88, false); err == nil || p.change != nil {
			t.Fatal("accepted", which)
		}
	}
}
func TestScrollKarmaAndPower(t *testing.T) {
	s := fieldProfile("darkness", 38)
	s.School, s.Level = 2, 1
	e, p := consumablePair(t, 4101, s)
	if _, err := e.BeginItemUse(p.id, 88, false); err == nil {
		t.Fatal("karma override")
	}
	steps(t, e, 40)
	p.durable.Karma = -10
	e.rng = &scriptRNG{vals: []uint64{30}}
	ch, err := e.BeginItemUse(p.id, 88, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(ch.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if a := e.roomAt(p, "darkness"); a == nil || a.power != 60 || p.vitals.Stomach != 0 {
		t.Fatal(a, p.vitals)
	}
}

func TestPotionRechecksAfterDebit(t *testing.T) {
	s := restoreProfile("haste", 116)
	e, p := consumablePair(t, 4013, s)
	change, err := e.BeginItemUse(p.id, 88, false)
	if err != nil {
		t.Fatal(err)
	}
	// Another effect has made the spell ineligible before completion.
	p.conditions = map[string]*timedSpell{"haste": {duration: 20, power: 5}}
	if _, err = e.FinishPlayerChange(change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if len(p.durable.Items) != 0 || p.vitals.Stomach != 11 || p.condition("haste", 0).power != 5 || p.trance != nil {
		t.Fatal("replaced effect or refunded item")
	}
}
