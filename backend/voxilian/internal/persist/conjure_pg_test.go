package persist

import (
	"context"
	"encoding/json"
	"errors"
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
	e    *sim.Engine
	c    *content.Catalog
	pool *pgxpool.Pool
	p    *Players
	cid  int64
	id   sim.EntityID
	ctx  context.Context
	now  atomic.Int64
	clk  *grindClock
}

func playCasterPG(t *testing.T, spells []uint16, items []store.NewCharacterItem) *magicPG {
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
	g.e, err = sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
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
