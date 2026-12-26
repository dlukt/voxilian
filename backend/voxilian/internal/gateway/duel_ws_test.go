package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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

type pairGame struct {
	dsn              string
	left, right      *websocket.Conn
	attacker, victim *wsRecorder
	sid, leftSID     session.ID
	target           uint32
	advance          func()
	st               *store.PGStore
	a, b             int64
	saver            *sim.Saver
	presence         *PresenceRegistry
	eng              *sim.Engine
	env              *wsFanoutEnv
	account          int64
}

func newPairGame(t *testing.T) pairGame { t.Helper(); return newPairGameWithMarket(t, false) }
func newPairGameWithMarket(t *testing.T, market bool) pairGame {
	t.Helper()
	return newPairGameWithEquipment(t, market, nil)
}
func newPairGameWithEquipment(t *testing.T, market bool, configure func(*store.NewCharacter), stock ...uint16) pairGame {
	t.Helper()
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
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../seed")); err != nil {
		t.Fatal(err)
	}
	fixture := "format: 1\nitems:\n  - {id: 30000, key: test_bag, version: 1, kind: container}\n"
	if market {
		fixture += testMarketYAML
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture.yaml"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	catalog, err := content.Load(dir)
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
		data := store.NewCharacter{AccountID: account, Name: name, Hometown: "Saltwind", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte("{}"), Karma: 20, PosX: x,
			Items:  []store.NewCharacterItem{{ProtoID: 1, Qty: 1, Hits: 150, Slot: "hand"}, {ProtoID: 2, Qty: 500, Slot: "pack"}, {ProtoID: 4, Qty: 1, Slot: "pack"}},
			Spells: []store.NewCharacterAbility{{ID: 2, Ability: 80}}, Skills: []store.NewCharacterAbility{{ID: 421, Ability: 80}, {ID: 452, Ability: 80}}}
		if x == 0 {
			data.Flags = sim.FlagPKEnabled
			if configure != nil {
				configure(&data)
			}
			data.Items = append(data.Items, store.NewCharacterItem{ProtoID: 30000, Qty: 1, Slot: "pack"})
		}
		char, err := st.CreateCharacter(ctx, data)
		if err != nil {
			t.Fatal(err)
		}
		return account, char
	}
	aa, a := create("Rook", 0)
	bb, b := create("Wren", 1000)
	reg := session.NewRegistry()
	presence, err := NewPresenceRegistry(RateLimitPolicy{MovePerSec: 10, IntentPerSec: 32})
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
	var players *persist.Players
	eng, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		ItemSpell: catalog.ItemSpell, Notice: fan.OnNotice,
		Progression:        sim.Progression{Lookup: catalog.Ability, Available: catalog.Available, Changed: fan.OnAbilityChange, NowMS: func() int64 { return time.Now().UnixMilli() }},
		AutomaticChanges:   func(c sim.PlayerChange) bool { return players.SubmitChange(c) },
		AutomaticTransfers: func(tr sim.Transfer) bool { return players.SubmitTransfer(tr) },
		Clock:              clk, RNG: &gwTestRNG{}, Collision: duelWorld{}, RunGate: gwStaticGate{true}, Movement: live, Vitals: fan, Food: catalog.Food, Commerce: catalog.Commerce(), Container: catalog.Container, TradeEvents: fan.OnTrade, Equipment: catalog.Equipment, Spells: catalog.CastProfile, CombatEvents: fan.OnCombatEvent, WorldEvents: live.OnWorldEvent, Refresh: live.OnPlayerRefresh, Death: wire, DeathRuntime: sim.DeathRuntime{Cost: 100, NowSeconds: func() int64 { return time.Now().Unix() }, Underworld: world.Vec3{X: 512}, Reserve: func() (sim.ImmediateDeathWorkReservation, error) { return executor.ReserveImmediateDeath() }}})
	if err != nil {
		t.Fatal(err)
	}
	live.Engine = eng
	count := 2
	if market || len(stock) > 0 {
		var services []sim.MobProfile
		for _, m := range catalog.Mobs() {
			if market && m.ID >= 30001 && m.ID <= 30004 || slices.Contains(stock, m.ID) {
				services = append(services, m)
			}
		}
		want := len(stock)
		if market {
			want += 4
		}
		if len(services) != want {
			t.Fatal(services)
		}
		shops, err := NewShopCatalog(services)
		if err != nil {
			t.Fatal(err)
		}
		if err = fan.InstallShops(shops); err != nil {
			t.Fatal(err)
		}
		if err := eng.InstallPopulation(services); err != nil {
			t.Fatal(err)
		}
		count += len(services)
	}
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	players, err = persist.NewPlayers(st, eng, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	players.Publish = fan.PublishDebits

	executor, err = persist.NewDeathExecutor(persist.DeathExecutorConfig{Store: st, Saver: saver, Sink: eng, Workers: 1, QueueCapacity: 4, Materialized: players.MaterializeDeath, Failed: func(ctx context.Context, tok sim.DeathAttemptToken, err error) { t.Errorf("death %+v: %v", tok, err) }})
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, eng)
	t.Cleanup(func() { players.WaitChanges(); players.WaitTransfers(); stopSimOwner(t, cancel, done) })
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
	combat := &CombatHandler{Presence: presence, Attacks: eng, Casts: players, Next: &PersonalHandler{Sim: eng, Fanout: fan, Items: players, Banker: players, Trials: players, Muted: func(ctx context.Context, charID int64) (bool, error) { return st.Muted(ctx, charID, time.Now()) }, Next: &TradeHandler{Fanout: fan, Trades: players, Next: &ShopHandler{Presence: presence, Shop: players}}}}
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
	reaper, err := NewSessionReaper(reg, presence, rt)
	if err != nil {
		t.Fatal(err)
	}
	liveness, err := NewTransportLiveness(presence, reg, reaper, time.Now, ProdTickerFactory)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(ServerDeps{Registry: reg, Liveness: liveness, Handler: handler, Tick: eng.CurrentTick, Now: time.Now, Outbound: DefaultOutboundPolicy()})
	ts := httptest.NewServer(server)
	t.Cleanup(func() { ts.Close(); server.Close() })

	env := &wsFanoutEnv{reg: reg, ts: ts, clk: clk, engine: eng}
	advance := func() {
		t.Helper()
		want := eng.CurrentTick() + 20
		env.pulse(t, 20)
		env.waitTick(t, want, time.Now().Add(time.Second))
	}
	leftSID, left, attacker := env.connect(t, aa, "Rook")
	eventually(t, "attacker ready", func() bool { return attacker.count(211) == 1 })
	sid, right, victim := env.connect(t, bb, "Wren")
	eventually(t, "mutual visibility", func() bool {
		return attacker.count(204) == count && victim.count(204) == count && victim.count(211) == 1
	})
	_, d, _ := proto.DecodeFrame(attacker.of(204)[count-1].raw)
	createB, err := proto.DecodeEntityCreate(d)
	if err != nil {
		t.Fatal(err)
	}
	target := createB.Entity.Entity
	return pairGame{pg.DSN, left, right, attacker, victim, sid, leftSID, target, advance, st, a, b, saver, presence, eng, env, aa}
}

