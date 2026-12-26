package gateway

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func TestVisibleManaNodeSurvivesRelogPG(t *testing.T) {
	ctx := t.Context()
	st, _ := seededGameStore(t)
	account, err := st.EnsureAccount(ctx, "melder", nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := sim.NewPlayerVitals(25)
	raw, _ := json.Marshal(v)
	char, err := st.CreateCharacter(ctx, store.NewCharacter{AccountID: account, Name: "Seabloom", Hometown: "Saltwind", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte(`{"other":17}`)})
	if err != nil {
		t.Fatal(err)
	}
	f := newFanoutFixture(t, 20)
	clk := new(gwTestClock)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: clk, RNG: &gwTestRNG{}, Collision: gwOpenCollision{}, RunGate: gwStaticGate{true}, Vitals: f.fanout})
	if err != nil {
		t.Fatal(err)
	}
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	players, err := persist.NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	node, err := e.AddManaNode(sim.ManaNode{ID: 512, Position: world.Vec3{X: 1}})
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, e)
	defer stopSimOwner(t, cancel, done)
	f.source.put(EntityPresentation{EntityID: node.ID, Kind: sim.KindManaNode, Proto: 512, Position: node.Position})
	h := &PersonalHandler{Sim: e, Fanout: f.fanout, Nodes: players}
	for login := range 2 {
		boot, err := players.LoadPlayerBootstrap(ctx, char)
		if err != nil || boot.Vitals.MaxMana != 20+login*12 {
			t.Fatal(login, boot, err)
		}
		actor, err := e.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
		if err != nil {
			t.Fatal(err)
		}
		sid := f.addSession(DefaultOutboundPolicy())
		f.activate(sid, char, actor.ID, actor.Cell)
		f.source.put(EntityPresentation{EntityID: actor.ID, Kind: sim.KindPlayer})
		f.bootstrap(sid)
		handle, ok, _ := f.presence.VisibleHandle(sid, node.ID)
		if !ok || uint64(handle) == uint64(node.ID) {
			t.Fatal(handle, ok)
		}
		use := func(net uint32) error {
			msg := proto.Use{Kind: proto.UseKindManaNode, ID: net}
			enc := proto.NewEncoder()
			msg.Encode(enc)
			body, err := enc.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			return h.Handle(ctx, sid, proto.Header{Opcode: 105}, proto.NewDecoder(body), nil)
		}
		if ce := clientErrorOf(t, use(9999)); ce.Code != proto.ErrorCodeInvalidHandle {
			t.Fatal(ce)
		}
		if login == 0 {
			if err = use(uint32(handle)); err != nil {
				t.Fatal(err)
			}
			calls := callsFor(f.prods[sid], 207)
			if len(calls) != 1 {
				t.Fatal(calls)
			}
			msg, err := proto.DecodeStat(proto.NewDecoder(calls[0].payload))
			if err != nil || msg.Stat.StatID != 2 || msg.Stat.Max != 32 || msg.Stat.Value != 20 {
				t.Fatal(msg, err)
			}
		}
		if ce := clientErrorOf(t, use(uint32(handle))); ce.Code != proto.ErrorCodeActionDenied {
			t.Fatal(ce)
		}
		if _, err = f.presence.Deactivate(sid); err != nil {
			t.Fatal(err)
		}
		if err = e.EnqueueRemoveEntity(ctx, actor.ID); err != nil {
			t.Fatal(err)
		}
		if err = players.Release(ctx, char); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNodeburstReleaseSurvivesRelogPG(t *testing.T) {
	ctx := t.Context()
	st, catalog := seededGameStore(t)
	account, err := st.EnsureAccount(ctx, "burst", nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := sim.NewPlayerVitals(25)
	v.MaxMana, v.HP = 44, 10
	raw, _ := json.Marshal(v)
	char, err := st.CreateCharacter(ctx, store.NewCharacter{
		AccountID: account, Name: "Roughsea", Hometown: "Saltwind",
		Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"),
		Vitals: raw, Karma: -50, Advancement: []byte(`{"mana_nodes":{"1":6,"2":6,"512":12},"other":true}`),
		Spells: []store.NewCharacterAbility{{ID: 73, Ability: 80}},
		Items:  []store.NewCharacterItem{{ProtoID: 1008, Qty: 3, Slot: "pack"}, {ProtoID: 1009, Qty: 3, Slot: "pack"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var players *persist.Players
	clk := new(gwTestClock)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: clk, RNG: &gwTestRNG{}, Collision: gwOpenCollision{}, RunGate: gwStaticGate{true}, Spells: catalog.CastProfile,
		AutomaticChanges: func(change sim.PlayerChange) bool { return players.SubmitChange(change) },
		DeathRuntime:     sim.DeathRuntime{NowSeconds: func() int64 { return 42 * 86400 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	saver, err := sim.NewSaver(sim.SaverConfig{Interval: time.Minute, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	players, err = persist.NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	players.Failed = func(tok sim.ChangeToken, err error) { t.Errorf("release %v failed %v", tok, err) }
	cancel, done := runSimOwner(t, e)
	defer stopSimOwner(t, cancel, done)
	boot, err := players.LoadPlayerBootstrap(ctx, char)
	if err != nil {
		t.Fatal(err)
	}
	actor, err := e.EnqueueAddPlayerEntityWithRecovery(ctx, boot)
	if err != nil {
		t.Fatal(err)
	}
	if err = players.Cast(ctx, actor.ID, 0, 73); err != nil {
		t.Fatal(err)
	}
	view, err := e.EnqueuePlayerView(ctx, actor.ID)
	if err != nil || len(view.Durable.Items) != 0 || view.Status.Vitals.Mana != 19 || view.Status.Vitals.MaxMana != 44 {
		t.Fatal(view, err)
	}
	env := &wsFanoutEnv{clk: clk, engine: e}
	// Power 45 modifies the 3000 ms base to 3150 ms at 20 Hz.
	env.pulse(t, 63)
	env.waitTick(t, 63, time.Now().Add(2*time.Second))
	// Wait for the owner's final step before joining the release worker.
	if _, err = e.EnqueuePlayerView(ctx, actor.ID); err != nil && !errors.Is(err, sim.ErrPlayerBusy) {
		t.Fatal(err)
	}
	players.WaitChanges()
	if err = e.EnqueueRemoveEntity(ctx, actor.ID); err != nil {
		t.Fatal(err)
	}
	if err = players.Release(ctx, char); err != nil {
		t.Fatal(err)
	}
	boot, err = players.LoadPlayerBootstrap(ctx, char)
	if err != nil {
		t.Fatal(err)
	}
	state, err := sim.DecodeAdvancement(boot.Durable.Advancement)
	if err != nil || len(state.ManaNodes) != 2 || state.ManaNodes[512] != 12 || state.NodeburstDay == nil || *state.NodeburstDay != 42 || len(boot.Durable.Items) != 0 || boot.Vitals.MaxMana != 38 || boot.Vitals.Mana != 32 || boot.Vitals.HP != 16 {
		t.Fatal(boot.Vitals, string(boot.Durable.Advancement), boot.Durable.Items, err)
	}
}
