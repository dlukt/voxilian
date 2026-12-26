//go:build unix

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

type loadActor struct {
	sub             string
	profile         loadtest.Profile
	id, mace, coins int64
	amount, bankOps int
	client          *loadtest.Client
	banker, peer    uint32 // session-local handles
	entry           time.Duration
}

type loadGroup struct {
	pg              *simtest.Postgres
	database        loadDatabase
	fixture         *fixture
	game            executable
	actors          []loadActor
	active          int    // mixed workload owns [0,active), followed by test viewers
	gifts           int    // completed handoffs between slots 2 and 3
	bankers         int    // indices [4,4+bankers) use the local bank
	target          uint32 // in player zero's session
	auth            loadAuth
	expiry, renewAt []time.Time
}

func modeLabel(mode uint8) string {
	if mode == world.ModeClassic {
		return "classic"
	}
	return "procedural"
}

// Use one newly migrated database per run, with no inherited DSN or
// external player credentials. All provisioning precedes world start.
func prepareLoad(t *testing.T, ctx context.Context, mode uint8, n, snapshotSeconds int) *loadGroup {
	t.Helper()
	return prepareWithViewers(t, ctx, mode, n, 0, snapshotSeconds)
}

func prepareWithViewers(t *testing.T, ctx context.Context, mode uint8, active, viewers, snapshotSeconds int) *loadGroup {
	t.Helper()
	n := active + viewers
	if active < 8 || active > 4096 || viewers < 0 || viewers > 64 || n > 4096 || mode > world.ModeProcedural {
		t.Fatal("invalid group", n, mode)
	}
	pg := simtest.StartDurablePostgres18(t)
	f := fixtureOn(t, pg)
	f.cfg.World.Mode = modeLabel(mode)
	if mode == world.ModeProcedural {
		f.cfg.World.Seed = 257
	}
	f.cfg.SnapshotIntervalSeconds = snapshotSeconds
	f.migrate(t)
	f.seed(t)
	settings := loadDatabaseSettings(t, ctx, f)
	db, err := store.Open(ctx, f.cfg.PGDSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	g := &loadGroup{
		pg: pg, database: settings,
		fixture: f, game: compileGame(t, f.cfg), actors: make([]loadActor, n), active: active, bankers: (active + 15) / 16,
		expiry: make([]time.Time, n), renewAt: make([]time.Time, n),
	}
	info := proto.WorldInfo{Mode: mode, Seed: f.cfg.World.Seed, Version: world.Version}
	for i := range g.actors {
		a := &g.actors[i]
		a.sub = fmt.Sprintf("load-%04d", i)
		a.profile = loadtest.Profile{Name: fmt.Sprintf("Rill%c%c%c", 'a'+i/676, 'a'+i/26%26, 'a'+i%26), World: info}
		a.amount = 500 + i // a distinct fingerprint for every returning pack
		pos := loadStart(i)
		if i >= active {
			pos = viewerStart(i - active)
		}
		if err := a.provision(ctx, db, i, pos); err != nil {
			t.Fatal("provision", i, err)
		}
	}
	return g
}

func (a *loadActor) provision(ctx context.Context, db *store.PGStore, i int, pos proto.Position) error {
	account, err := db.EnsureAccount(ctx, a.sub, nil)
	if err != nil {
		return err
	}
	v, err := sim.NewPlayerVitals(30)
	if err != nil {
		return err
	}
	character := store.NewCharacter{
		AccountID: account, Name: a.profile.Name, Hometown: "Saltwind",
		PosX: int64(pos.X), PosZ: int64(pos.Z),
		Might: 10, Intellect: 35, Stamina: 50, Agility: 40, Aim: 35, Mysticism: 30,
		Face: []byte("{}"), Advancement: []byte("{}"),
		Items: []store.NewCharacterItem{{ProtoID: 1, Qty: 1, Hits: 200, Slot: "pack"}, {ProtoID: 2, Qty: int32(a.amount), Slot: "pack"}},
	}
	if i < 2 {
		// Stationary unarmed sparring outside the protected square. Use
		// a lawful target, ample health and no consumable equipment.
		character.Flags = sim.FlagPKEnabled | sim.FlagSafetyOff
		if i == 1 {
			character.Flags |= sim.FlagOutlaw
		}
		v.BaseMaxHP, v.MaxHP, v.HP = 100, 100, 100
	}
	if i == 2 {
		character.Items[0].Hits = 199
	}
	character.Vitals, err = json.Marshal(v)
	if err != nil {
		return err
	}
	a.id, err = db.CreateCharacter(ctx, character)
	if err != nil {
		return err
	}
	base, err := db.LoadPlayerBootstrapRecovery(ctx, a.id)
	if err != nil {
		return err
	}
	if len(base.Items) != 2 || base.Items[0].ProtoID != 1 || base.Items[1].ProtoID != 2 || base.Items[1].Qty != int32(a.amount) {
		return fmt.Errorf("incorrect initial items")
	}
	a.mace, a.coins = base.Items[0].ID, base.Items[1].ID
	return nil
}

// Bound entry parallelism separately from measured play concurrency.
// Each worker owns exactly one slot. Wait for every worker even if one
// was rejected so cleanup never races with publishing its client.
func (g *loadGroup) join(t *testing.T, ctx context.Context, p *binaryProcess, lo, hi, limit int) {
	t.Helper()
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	errs := make([]error, hi-lo)
	for i := range errs {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			a := &g.actors[lo+i]
			token, err := g.credential(ctx, lo+i)
			if err != nil {
				errs[i] = err
				return
			}
			start := time.Now()
			a.client, errs[i] = loadtest.Connect(ctx, p.address, a.profile, token)
			a.entry = time.Since(start)
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("entry at slot %d: %v", lo+i, err)
		}
	}
}