func expectDenial(t *testing.T, attacker *wsRecorder, n int, code uint16) {
	t.Helper()
	eventually(t, "denial", func() bool { return attacker.count(202) >= n })
	_, d, _ := proto.DecodeFrame(attacker.of(202)[n-1].raw)
	msg, err := proto.DecodeErrorMessage(d)
	if err != nil || msg.Code != code {
		t.Fatalf("denial %+v %v", msg, err)
	}
}

func TestScriptedDuelWebSocketPG(t *testing.T) {
	gme := newPairGameWithEquipment(t, false, func(c *store.NewCharacter) {
		// Minor Heal is only legal on an injured character.
		v, err := sim.NewPlayerVitals(int(c.Mysticism))
		if err != nil {
			t.Fatal(err)
		}
		v.HP -= 6
		c.Vitals, err = json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
	})
	ctx := t.Context()
	attacker, victim := gme.attacker, gme.victim
	left, right, target, advance := gme.left, gme.right, gme.target, gme.advance
	presence, sid, eng := gme.presence, gme.sid, gme.eng
	st, b, saver := gme.st, gme.b, gme.saver
	sendIntent(t, left, 103, 1, proto.Attack{Target: ^uint32(0)}.Encode)
	expectDenial(t, attacker, 1, 12)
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
	expectDenial(t, attacker, 2, 12)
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
	// Only the ground handle is redeemable. The old handle must be
	// invalid as soon as the server confirms the acquisition.
	loot := spawnHandle(t, attacker, 2)
	before := attacker.count(211)
	get := proto.Get{Entity: loot, Item: loot}
	sendIntent(t, left, 106, 11, get.Encode)
	eventually(t, "protected pickup", func() bool { return attacker.count(211) > before })
	g, err = st.LoadGround(ctx, nil, time.Now())
	if err != nil || len(g.Items) != 2 || len(g.Corpses) != 1 {
		t.Fatalf("post pickup %+v %v", g, err)
	}
	boot, err = st.LoadPlayerBootstrapRecovery(ctx, gme.a)
	if err != nil {
		t.Fatal(err)
	}
	var total int32
	for _, it := range boot.Items {
		if it.ProtoID == 2 {
			total += it.Qty
		}
	}
	if total != 1000 {
		t.Fatal("coin total", total)
	}
	sendIntent(t, left, 106, 12, get.Encode)
	expectDenial(t, attacker, 3, proto.ErrorCodeInvalidHandle)
	sendIntent(t, right, 126, 2, proto.LeaveWorld{}.Encode)
	sendIntent(t, left, 126, 13, proto.LeaveWorld{}.Encode)
	eventually(t, "only ground remains tracked", func() bool { return presence.Len() == 0 && saver.TrackedCount() == 2 })
}
