package persist

import (
	"context"
	"errors"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
	"time"
)

func TestMobWorkerAmbiguousCommitAndReloadPG(t *testing.T) {
	pool, q := openPG(t)
	ctx := t.Context()
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	killer := pgAccountChar(t, q, "mob-credit", "Hunter")
	pgBootstrapState(t, ctx, pool, killer)
	if _, err = pool.Exec(ctx, `INSERT INTO mob_protos(id,key,level,difficulty,karma,atk,resists,spells,version) VALUES(33,'guard',40,4,0,'{}','{}','{}',1)`); err != nil {
		t.Fatal(err)
	}
	var events []sim.WorldEvent
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{}, WorldEvents: func(ev sim.WorldEvent) { events = append(events, ev) }})
	if err != nil {
		t.Fatal(err)
	}
	saver := mustSaverForPersist(t)
	players, err := NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewMobWorker(players, 1, func(_ sim.MobDefeatToken, err error) { t.Errorf("worker: %v", err) })
	if err != nil {
		t.Fatal(err)
	}
	permit, ok := w.Reserve()
	if !ok {
		t.Fatal("not admitted")
	}
	if _, ok := w.Reserve(); ok {
		t.Fatal("exceeded capacity")
	}
	token := sim.MobDefeatToken{Entity: 101, Operation: permit.Operation}
	req := sim.MobDefeat{Token: token, Killer: sim.CharacterID(killer), Mob: 33, At: 1700000000, Position: world.Vec3{X: 1.0346}, Drops: []sim.LootDrop{{ProtoID: 1002, Qty: 4, Hits: 10}}}
	attempts, deliveries := 0, 0
	w.commit = func(ctx context.Context, r store.MobKill) (store.GroundSnapshot, error) {
		attempts++
		if r.Operation != token.Operation || r.Position.X != 1035 || r.Drops[0].Qty != 4 {
			t.Errorf("request drift %+v", r)
		}
		if attempts == 1 {
			return store.GroundSnapshot{}, errors.New("connection down before begin")
		}
		g, err := st.CommitMobKill(ctx, r)
		if attempts == 2 && err == nil {
			return store.GroundSnapshot{}, errors.New("lost commit response")
		}
		return g, err
	}
	w.complete = func(ctx context.Context, got sim.MobDefeatToken, objects []sim.GroundObject) error {
		deliveries++
		if deliveries == 1 {
			return sim.ErrSimIngressFull
		}
		if got != token || len(objects) != 2 || saver.TrackedCount() != 1 {
			t.Errorf("delivery %v %+v", got, objects)
		}
		return nil
	}
	permit.Submit(req)
	req.Drops[0].Qty = 10
	permit.Submit(req)
	w.Drain()
	if attempts != 3 || deliveries != 2 {
		t.Fatal(attempts, deliveries)
	}
	if _, ok := w.Reserve(); ok {
		t.Fatal("admitted after drain")
	}
	var kills int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM kills").Scan(&kills); err != nil || kills != 1 {
		t.Fatal(kills, err)
	}
	fresh := mustSaverForPersist(t)
	restored, _ := NewPlayers(st, e, fresh, 2)
	if err := restored.LoadGround(ctx, time.Unix(req.At+1, 0)); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Kind != sim.KindGroundItem || events[1].Kind != sim.KindMobCorpse || events[1].Proto != 33 || fresh.TrackedCount() != 1 {
		t.Fatal(events)
	}
}

func TestMobWorkerRejectedCompletionCleansEnrollment(t *testing.T) {
	saver := mustSaverForPersist(t)
	var failed int
	w := &MobWorker{saver: saver, slots: make(chan struct{}, 1), failed: func(token sim.MobDefeatToken, err error) {
		if !errors.Is(err, sim.ErrActionDenied) {
			t.Errorf("failure %v", err)
		}
		failed++
	}}
	w.commit = func(context.Context, store.MobKill) (store.GroundSnapshot, error) {
		return store.GroundSnapshot{Items: []store.GroundItem{{ID: 7}, {ID: 8}}, Mobs: []store.GroundMobCorpse{{ID: 1}}}, nil
	}
	w.complete = func(context.Context, sim.MobDefeatToken, []sim.GroundObject) error { return sim.ErrActionDenied }
	permit, _ := w.Reserve()
	permit.Submit(sim.MobDefeat{Token: sim.MobDefeatToken{Entity: 3, Operation: permit.Operation}, Drops: make([]sim.LootDrop, 2)})
	w.Drain()
	if failed != 1 || saver.TrackedCount() != 0 {
		t.Fatal(failed, saver.TrackedCount())
	}
}
