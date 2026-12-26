package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPersonalWebSocketRecoveryPG(t *testing.T) {
	ctx := t.Context()
	pg := simtest.StartPostgres18(t)
	migrator, err := store.OpenMigrator(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if err := migrator.Up(ctx); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.EnsureAccount(ctx, "meals", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCatalogBatch(ctx, store.CatalogBatch{Items: []store.ItemProtoRecord{{ID: 7, Version: 1}}}, false); err != nil {
		t.Fatal(err)
	}
	v, _ := sim.NewPlayerVitals(25)
	raw, _ := json.Marshal(v)
	char, err := st.CreateCharacter(ctx, store.NewCharacter{AccountID: account, Name: "Lunch", Hometown: "Harbor", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte("{}"), Items: []store.NewCharacterItem{{ProtoID: 7, Qty: 2, Slot: "bag"}}})
	if err != nil {
		t.Fatal(err)
	}
	reg := session.NewRegistry()
	presence, err := NewPresenceRegistry(testPolicy())
	if err != nil {
		t.Fatal(err)
	}
	index := NewPresentationIndex()
	fan, err := NewFanoutRuntime(presence, reg, index, 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fan.Close)
	live := &PlayerFanout{FanoutRuntime: fan, Index: index}
	clk := new(gwTestClock)
	eng, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: clk, RNG: &gwTestRNG{}, Collision: gwOpenCollision{}, RunGate: gwStaticGate{true}, Movement: live, Vitals: fan, Food: func(id int32) (sim.Food, bool) { return sim.Food{Nutrition: 10, Filling: 24}, id == 7 }})
	if err != nil {
		t.Fatal(err)
	}
	live.Engine = eng
	cancel, done := runSimOwner(t, eng)
	t.Cleanup(func() { stopSimOwner(t, cancel, done) })
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	players, err := persist.NewPlayers(st, eng, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	players.Publish = fan.PublishDebits
	rt, err := NewWorldSessionRuntime(eng, presence, reg, SpawnResolverFunc(func(context.Context, int64, int64) (world.Vec3, error) { panic("generic path") }), time.Now, &recordingDownstream{}, live)
	if err != nil {
		t.Fatal(err)
	}
	rt.SetPlayerBootstrapLoader(players)
	chars := &multiChars{byAccount: map[int64]int64{account: char}}
	gameplay, err := NewGameplayIngressHandler(presence, eng, time.Now, &PersonalHandler{Sim: eng, Fanout: fan, Items: players})
	if err != nil {
		t.Fatal(err)
	}
	enter, err := NewEnterWorldHandler(EnterWorldHandlerDeps{Characters: chars, Registry: reg, Baseline: &emptyBaseline{}, WorldExit: rt, WorldEnter: rt, Tick: eng.CurrentTick})
	if err != nil {
		t.Fatal(err)
	}
	enter.Next = gameplay
	handler, err := NewCharacterHandler(chars, reg, rt, enter)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(ServerDeps{Registry: reg, Handler: handler, Tick: eng.CurrentTick, Now: time.Now, Outbound: DefaultOutboundPolicy()})
	ts := httptest.NewServer(server)
	t.Cleanup(func() { ts.Close(); server.Close() })
	env := &wsFanoutEnv{reg: reg, ts: ts}
	_, conn, rec := env.connect(t, account, "meals")
	readInventory := func(n int) proto.InventoryEntry {
		t.Helper()
		eventually(t, "inventory", func() bool { return rec.count(211) >= n })
		_, d, err := proto.DecodeFrame(rec.of(211)[n-1].raw)
		if err != nil {
			t.Fatal(err)
		}
		list, err := proto.DecodeInventoryDelta(d)
		if err != nil || len(list.Items) != 1 {
			t.Fatalf("inventory: %+v %v", list, err)
		}
		return list.Items[0]
	}
	readStats := func(n int) proto.StatGroup {
		t.Helper()
		eventually(t, "stats", func() bool { return rec.count(208) >= n })
		_, d, err := proto.DecodeFrame(rec.of(208)[n-1].raw)
		if err != nil {
			t.Fatal(err)
		}
		group, err := proto.DecodeStatGroup(d)
		if err != nil {
			t.Fatal(err)
		}
		return group
	}
	send := func(op uint16, seq uint32, encode func(*proto.Encoder)) {
		t.Helper()
		frame, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: 1, Seq: seq}, func(e *proto.Encoder) error { encode(e); return nil })
		if err != nil {
			t.Fatal(err)
		}
		wsSendFrame(t, conn, frame)
	}
	first := readInventory(1)
	if first.Qty != 2 || first.Item != 2 || !equalU16(rec.trace(), []uint16{217, 219, 204, 208, 211}) {
		t.Fatalf("bootstrap %+v %v", first, rec.trace())
	}
	send(116, 2, proto.Eat{Item: first.Item}.Encode)
	if it := readInventory(2); it.Qty != 1 || it.Item != first.Item {
		t.Fatalf("debit %+v", it)
	}
	if rec.count(207) == 0 {
		t.Fatal("no live HUD update")
	}
	send(126, 3, proto.LeaveWorld{}.Encode)
	eventually(t, "release", func() bool { return presence.Len() == 0 && saver.TrackedCount() == 0 })
	send(124, 4, proto.EnterWorld{}.Encode)
	if it := readInventory(3); it.Qty != 1 {
		t.Fatalf("wrong reconnect quantity: %+v", it)
	}
	if got := readStats(2); got.Stats[2].Value != 110 || got.Stats[3].Value != 25 {
		t.Fatalf("reconnect vitals: %+v", got)
	}
	send(105, 5, proto.Use{Kind: 1, ID: first.Item}.Encode)
	eventually(t, "spent", func() bool { return rec.count(206) == 1 })
	send(116, 6, proto.Eat{Item: first.Item}.Encode)
	eventually(t, "retired item denied", func() bool { return rec.count(202) == 1 })
	_, d, _ := proto.DecodeFrame(rec.of(202)[0].raw)
	denial, err := proto.DecodeErrorMessage(d)
	if err != nil || denial.Code != 12 {
		t.Fatalf("denial: %+v %v", denial, err)
	}
	send(126, 7, proto.LeaveWorld{}.Encode)
	eventually(t, "final release", func() bool { return presence.Len() == 0 && saver.TrackedCount() == 0 })
	recovered, err := persist.LoadPlayerBootstrap(ctx, st, char)
	if err != nil || len(recovered.Durable.Items) != 0 || recovered.Vitals.Vigor != 120 {
		t.Fatalf("after: %+v %v", recovered, err)
	}
}
