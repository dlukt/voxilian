package gateway

import (
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestStreamedMovementAndRelocation(t *testing.T) {
	f, live := newLiveFanout(t)
	sid := f.addSession(DefaultOutboundPolicy())
	p := f.prods[sid]
	defer p.StopOutbound("done")
	b := entryPreview()
	b.View.Status.Vitals, _ = sim.NewPlayerVitals(10)
	live.OnWorldEvent(sim.WorldEvent{Entity: 40, Kind: sim.KindNPC, Proto: 2022, Position: world.Vec3{X: 130}})
	live.OnWorldEvent(sim.WorldEvent{Entity: 41, Kind: sim.KindGroundItem, Proto: 3, Position: world.Vec3{X: -90}})
	plan, err := live.presence.prepareBaseline(b, live.Index, live.shops.Load())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.presence.activateBaseline(sid, plan, worldRuntimeBase); err != nil {
		t.Fatal(err)
	}
	if err = live.BootstrapSession(t.Context(), sid); err != nil {
		t.Fatal(err)
	}
	move := func(tick uint32, x float64, remap bool) {
		live.OnMovement(sim.MovementUpdate{EntityID: 99, Tick: tick, Position: world.Vec3{X: x}, Remapped: remap, LastProcessedInputSeq: tick + 10})
		f.drainPump()
	}
	move(1, 30, false)
	move(2, 33, false)
	if len(callsFor(p, proto.OpcodeCellSnapshot)) != 7 || len(callsFor(p, proto.OpcodeShopList)) != 1 || len(callsFor(p, proto.OpcodeEntityCreate)) != 0 || len(callsFor(p, proto.OpcodeEntityRemove)) != 1 {
		t.Fatal("walk", p.opcodes())
	}
	if len(callsFor(p, proto.OpcodeEntityMove)) != 1 {
		t.Fatal("ordinary stride", p.opcodes())
	}
	if h, ok, _ := f.presence.VisibleHandle(sid, 40); !ok || h != 3 {
		t.Fatal(h, ok)
	}
	live.OnCombatEvent(sim.CombatEvent{Effect: sim.EffectHit, Source: 99, Target: 40})
	if len(callsFor(p, proto.OpcodeEffect)) != 1 {
		t.Fatal("unaddressable vendor")
	}
	move(3, 34, false)
	move(4, 650, true)
	check := func(total, cells int, x int32, anchor uint32) {
		t.Helper()
		moves := callsFor(p, proto.OpcodeEntityMove)
		frames := callsFor(p, proto.OpcodeCellSnapshot)
		if len(moves) != total || len(frames) != cells {
			t.Fatal(len(moves), len(frames), p.opcodes())
		}
		last := decodeMove(t, moves[total-1].payload)
		if last.Pos.X != x || last.LastProcessedInputSeq != anchor || last.Entity != 1 {
			t.Fatal(last)
		}
		count := 0
		for _, fr := range frames[len(frames)-49:] {
			m, err := proto.DecodeCellSnapshot(proto.NewDecoder(fr.payload))
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range m.Entities {
				if row.Entity == 1 {
					if row.Pos.X != x {
						t.Fatal("wrong owner position", row)
					}
					count++
				}
			}
		}
		if count != 1 {
			t.Fatal("owner count", count)
		}
	}
	check(3, 56, 650000, 14)
	if _, ok := f.presence.ResolveHandle(sid, 3); ok {
		t.Fatal("vendor still active")
	}
	live.OnCombatEvent(sim.CombatEvent{Effect: sim.EffectHit, Source: 99, Target: 40})
	if len(callsFor(p, proto.OpcodeEffect)) != 1 {
		t.Fatal("distant effect")
	}
	death := mustDeathRuntime(t, f)
	death.OnDeathCompleted(completedEv(99, 3001, 5, world.Vec3{}))
	check(4, 105, 0, 0)
	if h, ok, _ := f.presence.VisibleHandle(sid, 41); !ok || h <= 3 {
		t.Fatal(h, ok)
	}
	if got := p.opcodes(); got[len(got)-1] != proto.OpcodeRespawn {
		t.Fatal(got)
	}
	f.move(99, world.Vec3{X: 690}, 0, 0, 4, 14)
	f.drainPump()
	check(4, 105, 0, 0)
}
