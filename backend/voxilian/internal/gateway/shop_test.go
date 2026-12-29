package gateway

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func seededGameStore(t *testing.T) (*store.PGStore, *content.Catalog) {
	t.Helper()
	ctx := t.Context()
	pg := simtest.StartPostgres18(t)
	migrations, err := store.OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer migrations.Close()
	if err = migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, pg.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	return st, c
}

func TestTrainerPurchasePG(t *testing.T) {
	ctx := t.Context()
	st, c := seededGameStore(t)
	account, err := st.EnsureAccount(ctx, "learner", nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := sim.NewPlayerVitals(25)
	raw, _ := json.Marshal(v)
	char, err := st.CreateCharacter(ctx, store.NewCharacter{AccountID: account, Name: "Salvia", Hometown: "Saltwind", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	f := newFanoutFixture(t, 20)
	clk := new(gwTestClock)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: clk, RNG: &gwTestRNG{}, Collision: gwOpenCollision{}, RunGate: gwStaticGate{true},
		Progression: sim.Progression{Lookup: c.Ability, Available: c.Available, Changed: f.fanout.OnAbilityChange, NowMS: func() int64 { return 1000 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	p, err := persist.NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := p.LoadPlayerBootstrap(ctx, char)
	if err != nil {
		t.Fatal(err)
	}
	tutor, err := e.AddTrainer(10, world.Vec3{X: 1}, []sim.AbilityRef{{ID: 421}, {ID: 450}, {ID: 452}})
	if err != nil {
		t.Fatal(err)
	}
	student, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, e)
	defer stopSimOwner(t, cancel, done)
	sid := f.addSession(DefaultOutboundPolicy())
	f.activate(sid, char, student.ID, world.CellCoord{})
	f.source.put(EntityPresentation{EntityID: student.ID, Kind: sim.KindPlayer})
	f.source.put(EntityPresentation{EntityID: tutor.ID, Kind: sim.KindNPC, Proto: 10, Position: tutor.Position})
	f.bootstrap(sid)
	h := &ShopHandler{Presence: f.presence, Shop: p}
	handle, ok, _ := f.presence.VisibleHandle(sid, tutor.ID)
	if !ok || uint64(handle) == uint64(tutor.ID) {
		t.Fatal(handle, ok)
	}
	buy := func(vendor uint32, skill uint16) error {
		msg := proto.Buy{Vendor: vendor, Listing: 32768 + skill, Qty: 1}
		enc := proto.NewEncoder()
		msg.Encode(enc)
		b, err := enc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return h.Handle(ctx, sid, proto.Header{Opcode: 114}, proto.NewDecoder(b), nil)
	}
	var ce *ClientError
	if err := buy(999, 421); !errors.As(err, &ce) || ce.Code != 12 {
		t.Fatalf("invalid handle: %v", err)
	}
	if err := buy(uint32(handle), 450); !errors.As(err, &ce) || ce.Code != 13 ||
		ce.Message != "Your best three tier 1 skills total 0 of 129 points required for this lesson." {
		t.Fatalf("missing Brawling requirement: %v", err)
	}
	if err := buy(uint32(handle), 421); err != nil {
		t.Fatal(err)
	}
	if err := buy(uint32(handle), 421); !errors.As(err, &ce) || ce.Code != 13 {
		t.Fatalf("repeat: %v", err)
	}
	rec, err := st.LoadPlayerBootstrapRecovery(ctx, char)
	if err != nil || len(rec.Skills) != 1 || rec.Skills[0].SkillID != 421 {
		t.Fatalf("recovery %+v %v", rec, err)
	}
	if _, err := st.SoftDeleteCharacter(ctx, char, rec.ExpectedRevision); err != nil {
		t.Fatal(err)
	}
	if err := buy(uint32(handle), 452); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatalf("deleted student: %v", err)
	}
	if n := len(callsFor(f.prods[sid], 208)); n != 1 {
		t.Fatalf("published %d lessons", n)
	}
	if _, err = e.EnqueuePlayerView(ctx, student.ID); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
}
