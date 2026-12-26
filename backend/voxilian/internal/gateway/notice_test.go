package gateway

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestPrivateSpokenSpellsReachOnlyCurrentController(t *testing.T) {
	f := newFanoutFixture(t, 20)
	clk := new(gwTestClock)
	ctx := t.Context()
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: clk, RNG: &gwTestRNG{}, Collision: gwOpenCollision{}, RunGate: gwStaticGate{true}, Notice: f.fanout.OnNotice,
		TravelSites: []world.TravelSite{{Name: "Saltwind"}, {Name: "Bellmarsh", Position: world.Vec3{X: 33}}},
		Spells: func(id uint16) (sim.SpellProfile, bool) {
			return sim.SpellProfile{ID: 169, Level: 6, School: 5, Effect: "elusion", Mana: 1, Target: "self"}, id == 169
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cancel, done := runSimOwner(t, e)
	defer stopSimOwner(t, cancel, done)
	var ids []session.ID
	var speaker sim.EntityID
	for i := range 2 {
		sid := f.addSession(DefaultOutboundPolicy())
		ids = append(ids, sid)
		v, _ := sim.NewPlayerVitals(25)
		actor, err := e.EnqueueAddPlayerEntityWithRecovery(ctx, sim.PlayerRecoveryBootstrap{CharacterID: sim.CharacterID(7 + i), Vitals: v,
			Combat:        sim.CombatAttributes{Might: 25, Aim: 25, Agility: 25, Intellect: 25},
			RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveStamina: 25, EffectiveMysticism: 25, RestRecoveryMultiplier: 1},
			Durable:       sim.PlayerDurableState{Advancement: []byte("{}"), Spells: []sim.PlayerAbilityState{{ID: 169, Ability: 80}}}})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			speaker = actor.ID
		}
		f.activate(sid, int64(7+i), actor.ID, actor.Cell)
		f.source.put(EntityPresentation{EntityID: actor.ID, Kind: sim.KindPlayer})
		f.bootstrap(sid)
	}
	h := &PersonalHandler{Sim: e, Fanout: f.fanout, Muted: func(context.Context, int64) (bool, error) { return false, nil }}
	env := &wsFanoutEnv{clk: clk, engine: e}
	for _, answer := range []string{"unknown", "", "bellmarsh"} {
		plan, err := e.EnqueueBeginCast(ctx, speaker, 0, 169)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.EnqueueFinishPlayerChange(ctx, plan.Change.Token, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if answer != "" {
			enc := proto.NewEncoder()
			proto.Say{Channel: 1, Text: answer}.Encode(enc)
			raw, err := enc.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			if err = h.Handle(ctx, ids[0], proto.Header{Opcode: 117}, proto.NewDecoder(raw), nil); err != nil {
				t.Fatal(err)
			}
		}
		ticks := 40
		if answer == "" {
			ticks = 600
		}
		end := e.CurrentTick() + uint32(ticks)
		env.pulse(t, ticks)
		env.waitTick(t, end, time.Now().Add(2*time.Second))
	}
	view, err := e.EnqueuePlayerView(ctx, speaker)
	if err != nil || view.Entity.Position.X != 33 {
		t.Fatal(view, err)
	}
	replies := callsFor(f.prods[ids[0]], 209)
	if len(replies) != 6 || len(callsFor(f.prods[ids[1]], 209)) != 0 {
		t.Fatal(replies)
	}
	for i, c := range replies {
		msg, err := proto.DecodeSaid(proto.NewDecoder(c.payload))
		if err != nil || msg.From != 1 || msg.Channel != 0 || i%2 == 0 && !strings.Contains(msg.Text, "Bellmarsh") {
			t.Fatal(i, msg, err)
		}
	}
	if _, err = f.presence.Deactivate(ids[0]); err != nil {
		t.Fatal(err)
	}
	f.fanout.OnNotice(speaker, "late")
	if len(callsFor(f.prods[ids[0]], 209)) != 6 {
		t.Fatal("notice reached disconnected session")
	}
}
