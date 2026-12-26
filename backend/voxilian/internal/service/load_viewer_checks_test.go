//go:build unix

package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestLoadViewerBindings(t *testing.T) {
	a, b := viewerStart(0), viewerStart(1)
	player := func(h uint32, p proto.Position) proto.EntityEntry {
		return proto.EntityEntry{Kind: sim.KindPlayer, Entity: h, Pos: p}
	}
	v := loadtest.View{Entities: map[uint32]proto.EntityEntry{1: player(1, loadStart(0)), 2: player(2, a), 3: player(3, b)}}
	handles, ok := viewerHandles(v, 2)
	if !ok || len(handles) != 2 || handles[0] != 2 || handles[1] != 3 {
		t.Fatal(handles)
	}
	if retiredViewers(v, handles) {
		t.Fatal("visible actors retired")
	}
	delete(v.Entities, 2)
	if _, ok := viewerHandles(v, 2); ok {
		t.Fatal("partial peer set")
	}
	v.Entities[4] = player(4, b)
	if _, ok := viewerHandles(v, 2); ok {
		t.Fatal("duplicate position")
	}
	delete(v.Entities, 3)
	if retiredViewers(v, handles) {
		t.Fatal("viewer still bound")
	}
	delete(v.Entities, 4)
	if !retiredViewers(v, handles) {
		t.Fatal("visitors remain")
	}
	v.Entities[3] = player(3, loadStart(1))
	if retiredViewers(v, handles) {
		t.Fatal("recycled handle")
	}
}

func TestViewerRoundTripPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LOAD_DRILL") != "1" {
		t.Skip("requires live viewer drill")
	}
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		t.Run(modeLabel(mode), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			g := prepareWithViewers(t, ctx, mode, 12, 3, 2)
			p := g.game.start(t)
			defer g.close()
			g.join(t, ctx, p, 0, g.active, 12)
			g.checkEntry(t, p)
			if err := g.arm(ctx); err != nil {
				t.Fatal(err)
			}
			g.join(t, ctx, p, g.active, len(g.actors), 3)
			prior := g.checkViewers(t, p, nil)
			stage := g.playDuring(t, ctx, p, 8*time.Second, func() {
				g.disconnectViewers()
				g.checkDepartures(t, p, prior)
				g.join(t, ctx, p, g.active, len(g.actors), 3)
				g.checkViewers(t, p, prior)
			})
			if stage.Activity.Walkers != 7 || stage.Activity.Moving != 7 || stage.Activity.Movement.Attempted != 7*32 || stage.Activity.Transfers != 4 || stage.Activity.Balances != 2 || stage.Server.Counters["voxilian_ws_frames_total/out/219"] != 3 {
				t.Fatal("missing progress", stage.Activity)
			}
			if bad := stage.Server.RecoveryFailures(len(g.actors), 3, ""); len(bad) > 0 {
				t.Fatal(bad)
			}
			g.drain(t, p)
			r, err := g.reconcile(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = r.check(len(g.actors), stage.Activity); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestViewerPositions(t *testing.T) {
	for _, info := range []world.Info{{Mode: world.ModeClassic, Version: world.Version}, {Mode: world.ModeProcedural, Version: world.Version, Seed: 257}} {
		w, err := world.Load("../../world.toml", "../../seed/world", info)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[proto.Position]bool{}
		for i := range 64 {
			v := viewerStart(i)
			p := world.Vec3{X: float64(v.X) / 1000, Z: float64(v.Z) / 1000}
			_, gate := w.PortalAt(p)
			if seen[v] || gate || w.SolidAt(p) || p.X >= -16 && p.X <= 16 && p.Z >= -16 && p.Z <= 16 {
				t.Errorf("mode %d invalid viewer %d at %v", info.Mode, i, v)
			}
			seen[v] = true
		}
	}
}
