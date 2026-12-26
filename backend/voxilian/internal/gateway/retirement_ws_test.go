package gateway

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestWorldRetirementWS(t *testing.T) {
	const sub = "world-exit"
	g := newStreamJourney(t, world.Info{Mode: world.ModeProcedural, Version: 1, Seed: 125}, sub, ServerDeps{})
	g.gate.fired.Store(true)
	ctx := t.Context()
	db, err := pgx.Connect(ctx, g.dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if _, err = db.Exec(ctx, "UPDATE characters SET vitals=jsonb_set(vitals,'{mana}','1') WHERE id=$1", g.character); err != nil {
		t.Fatal(err)
	}
	view := func(sid session.ID) sim.PlayerView {
		t.Helper()
		snap, err := g.presence.Snapshot(sid)
		if err != nil {
			t.Fatal(err)
		}
		v, err := g.engine.EnqueuePlayerView(ctx, snap.EntityID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	await := func(sid session.ID, rec *wsRecorder) sim.PlayerView {
		t.Helper()
		g.drain(t, rec, func() bool { return rec.count(proto.OpcodeStatGroup) >= 2 })
		eventually(t, "owner active", func() bool {
			snap, err := g.presence.Snapshot(sid)
			if err != nil {
				return false
			}
			_, err = g.engine.EnqueuePlayerView(ctx, snap.EntityID)
			return err == nil
		})
		return view(sid)
	}
	verify := func(v sim.PlayerView, revision int64) {
		t.Helper()
		r, err := g.store.LoadPlayerBootstrapRecovery(ctx, g.character)
		if err != nil {
			t.Fatal(err)
		}
		var vitals sim.PlayerVitals
		if err = json.Unmarshal(r.Vitals, &vitals); err != nil {
			t.Fatal(err)
		}
		x, err := persist.MetersToStoreMillimeters(v.Entity.Position.X)
		if err != nil || r.PosX != x || r.ExpectedRevision != revision || r.Flags != v.Durable.Flags || vitals != v.Status.DurableVitals() || len(r.Items) != len(v.Durable.Items) || len(r.Items) < 2 {
			t.Fatalf("want revision %d at %d with %+v, recovered %d at %d with %+v and %d items: %v", revision, x, v.Status.Vitals, r.ExpectedRevision, r.PosX, vitals, len(r.Items), err)
		}
	}
	restore := func(before, after sim.PlayerView) {
		t.Helper()
		if before.Entity.ID == after.Entity.ID || before.Status.DurableVitals() != after.Status.DurableVitals() || !reflect.DeepEqual(before.Durable.Items, after.Durable.Items) || before.Durable.Flags != after.Durable.Flags || math.Abs(before.Entity.Position.X-after.Entity.Position.X) > .00051 {
			t.Fatalf("before %+v / %+v after %+v / %+v", before.Entity, before.Status, after.Entity, after.Status)
		}
	}
	sid, c, rec := g.connect(t, g.account, sub)
	start := await(sid, rec)
	if start.Status.Vitals.Mana != 1 {
		t.Fatal(start.Status)
	}
	g.tickUntil(t, 1220, "automatic mana recovery", func() bool { return view(sid).Status.Vitals.Mana > 1 })
	g.sendMove102(t, c, 1, 71, sim.MoveDirRight, 0)
	eventually(t, "movement", func() bool { return g.ingress.lastMove.Load() == 71 })
	want := g.engine.CurrentTick() + 8
	g.pulse(t, 8)
	g.waitTick(t, want, time.Now().Add(5*time.Second))
	moved := view(sid)
	if moved.Entity.Position.X <= start.Entity.Position.X {
		t.Fatal(moved.Entity)
	}
	second, b, rec2 := g.connect(t, g.account, sub)
	reentered := await(second, rec2)
	verify(moved, 1)
	restore(moved, reentered)
	eventually(t, "first session retired", func() bool { _, ok := g.reg.Get(sid); return !ok })
	if _, err := g.engine.EnqueuePersonalAction(ctx, reentered.Entity.ID, sim.PersonalAction{Kind: sim.ToggleSafety}); err != nil {
		t.Fatal(err)
	}
	saved := view(second)
	sendIntent(t, b, proto.OpcodeLeaveWorld, 1, proto.LeaveWorld{}.Encode)
	eventually(t, "left world", func() bool {
		s, ok := g.reg.Get(second)
		return ok && s.State == session.StateAuthenticated && !s.HasCharacter
	})
	verify(saved, 2)
	_ = b.CloseNow()
	g.checkRetired(t, second)
	third, d, rec3 := g.connect(t, g.account, sub)
	restore(saved, await(third, rec3))
	g.sendMove102(t, d, 1, 88, sim.MoveDirRight, 0)
	eventually(t, "last movement", func() bool { return g.ingress.lastMove.Load() == 88 })
	want = g.engine.CurrentTick() + 4
	g.pulse(t, 4)
	g.waitTick(t, want, time.Now().Add(5*time.Second))
	final := view(third)
	_ = d.CloseNow()
	g.checkRetired(t, third)
	verify(final, 3)
	fourth, f, rec4 := g.connect(t, g.account, sub)
	restore(final, await(fourth, rec4))
	_ = f.CloseNow()
	g.checkRetired(t, fourth)
}
