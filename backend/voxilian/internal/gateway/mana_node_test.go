package gateway

import (
	"encoding/json"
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