func (g *loadGroup) close() {
	var wg sync.WaitGroup
	for _, a := range g.actors {
		if a.client != nil {
			wg.Go(a.client.Close)
		}
	}
	wg.Wait()
}

func playerCount(v loadtest.View) int {
	n := 0
	for _, e := range v.Entities {
		if e.Kind == sim.KindPlayer {
			n++
		}
	}
	return n
}

func loadStart(i int) proto.Position {
	switch i {
	case 0, 1:
		return proto.Position{X: -47000 + int32(i)*1000}
	case 2, 3:
		return proto.Position{X: 1250 + int32(i-2)*1000, Z: 500}
	default:
		return proto.Position{}
	}
}

func packMatches(i int, v loadtest.View, amount, gifts int) bool {
	var mace, marked, coins int
	for _, item := range v.Items {
		if item.Slot != "pack" || item.Location != proto.InventoryLocationDirect || item.Container != 0 {
			return false
		}
		switch item.Proto {
		case 1:
			if item.Qty != 1 {
				return false
			}
			switch item.Hits {
			case 200:
				mace++
			case 199:
				marked++
			default:
				return false
			}
		case 2:
			if int(item.Qty) != amount || amount == 0 {
				return false
			}
			coins++
		default:
			return false
		}
	}
	if i == 2 && mace != 0 || i != 2 && mace != 1 {
		return false
	}
	if i == 2+gifts%2 && marked != 1 || i != 2+gifts%2 && marked != 0 {
		return false
	}
	return amount == 0 && coins == 0 || amount > 0 && coins == 1
}

func sampleLoad(t *testing.T, p *binaryProcess) loadtest.Snapshot {
	t.Helper()
	s, err := loadtest.Parse(strings.NewReader(p.http(t, "GET", "/metrics", 200)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (g *loadGroup) checkEntry(t *testing.T, p *binaryProcess) {
	t.Helper()
	if n := sampleLoad(t, p).Gauges().Sessions; n != uint64(g.active) {
		t.Fatal("session count", n)
	}
	for i := range g.active {
		a := &g.actors[i]
		waitFor(t, "peer introductions", func() bool {
			if err := a.client.Err(); err != nil {
				t.Fatal("disconnected", i, err)
			}
			return playerCount(a.client.View()) == g.active
		})
		v := a.client.View()
		if v.Position != loadStart(i) || v.HP <= 0 || !packMatches(i, v, a.amount, g.gifts) {
			t.Fatal("incorrect initial player", i, v.Stats)
		}
		shop := false
		for h, e := range v.Entities {
			if e.Kind == sim.KindNPC && e.Proto == 2022 && slices.Contains(v.Shops[h], proto.ShopListingEntry{Listing: 2201, Price: 200, Qty: 20}) {
				shop = true
			}
			if (i == 2 || i == 3) && e.Kind == sim.KindPlayer && e.Pos == loadStart(5-i) {
				a.peer = h
			}
			if i == 0 && e.Kind == sim.KindPlayer && e.Pos == loadStart(1) {
				g.target = h
			}
			if e.Kind == sim.KindNPC && e.Proto == 2011 && e.Pos == (proto.Position{X: -2000, Z: -1000}) {
				a.banker = h
			}
		}
		if !shop || a.banker == 0 || g.target == 0 || (i == 2 || i == 3) && a.peer == 0 {
			t.Fatal("missing local service or sparring peer", i, g.target, a.banker, shop)
		}
	}
}
