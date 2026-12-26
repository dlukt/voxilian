package persist

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestCommittedCastCostsPG(t *testing.T) {
	ctx := t.Context()
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                string
		cost                []sim.ReagentCost
		roll                uint64
		mana, first, second int
	}{
		{"zero", nil, 0, 14, 3, 500},
		{"one", []sim.ReagentCost{{ProtoID: 1002, Qty: 7}}, 0, 14, 3, 493},
		{"two", []sim.ReagentCost{{ProtoID: 1002, Qty: 7}, {ProtoID: 1001, Qty: 1}}, 0, 14, 2, 493},
		{"failed", []sim.ReagentCost{{ProtoID: 1001, Qty: 1}}, 98, 17, 3, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cid := pgAccountChar(t, q, tc.name, tc.name)
			pgBootstrapState(t, ctx, pool, cid)
			if _, err := pool.Exec(ctx, "UPDATE item_locations SET slot='pack' WHERE character_id=$1 AND kind=0", cid); err != nil {
				t.Fatal(err)
			}
			e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
				Clock: captureTestClock{}, RNG: &captureTestRNG{v: tc.roll}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{},
				Spells: func(id uint16) (sim.SpellProfile, bool) {
					return sim.SpellProfile{ID: 1, School: 1, Level: 1, Mana: 6, Exertion: 2, CastMS: 9000, Range: 10, Effect: "heal", Min: 1, Max: 5, Reagents: tc.cost}, id == 1
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			service, err := NewPlayers(st, e, mustSaverForPersist(t), 1)
			if err != nil {
				t.Fatal(err)
			}
			boot, err := service.LoadPlayerBootstrap(ctx, cid)
			if err != nil {
				t.Fatal(err)
			}
			snap, err := e.AddPlayerEntityWithRecovery(boot)
			if err != nil {
				t.Fatal(err)
			}
			run, cancel := context.WithCancel(ctx)
			done := make(chan error, 1)
			go func() { done <- e.Run(run) }()
			defer func() { cancel(); <-done }()
			until := time.Now().Add(time.Second)
			for {
				_, err = e.EnqueuePlayerView(ctx, snap.ID)
				if !errors.Is(err, sim.ErrEngineNotRunning) {
					break
				}
				if time.Now().After(until) {
					t.Fatal("owner did not start")
				}
				runtime.Gosched()
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := service.Cast(ctx, snap.ID, 0, 1); err != nil {
				t.Fatal(err)
			}
			if err := e.EnqueueRemoveEntity(ctx, snap.ID); err != nil {
				t.Fatal(err)
			}
			if err := service.Release(ctx, cid); err != nil {
				t.Fatal(err)
			}
			loaded, err := service.LoadPlayerBootstrap(ctx, cid)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Vitals.Mana != tc.mana || len(loaded.Durable.Items) != 2 || int(loaded.Durable.Items[0].Qty) != tc.first || int(loaded.Durable.Items[1].Qty) != tc.second {
				t.Fatalf("reload: %+v %+v", loaded.Vitals, loaded.Durable.Items)
			}
			if err := service.Release(ctx, cid); err != nil {
				t.Fatal(err)
			}
		})
	}
}
