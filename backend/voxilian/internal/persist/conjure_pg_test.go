package persist

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Real seed, ingress, transfers, recovery and ledger. Ticks and UTC
// advance independently so we can cross a deadline while offline.
type magicPG struct {
	event atomic.Pointer[sim.CombatEvent]
	e     *sim.Engine
	c     *content.Catalog
	pool  *pgxpool.Pool
	p     *Players
	cid   int64
	id    sim.EntityID
	ctx   context.Context
	now   atomic.Int64
	clk   *grindClock
}

func playCasterPG(t *testing.T, spells []uint16, items []store.NewCharacterItem, draws ...uint64) *magicPG {
	t.Helper()
	g := &magicPG{clk: &grindClock{captureTestTicker{ch: make(chan time.Time)}}}
	g.now.Store(1000)
	ctx := t.Context()
	g.pool, _ = openPG(t)
	st, err := store.New(g.pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.c, err = content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if err = g.c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	acct, err := st.EnsureAccount(ctx, "creator", nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := sim.NewPlayerVitals(25)
	v.MaxMana, v.Mana = 100, 100
	raw, _ := json.Marshal(v)
	char := store.NewCharacter{AccountID: acct, Name: "Seabird", Hometown: "Saltwind", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Karma: 40, Advancement: []byte("{}"), Items: items}
	for _, id := range spells {
		char.Spells = append(char.Spells, store.NewCharacterAbility{ID: int32(id), Ability: 80})
	}
	g.cid, err = st.CreateCharacter(ctx, char)
	if err != nil {
		t.Fatal(err)
	}
	rolls := make(grindRolls, 256)
	copy(rolls, draws)
	g.e, err = sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		CombatEvents: func(ev sim.CombatEvent) { g.event.Store(&ev) }, ItemSpell: g.c.ItemSpell,
		Notice: func(sim.EntityID, string) {}, PotionRecipe: g.c.PotionRecipe, Commerce: g.c.Commerce(),
		Clock: g.clk, RNG: &rolls, Collision: captureTestCollision{}, RunGate: captureTestRunGate{}, Equipment: g.c.Equipment, Spells: g.c.CastProfile, Food: g.c.Food, Container: g.c.Container, DeathRuntime: sim.DeathRuntime{NowSeconds: g.now.Load}, AutomaticTransfers: func(tr sim.Transfer) bool { return g.p.SubmitTransfer(tr) }})
	if err != nil {
		t.Fatal(err)
	}
	g.p, err = NewPlayers(st, g.e, mustSaverForPersist(t), 4)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := g.p.LoadPlayerBootstrap(ctx, g.cid)
	if err != nil {
		t.Fatal(err)
	}
	a, err := g.e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	g.id = a.ID
	g.ctx = runCorpseOwner(t, g.e, a.ID)
	return g
}

