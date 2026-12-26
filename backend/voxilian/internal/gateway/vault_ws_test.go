package gateway

import (
	"context"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestVaultAoiSwapWS(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	e := newWorldWSFanoutEnv(t, &multiChars{byAccount: map[int64]int64{11: 500}}, DefaultOutboundPolicy(), w)
	e.runtime.SetPlayerBootstrapLoader(PlayerBootstrapLoaderFunc(func(_ context.Context, id int64) (sim.PlayerRecoveryBootstrap, error) {
		v, _ := sim.NewPlayerVitals(25)
		return sim.PlayerRecoveryBootstrap{Name: "Walker", CharacterID: sim.CharacterID(id), Position: world.Vec3{X: -84.8}, Vitals: v, RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveStamina: 25, EffectiveMysticism: 25, RestRecoveryMultiplier: 1}, Durable: sim.PlayerDurableState{Advancement: []byte("{}")}}, nil
	}))
	// Both sentries are within the unfiltered neighborhood at the
	// landing. The one in the surface district must be removed.
	e.source.put(EntityPresentation{EntityID: 9001, Kind: 3, Proto: 8, Position: world.Vec3{X: -175}})
	e.source.put(EntityPresentation{EntityID: 9002, Kind: 3, Proto: 9, Position: world.Vec3{X: -221}})
	sid, conn, r := e.connect(t, 11, "vault-road")
	eventually(t, "surface entrance", func() bool { return r.count(proto.OpcodeWorldReady) == 1 && r.count(proto.OpcodeEntityCreate) >= 2 })
	start, err := e.presence.Snapshot(sid)
	if err != nil {
		t.Fatal(err)
	}
	road, ok, err := e.presence.VisibleHandle(sid, 9001)
	if err != nil || !ok {
		t.Fatal(road, err)
	}
	if _, ok, _ := e.presence.VisibleHandle(sid, 9002); ok {
		t.Fatal("visible before arrival")
	}
	e.sendMove102(t, conn, 1, 77, sim.MoveDirLeft, 0)
	eventually(t, "west input admitted", func() bool { return e.ingress.lastMove.Load() == 77 })
	// Stop on the exact landing tick. Pumping until the independent
	// network writer runs could walk the player out of the next cell.
	e.pulse(t, 2) // 0.2 m at 0.175 m per tick
	eventually(t, "arrival", func() bool {
		now, err := e.presence.Snapshot(sid)
		return err == nil && w.InteriorAt(now.CenterCell) == 1
	})
	eventually(t, "visible vault sentry", func() bool { return r.count(proto.OpcodeEntityCreate) >= 3 && r.count(proto.OpcodeEntityRemove) > 0 })
	here, err := e.presence.Snapshot(sid)
	if err != nil || here.EntityID != start.EntityID || len(here.Cells) >= AOICellCount {
		t.Fatal(here, err)
	}
	for _, c := range here.Cells {
		if w.InteriorAt(c) != 1 {
			t.Fatal("mixed subscription", c)
		}
	}
	if _, ok, _ = e.presence.VisibleHandle(sid, 9001); ok {
		t.Fatal("stale surface handle")
	}
	if h, ok, err := e.presence.VisibleHandle(sid, 9002); !ok || h == road || err != nil {
		t.Fatal(h, err)
	}
	if h, ok, _ := e.presence.VisibleHandle(sid, start.EntityID); !ok || h != 1 {
		t.Fatal("local handle", h)
	}
	if r.of(proto.OpcodeEntityRemove)[0].decodeEntityRemove(t).Entity != uint32(road) {
		t.Fatal("wrong removal")
	}
	e.sendMove102(t, conn, 2, 78, sim.MoveDirRight, 0)
	eventually(t, "east input admitted", func() bool { return e.ingress.lastMove.Load() == 78 })
	e.pulse(t, 46) // 8 m to the return gate at the same walking speed
	eventually(t, "back to the road", func() bool {
		now, err := e.presence.Snapshot(sid)
		return err == nil && w.InteriorAt(now.CenterCell) == 0
	})
	eventually(t, "vault sentry removed", func() bool { return r.count(proto.OpcodeEntityRemove) == 2 && r.count(proto.OpcodeEntityCreate) == 4 })
	v, err := e.engine.EnqueuePlayerView(t.Context(), start.EntityID)
	if err != nil || v.Entity.Position != (world.Vec3{X: -80}) || v.Entity.LastProcessedInputSeq != 78 {
		t.Fatal(v.Entity, err)
	}
	if r.isClosed() || r.count(proto.OpcodeWorldReady) != 1 {
		t.Fatal(r.trace())
	}
	if h, ok, _ := e.presence.VisibleHandle(sid, start.EntityID); !ok || h != 1 {
		t.Fatal("local handle changed on return")
	}
	if _, ok, _ := e.presence.VisibleHandle(sid, 9002); ok {
		t.Fatal("stale vault handle")
	}
	if h, ok, _ := e.presence.VisibleHandle(sid, 9001); !ok || h == road {
		t.Fatal("missing or reused road handle", h)
	}
}

func TestDistrictSubscriptionsOnActivationAndSwap(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewWorldPresenceRegistry(testPolicy(), w)
	if err != nil {
		t.Fatal(err)
	}
	surface, vault := world.CellCoord{X: -6}, world.CellCoord{X: -7}
	p, err := r.Activate(1, 1, 1, surface, worldRuntimeBase)
	if err != nil || len(p.Cells) != 28 || !isSortedCells(p.Cells) || len(r.Subscribers(vault)) != 0 || len(r.Subscribers(surface)) != 1 {
		t.Fatal("mixed activation", p, err)
	}
	d, err := r.UpdateCenter(1, vault)
	if err != nil || len(d.Entered) != 28 || len(d.Exited) != 28 || !isSortedCells(d.Entered) || !isSortedCells(d.Exited) || len(r.Subscribers(vault)) != 1 || len(r.Subscribers(surface)) != 0 {
		t.Fatal(d, err)
	}
}
