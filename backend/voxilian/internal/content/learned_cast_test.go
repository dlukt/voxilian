package content_test

import (
	"fmt"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func needsSpellSetup(id uint16) bool {
	switch id {
	case 31, 37, 40, 43, 49, 72, 110, 114, 134, 135, 145, 146, 147, 154, 156, 159, 168, 169:
		return true
	}
	return false
}

func TestOrdinaryLearnedSpells(t *testing.T) {
	catalog, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for id := uint16(1); id <= 181; id++ {
		s, ok := catalog.SpellProfile(id)
		if !ok || !s.Executable() || needsSpellSetup(id) {
			continue
		}
		count++
		t.Run(fmt.Sprintf("%d_%s", id, s.Effect), func(t *testing.T) {
			g := learnedGame(t, catalog, s, nil)
			switch id {
			case 77, 99, 101, 104, 141, 143:
				if err := g.e.InstallPopulation(catalog.Mobs()); err != nil {
					t.Fatal(err)
				}
			}
			a := g.add(t, 1, true)
			b := g.add(t, 2, false)
			if s.Target != "player" && s.Target != "combatant" {
				b = 0
			}
			g.cast(t, a, b, s.Target == "equipment")
			g.resolve(t, a)
		})
	}
	if count != 125 {
		t.Fatal("ordinary spell count", count)
	}
}

type spellTrial struct {
	prepare   func(*sim.PlayerRecoveryBootstrap)
	e         *sim.Engine
	s         sim.SpellProfile
	events    []sim.CombatEvent
	transfers []sim.Transfer
	changes   []sim.PlayerChange
}

func learnedGame(t testing.TB, c *content.Catalog, s sim.SpellProfile, adjust func(*sim.EngineDeps)) *spellTrial {
	t.Helper()
	g := &spellTrial{s: s}
	change := func(ch sim.PlayerChange) bool { g.changes = append(g.changes, ch); return true }
	deps := sim.EngineDeps{Clock: sim.NewSystemClock(), RNG: lootRoll(0), Collision: openGround{}, RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }),
		Spells: c.CastProfile, Equipment: c.Equipment, Food: c.Food, ItemSpell: c.ItemSpell, Container: c.Container, Commerce: c.Commerce(), PotionRecipe: c.PotionRecipe,
		CombatEvents: func(ev sim.CombatEvent) { g.events = append(g.events, ev) }, Notice: func(sim.EntityID, string) {},
		DeathRuntime:     sim.DeathRuntime{NowSeconds: func() int64 { return 1000 }, Home: world.Vec3{X: 30}},
		AutomaticChanges: change, AutomaticTransfers: func(tr sim.Transfer) bool { g.transfers = append(g.transfers, tr); return true },
	}
	deps.Progression = sim.Progression{Lookup: c.Ability, Available: c.Available}
	if s.Effect == "forget" {
		deps.Progression = sim.Progression{Lookup: c.Ability, Submit: change, NowMS: func() int64 { return 1000000 }}
	}
	if adjust != nil {
		adjust(&deps)
	}
	var err error
	g.e, err = sim.NewEngine(sim.EngineConfig{TickHz: 20}, deps)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func trialItem(id int64, proto, qty int32) sim.PlayerInventoryItemState {
	return sim.PlayerInventoryItemState{ID: id, ProtoID: proto, Qty: qty, Slot: "pack", Enchants: []byte("{}")}
}

