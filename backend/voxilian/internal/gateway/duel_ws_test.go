package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/simtest"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

type duelWorld struct{ gwOpenCollision }

func (duelWorld) VolumeFlagsAt(world.Vec3) world.VolumeFlags { return world.KillZone }

func sendIntent(t *testing.T, conn *websocket.Conn, op uint16, seq uint32, encode func(*proto.Encoder)) {
	t.Helper()
	frame, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: 1, Seq: seq}, func(e *proto.Encoder) error { encode(e); return nil })
	if err != nil {
		t.Fatal(err)
	}
	wsSendFrame(t, conn, frame)
}

func TestScriptedDuelWebSocketPG(t *testing.T) {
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

	st, err := store.Open(ctx, pg.DSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	catalog, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if err = catalog.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	create := func(name string, x int64) (int64, int64) {
		t.Helper()
		account, err := st.EnsureAccount(ctx, name, nil)
		if err != nil {
			t.Fatal(err)
		}
		v, _ := sim.NewPlayerVitals(25)
		raw, _ := json.Marshal(v)
		char, err := st.CreateCharacter(ctx, store.NewCharacter{AccountID: account, Name: name, Hometown: "Saltwind", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte("{}"), Karma: 20, PosX: x,
			Items:  []store.NewCharacterItem{{ProtoID: 1, Qty: 1, Hits: 150, Slot: "hand"}, {ProtoID: 2, Qty: 500, Slot: "pack"}, {ProtoID: 4, Qty: 1, Slot: "pack"}},
			Spells: []store.NewCharacterAbility{{ID: 2, Ability: 80}}, Skills: []store.NewCharacterAbility{{ID: 421, Ability: 80}, {ID: 452, Ability: 80}}})
		if err != nil {
			t.Fatal(err)
		}
		return account, char
	}
	aa, a := create("Rook", 0)
	bb, b := create("Wren", 1000)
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

	wire, err := NewDeathWireRuntime(presence, reg, fan)
	if err != nil {
		t.Fatal(err)
	}
	var executor *persist.DeathExecutor
	eng, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: clk, RNG: &gwTestRNG{}, Collision: duelWorld{}, RunGate: gwStaticGate{true}, Movement: live, Vitals: fan, Food: catalog.Food, Equipment: catalog.Equipment, Spells: catalog.SpellProfile, CombatEvents: fan.OnCombatEvent, WorldEvents: live.OnWorldEvent, Refresh: live.OnPlayerRefresh, Death: wire, DeathRuntime: sim.DeathRuntime{Cost: 100, NowSeconds: func() int64 { return time.Now().Unix() }, Underworld: world.Vec3{X: 512}, Reserve: func() (sim.ImmediateDeathWorkReservation, error) { return executor.ReserveImmediateDeath() }}})
	if err != nil {
		t.Fatal(err)
	}
	live.Engine = eng
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	players, err := persist.NewPlayers(st, eng, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	players.Publish = fan.PublishDebits

	executor, err = persist.NewDeathExecutor(persist.DeathExecutorConfig{Store: st, Saver: saver, Sink: eng, Workers: 1, QueueCapacity: 4, Materialized: players.MaterializeDeath, Failed: func(ctx context.Context, tok sim.DeathAttemptToken, err error) { t.Errorf("death %+v: %v", tok, err) }})
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, eng)
	t.Cleanup(func() { stopSimOwner(t, cancel, done) })
	workers, stop := context.WithCancel(ctx)
	finished := make(chan error, 1)
	go func() { finished <- executor.Run(workers) }()
	t.Cleanup(func() { stop(); <-finished })
	select {
	case <-executor.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("executor start")
	}
	rt, err := NewWorldSessionRuntime(eng, presence, reg, SpawnResolverFunc(func(context.Context, int64, int64) (world.Vec3, error) { panic("generic path") }), time.Now, &recordingDownstream{}, live)
	if err != nil {
		t.Fatal(err)
	}
	rt.SetPlayerBootstrapLoader(players)

	rt.SetRespawnForgetter(wire.ForgetSession)
	chars := &multiChars{byAccount: map[int64]int64{aa: a, bb: b}}
	combat := &CombatHandler{Presence: presence, Attacks: eng, Casts: players, Next: &PersonalHandler{Sim: eng, Fanout: fan, Items: players}}
	ack, err := NewDeathAckHandler(wire, eng, combat)
	if err != nil {
		t.Fatal(err)
	}
	gameplay, err := NewGameplayIngressHandler(presence, eng, time.Now, ack)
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

	env := &wsFanoutEnv{reg: reg, ts: ts, clk: clk, engine: eng}
	advance := func() {
		t.Helper()
		want := eng.CurrentTick() + 20
		env.pulse(t, 20)
		env.waitTick(t, want, time.Now().Add(time.Second))
	}
	_, left, attacker := env.connect(t, aa, "Rook")
	eventually(t, "attacker ready", func() bool { return attacker.count(211) == 1 })
	sid, right, victim := env.connect(t, bb, "Wren")
	eventually(t, "mutual visibility", func() bool { return attacker.count(204) == 2 && victim.count(204) == 2 && victim.count(211) == 1 })
	_, d, _ := proto.DecodeFrame(attacker.of(204)[1].raw)
	createB, err := proto.DecodeEntityCreate(d)
	if err != nil {
		t.Fatal(err)
	}
	target := createB.Entity.Entity
	assertDenied := func(n int, code uint16) {
		t.Helper()
		eventually(t, "denial", func() bool { return attacker.count(202) >= n })
		_, d, _ := proto.DecodeFrame(attacker.of(202)[n-1].raw)
		msg, err := proto.DecodeErrorMessage(d)
		if err != nil || msg.Code != code {
			t.Fatalf("denial %+v %v", msg, err)
		}
	}
	sendIntent(t, left, 103, 1, proto.Attack{Target: ^uint32(0)}.Encode)
	assertDenied(1, 12)
	sendIntent(t, left, 104, 2, proto.Cast{Spell: 2}.Encode)
	eventually(t, "trance starts and reagent retired", func() bool { return attacker.count(210) >= 1 && attacker.count(206) >= 1 })
	advance()
	eventually(t, "spell resolves", func() bool { return attacker.count(210) >= 2 })
	for i := uint32(0); i < 7 && attacker.count(214) == 0; i++ {
		before := attacker.count(210)
		sendIntent(t, left, 103, 3+i, proto.Attack{Target: target}.Encode)
		eventually(t, "swing result", func() bool { return attacker.count(210) > before })
		advance()
	}
	eventually(t, "corpse and loot visible", func() bool { return attacker.count(214) == 1 && attacker.count(204) == 6 && victim.count(215) == 1 })
	if victim.count(214) != 1 {
		t.Fatal(victim.trace())
	}
	sendIntent(t, left, 103, 10, proto.Attack{Target: target}.Encode)
	assertDenied(2, 12)
	p, err := presence.Snapshot(sid)
	if err != nil {
		t.Fatal(err)
	}
	sendIntent(t, right, 120, 1, proto.RespawnAck{}.Encode)
	eventually(t, "release after respawn", func() bool { _, err := eng.EnqueuePlayerView(ctx, p.EntityID); return err == nil })
	g, err := st.LoadGround(ctx, nil, time.Now())
	if err != nil || len(g.Items) != 3 || len(g.Corpses) != 1 || g.Corpses[0].VictimID != b {
		t.Fatalf("ground %+v %v", g, err)
	}
	for _, item := range g.Items {
		if item.Position.X != 1000 || item.VictimID != b || !item.ProtectedUntil.After(time.Now()) {
			t.Fatalf("loot %+v", item)
		}
	}
	boot, err := st.LoadPlayerBootstrapRecovery(ctx, b)
	if err != nil || boot.PosX != 512000 || len(boot.Items) != 0 || boot.Pending == nil || boot.Pending.CorpseID == nil || *boot.Pending.CorpseID != g.Corpses[0].ID {
		t.Fatalf("recovery %+v %v", boot, err)
	}
	sendIntent(t, right, 126, 2, proto.LeaveWorld{}.Encode)
	sendIntent(t, left, 126, 11, proto.LeaveWorld{}.Encode)
	eventually(t, "only ground remains tracked", func() bool { return presence.Len() == 0 && saver.TrackedCount() == 3 })
}