func (g *magicPG) step(t *testing.T, n int) sim.PlayerView {
	t.Helper()
	for range n {
		select {
		case g.clk.ch <- time.Time{}:
		case <-g.ctx.Done():
			t.Fatal(g.ctx.Err())
		}
	}
	// Owner barrier before joining any autonomously admitted work.
	if _, err := g.e.EnqueuePlayerView(g.ctx, g.id); err != nil && !errors.Is(err, sim.ErrPlayerBusy) {
		t.Fatal(err)
	}
	g.p.WaitTransfers()
	v, err := g.e.EnqueuePlayerView(g.ctx, g.id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func (g *magicPG) reload(t *testing.T) sim.PlayerRecoveryBootstrap {
	t.Helper()
	if err := g.e.EnqueueRemoveEntity(g.ctx, g.id); err != nil {
		t.Fatal(err)
	}
	if err := g.p.Release(g.ctx, g.cid); err != nil {
		t.Fatal(err)
	}
	if n := g.p.saver.TrackedCount(); n != 0 {
		t.Fatal("leaked registrations", n)
	}
	boot, err := g.p.LoadPlayerBootstrap(g.ctx, g.cid)
	if err != nil {
		t.Fatal(err)
	}
	a, err := g.e.EnqueueAddPlayerEntityWithRecovery(g.ctx, boot)
	if err != nil {
		t.Fatal(err)
	}
	g.id = a.ID
	return boot
}
func TestCreationAndRetirementPG(t *testing.T) {
	for _, tc := range []struct {
		name        string
		id          uint16
		proto, hits int32
		ticks       int
		reagents    []store.NewCharacterItem
	}{
		{"food", 63, 3, 0, 10, []store.NewCharacterItem{{ProtoID: 4, Qty: 2, Slot: "pack"}, {ProtoID: 1006, Qty: 2, Slot: "pack"}}},
		{"weapon", 56, 1, 151, 10, nil},
		{"holy", 100, 2010, 350, 106, []store.NewCharacterItem{{ProtoID: 1007, Qty: 2, Slot: "pack"}, {ProtoID: 1014, Qty: 1, Slot: "pack"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := playCasterPG(t, []uint16{tc.id}, tc.reagents)
			if err := g.p.Cast(g.ctx, g.id, g.id, tc.id); err != nil {
				t.Fatal(err)
			}
			view := g.step(t, tc.ticks)
			if len(view.Durable.Items) != 1 || view.Durable.Items[0].ProtoID != tc.proto || view.Durable.Items[0].Hits != tc.hits || view.Status.Vitals.Mana >= 100 {
				t.Fatal(view.Durable, view.Status.Vitals)
			}
			id := view.Durable.Items[0].ID
			if err := g.p.UseItem(g.ctx, g.id, id, false); err != nil {
				t.Fatal(err)
			}
			g.now.Store(50000)
			boot := g.reload(t)
			if tc.id == 63 {
				if len(boot.Durable.Items) != 0 || boot.Vitals.Stomach == 0 {
					t.Fatal(boot)
				}
				return
			}
			if len(boot.Durable.Items) != 1 || boot.Durable.Items[0].ID != id || boot.Durable.Items[0].Slot != "hand" {
				t.Fatal(boot)
			}
			if v := g.step(t, 1); len(v.Durable.Items) != 0 {
				t.Fatal(v.Durable)
			}
			if got := g.reload(t); len(got.Durable.Items) != 0 {
				t.Fatal(got)
			}
			var count, total int
			if err := g.pool.QueryRow(g.ctx, `SELECT count(*),sum(qty) FROM ledger WHERE item_id=$1 AND kind IN (20,22) AND actor_character_id=$2`, id, g.cid).Scan(&count, &total); err != nil || count != 2 || total != 0 {
				t.Fatal(count, total, err)
			}
		})
	}
}

func TestDistillRecipePG(t *testing.T) {
	g := playCasterPG(t, []uint16{159, 116}, []store.NewCharacterItem{{ProtoID: 1019, Qty: 1, Slot: "pack"}, {ProtoID: 1022, Qty: 31, Slot: "pack"}}, 0, 80, 20)
	if err := g.p.Cast(g.ctx, g.id, g.id, 159); err != nil {
		t.Fatal(err)
	}
	audience, err := g.e.EnqueueChat(g.ctx, sim.ChatRequest{Speaker: sim.ChatViewer{Entity: g.id}, Channel: sim.ChatSpeech, Text: "Haste", Viewers: []sim.ChatViewer{{Entity: g.id}}})
	if err != nil || len(audience) > 0 {
		t.Fatal(audience, err)
	}
	g.p.WaitTransfers()
	boot := g.reload(t)
	if len(boot.Durable.Items) != 2 || boot.Durable.Items[0].Qty != 1 || boot.Durable.Items[1].ProtoID != 4013 {
		t.Fatal(boot.Durable)
	}
	var attr struct {
		Potency, Skill int
		Maker          int64
		Labelled       bool
	}
	if err = json.Unmarshal(boot.Durable.Items[1].Enchants, &attr); err != nil || attr.Potency != 34 || !attr.Labelled || attr.Maker != g.cid || attr.Skill != 80 {
		t.Fatal(attr, err)
	}
	if err = g.p.UseItem(g.ctx, g.id, boot.Durable.Items[1].ID, false); err != nil {
		t.Fatal(err)
	}
	if ev := g.event.Load(); ev == nil || ev.Spell != 116 || ev.Effect != sim.EffectCastResolved || ev.Amount != attr.Potency {
		t.Fatal("brewed potency", ev)
	}
	used := g.reload(t)
	if len(used.Durable.Items) != 1 || used.Durable.Items[0].Qty != 1 || used.Vitals.Stomach != 11 || used.Vitals.Mana != boot.Vitals.Mana || used.Vitals.Vigor != boot.Vitals.Vigor {
		t.Fatal(used)
	}
}

func TestCrystalChargesPG(t *testing.T) {
	g := playCasterPG(t, []uint16{181}, []store.NewCharacterItem{{ProtoID: 1020, Qty: 1, Slot: "pack"}, {ProtoID: 1024, Qty: 1, Slot: "pack"}, {ProtoID: 3055, Qty: 1, Slot: "pack"}})
	if err := g.p.Cast(g.ctx, g.id, g.id, 181); err != nil {
		t.Fatal(err)
	}
	before := g.step(t, 0)
	for n := 1; n <= 2; n++ {
		v := g.step(t, 20)
		if len(v.Durable.Items) != 2 || v.Durable.Items[1].ProtoID != sim.ManaCrystalID || v.Status.Vitals.Mana != before.Status.Vitals.Mana-n*2 {
			t.Fatal(v.Durable, v.Status.Vitals, before.Status.Vitals)
		}
	}
	boot := g.reload(t)
	if len(boot.Durable.Items) != 2 || boot.Vitals.Mana != before.Status.Vitals.Mana-4 {
		t.Fatal(boot.Durable, boot.Vitals)
	}
	if err := g.p.UseItem(g.ctx, g.id, boot.Durable.Items[1].ID, false); err != nil {
		t.Fatal(err)
	}
	boot = g.reload(t)
	if len(boot.Durable.Items) != 1 || boot.Durable.Items[0].ProtoID != 3055 || boot.Vitals.Mana != before.Status.Vitals.Mana {
		t.Fatal(boot.Durable, boot.Vitals)
	}
}
func TestEquipmentSpellAndInspectionPG(t *testing.T) {
	g := playCasterPG(t, []uint16{153}, []store.NewCharacterItem{{ProtoID: 1, Slot: "hand", Qty: 1, Hits: 150, Enchants: []byte(`{"extra":1234567890123456789}`)}, {ProtoID: 1006, Qty: 2, Slot: "pack"}, {ProtoID: 1013, Qty: 2, Slot: "pack"}})
	initial := g.step(t, 0)
	id := initial.Durable.Items[0].ID
	if err := g.p.CastItem(g.ctx, g.id, id, 153); err != nil {
		t.Fatal(err)
	}
	g.p.WaitTransfers()
	boot := g.reload(t)
	if len(boot.Durable.Items) != 1 || boot.Durable.Items[0].ID != id || !strings.Contains(string(boot.Durable.Items[0].Enchants), "1234567890123456789") {
		t.Fatal(boot.Durable)
	}
	// Power 56 includes the worn mace. The minimum glow roll is 19 for 19 hours.
	got, err := g.e.EnqueueInspect(g.ctx, g.id, id)
	if err != nil || got != "Durability 150/200, light +19." {
		t.Fatal(got, err)
	}
	if light := g.step(t, 1).Status.Perception.Light(); light != 183 {
		t.Fatal(light)
	}
	g.now.Store(1000 + 3600*19)
	if got, err = g.e.EnqueueInspect(g.ctx, g.id, id); err != nil || got != "Durability 150/200." {
		t.Fatal(got, err)
	}
	if light := g.step(t, 1).Status.Perception.Light(); light != 164 {
		t.Fatal(light)
	}
}