func (g *spellTrial) add(t testing.TB, id sim.CharacterID, caster bool, extra ...sim.PlayerInventoryItemState) sim.EntityID {
	t.Helper()
	s := g.s
	v, _ := sim.NewPlayerVitals(25)
	v.HP, v.MaxHP, v.BaseMaxHP, v.Mana, v.MaxMana = 80, 100, 100, 10, 200
	d := sim.PlayerDurableState{Karma: 60, Flags: sim.FlagOutlaw, Advancement: []byte(`{"mana_nodes":{"1":6}}`), Spells: []sim.PlayerAbilityState{{ID: 2, Ability: 80}}}
	offset := int64(id) * 100
	mace := trialItem(offset+1, 1, 1)
	mace.Hits, mace.Slot = 130, "hand"
	name := "Witness"
	if caster {
		name = fmt.Sprintf("Caster%d", id)
		d.Spells[0].ID = int32(s.ID)
		v.Mana = 200
		if s.School == 2 {
			d.Karma = -60
		}
		if s.Target == "equipment" || s.Effect == "swap" {
			d.Items = append(d.Items, mace)
		}
		if s.School == 6 {
			d.Items = append(d.Items, trialItem(offset+2, 3052, 1))
		}
		for i, cost := range s.Reagents {
			d.Items = append(d.Items, trialItem(offset+10+int64(i), cost.ProtoID, cost.Qty))
		}
	} else {
		d.Flags |= sim.FlagMurderer
		d.Items = []sim.PlayerInventoryItemState{mace}
	}
	d.Items = append(d.Items, extra...)
	boot := sim.PlayerRecoveryBootstrap{Name: name, CharacterID: id, Position: world.Vec3{X: float64(id - 1)}, Vitals: v, Combat: sim.CombatAttributes{Might: 30, Aim: 25, Agility: 20, Intellect: 30}, RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveMysticism: 25, EffectiveStamina: 25, RestRecoveryMultiplier: 1}, Durable: d}
	if g.prepare != nil {
		g.prepare(&boot)
	}
	p, err := g.e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func (g *spellTrial) cast(t testing.TB, a, b sim.EntityID, equipment bool) {
	t.Helper()
	var plan sim.CastPlan
	var err error
	before, err := g.e.PlayerView(a)
	if err != nil {
		t.Fatal(err)
	}
	if equipment {
		plan, err = g.e.BeginCastItem(a, before.Durable.Items[0].ID, g.s.ID)
	} else {
		plan, err = g.e.BeginCast(a, b, g.s.ID)
	}
	if err != nil || !plan.Roll.Success {
		t.Fatal("admission", g.s, err, plan.Roll)
	}
	if len(plan.Change.Debits) != len(g.s.Reagents) || plan.Change.After.Status.Vitals.Mana != before.Status.Vitals.Mana-plan.Payment.ManaCharge {
		t.Fatal("payment", plan)
	}
	for _, d := range plan.Change.Debits {
		if d.Before != d.Amount {
			t.Fatal("partial ingredient", d)
		}
	}
	if _, err = g.e.FinishPlayerChange(plan.Change.Token, sim.ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if g.s.Effect == "distill" {
		return
	} // The private answer replaces the normal cast timer.
	for range plan.TranceTicks {
		g.e.Step()
	}
}

func (g *spellTrial) resolve(t testing.TB, a sim.EntityID) {
	t.Helper()
	for _, ch := range g.changes {
		if _, err := g.e.FinishPlayerChange(ch.Token, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
	}
	for _, tr := range g.transfers {
		receipt := sim.TransferReceipt{ID: tr.ID, GroundRevisions: map[int64]int64{}}
		for _, m := range tr.Moves {
			if m.CreatesInstance() {
				receipt.Created = append(receipt.Created, int64(5000+len(receipt.Created)))
			}
			if m.Kind == sim.DropItem {
				receipt.GroundRevisions[m.Item.ID] = 1
			}
		}
		if err := g.e.FinishTransfer(receipt, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
	}
	var started, resolved bool
	for _, ev := range g.events {
		if ev.Source != a || ev.Spell != g.s.ID {
			continue
		}
		switch ev.Effect {
		case sim.EffectCastStarted:
			started = true
		case sim.EffectInterrupted, sim.EffectCastFailed:
			t.Fatal("failed", ev)
		case sim.EffectHeal, sim.EffectHit, sim.EffectCastResolved:
			resolved = true
		}
	}
	if !started || !resolved {
		t.Fatal("no release", g.events)
	}
}
