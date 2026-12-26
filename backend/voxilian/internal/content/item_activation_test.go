package content_test

import (
	"fmt"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Exercise the actual seed links through normal owner commands. Missing
// caster knowledge, reagents and mana are intentional for every case.
func TestSeedItemActivations(t *testing.T) {
	catalog, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	for _, span := range [][2]int32{{4001, 4028}, {4101, 4110}, {4201, 4215}} {
		for proto := span[0]; proto <= span[1]; proto++ {
			t.Run(fmt.Sprint(proto), func(t *testing.T) { exerciseSeedItem(t, catalog, proto) })
		}
	}
}

func exerciseSeedItem(t *testing.T, c *content.Catalog, id int32) {
	t.Helper()
	var events []sim.CombatEvent
	var changes []sim.PlayerChange
	var transfers []sim.Transfer
	change := func(ch sim.PlayerChange) bool { changes = append(changes, ch); return true }
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: sim.NewSystemClock(), RNG: lootRoll(0), Collision: openGround{}, RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }),
		Commerce: c.Commerce(), ItemSpell: c.ItemSpell, Equipment: c.Equipment, Spells: c.CastProfile, Container: c.Container,
		CombatEvents:     func(ev sim.CombatEvent) { events = append(events, ev) },
		DeathRuntime:     sim.DeathRuntime{NowSeconds: func() int64 { return 1000 }},
		AutomaticChanges: change, AutomaticTransfers: func(tr sim.Transfer) bool { transfers = append(transfers, tr); return true },
		Progression: sim.Progression{Lookup: c.Ability, Submit: change, NowMS: func() int64 { return 1000000 }},
		Notice:      func(sim.EntityID, string) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	item := func(key int64, proto int32, slot string) sim.PlayerInventoryItemState {
		prod, ok := c.Commerce().Product(proto)
		if !ok {
			t.Fatal("missing", proto)
		}
		return sim.PlayerInventoryItemState{ID: key, ProtoID: proto, Qty: 1, Slot: slot, Hits: prod.Hits, Enchants: []byte("{}")}
	}
	magic := item(1, id, "pack")
	spell, linked := c.ItemSpell(id)
	special := id == 4205 || id == 4207 || id == 4214 || id == 4215
	if special == linked || linked && !spell.Executable() {
		t.Fatal("item link", id, spell)
	}
	karma := int32(60)
	if spell.School == 2 {
		karma = -60
	}
	holder := sim.PlayerDurableState{Karma: karma, Flags: sim.FlagOutlaw, Advancement: []byte(`{"mana_nodes":{"1":6}}`), Items: []sim.PlayerInventoryItemState{magic}}
	other := sim.PlayerDurableState{Karma: 20, Flags: sim.FlagOutlaw, Advancement: []byte("{}"), Spells: []sim.PlayerAbilityState{{ID: 2, Ability: 80}}, Items: []sim.PlayerInventoryItemState{item(9, 1, "hand")}}
	switch id {
	case 4020, 4209:
		gear := item(2, 1, "hand")
		gear.Enchants = []byte(`{"curse":{"until":50000,"power":3}}`)
		holder.Items = append(holder.Items, gear)
	case 4102:
		other.Items = append(other.Items, item(10, 4108, "pack"))
	}
	add := func(id sim.CharacterID, d sim.PlayerDurableState) sim.EntityID {
		v, _ := sim.NewPlayerVitals(25)
		v.HP, v.MaxHP, v.BaseMaxHP, v.Mana = 85, 100, 100, 0
		b, err := e.AddPlayerEntityWithRecovery(sim.PlayerRecoveryBootstrap{CharacterID: id, Position: world.Vec3{X: float64(id - 1)}, Vitals: v, Combat: sim.CombatAttributes{Might: 30, Aim: 25, Agility: 20, Intellect: 10}, RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveMysticism: 25, EffectiveStamina: 25, RestRecoveryMultiplier: 1}, Durable: d})
		if err != nil {
			t.Fatal(err)
		}
		return b.ID
	}
	a := add(1, holder)
	if id == 4004 || id == 4005 || id == 4019 || id == 4211 {
		x := sim.Exposure{Kind: "palsy", OneIn: 1, Amount: 15, Seconds: 30}
		if id == 4005 {
			x.Kind, x.Amount = "poison", 2500
		}
		m := sim.MobProfile{ID: 10, Level: 40, Difficulty: 4, Flags: sim.MobAggressive | sim.MobImmobile, MinDamage: 1, MaxDamage: 1, Attack: sim.DamageSignature{Weapon: uint32(sim.ResistWeaponBite)}, Spawns: []sim.SpawnDisc{{Center: world.Vec3{X: -1}, Count: 1, Respawn: 60}}, Exposures: []sim.Exposure{x}}
		if err = e.InstallPopulation([]sim.MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		for range 20 {
			e.Step()
			if len(events) > 0 {
				break
			}
		}
		if len(events) == 0 {
			t.Fatal("missing exposure")
		}
		if err = e.RemoveEntity(2); err != nil {
			t.Fatal(err)
		}
	}
	if id == 4014 || id == 4002 {
		if err = e.InstallPopulation(c.Mobs()); err != nil {
			t.Fatal(err)
		}
	}
	b := add(2, other)
	consume := func(who sim.EntityID, key int64) {
		ch, err := e.BeginItemUse(who, key, false)
		if err != nil {
			t.Fatal("admission", spell.Effect, err)
		}
		if len(ch.Debits) != 1 || ch.Debits[0].Amount != 1 || ch.Debits[0].ItemID != key {
			t.Fatal(ch)
		}
		if _, err = e.FinishPlayerChange(ch.Token, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
	}
	if id == 4102 {
		consume(b, 10)
	}
	events = nil
	if id < 4201 {
		consume(a, 1)
	} else {
		r := sim.WandAction{Actor: a, Item: 1, Target: b}
		switch id {
		case 4209:
			r.Target = 0
			r.Gear = 2
		case 4211, 4215:
			r.Target = 0
		}
		tr, err := e.BeginWand(r)
		if err != nil || len(tr.Moves) != 1 || tr.Moves[0].Item.Hits != magic.Hits-1 {
			t.Fatal("wand admission", spell.Effect, err, tr)
		}
		if err = e.FinishTransfer(sim.TransferReceipt{ID: tr.ID}, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
	}
	if (id == 4018 || id == 4206) != (len(changes) == 1) || len(changes) > 1 {
		t.Fatal("unexpected changes", changes)
	}
	if (id == 4020 || id == 4202) != (len(transfers) == 1) || len(transfers) > 1 {
		t.Fatal("unexpected transfers", transfers)
	}
	for _, ch := range changes {
		if _, err = e.FinishPlayerChange(ch.Token, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
	}
	for _, tr := range transfers {
		if err = e.FinishTransfer(sim.TransferReceipt{ID: tr.ID}, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
	}
	var resolved bool
	for _, ev := range events {
		if ev.Source != a || ev.Spell != spell.ID {
			continue
		}
		switch ev.Effect {
		case sim.EffectCastFailed, sim.EffectInterrupted:
			t.Fatal("lost after debit", spell.Effect, events)
		case sim.EffectCastResolved, sim.EffectHeal, sim.EffectHit:
			resolved = true
		}
	}
	if !resolved {
		t.Fatal("no effect", spell.Effect, events)
	}
	if got, err := e.PlayerView(a); err != nil || got.Status.Vitals.Mana != 0 && id != 4018 || len(got.Durable.Spells) != 0 {
		t.Fatal(err, got)
	}
}
