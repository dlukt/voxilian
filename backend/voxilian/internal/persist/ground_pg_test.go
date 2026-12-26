package persist

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

type liveDeathCollision struct{ captureTestCollision }

func (liveDeathCollision) VolumeFlagsAt(world.Vec3) world.VolumeFlags { return world.KillZone }

type liveDeaths chan sim.DeathCompletedEvent

func (d liveDeaths) OnDeathBegin(sim.DeathBeginEvent)            {}
func (d liveDeaths) OnDeathCompleted(ev sim.DeathCompletedEvent) { d <- ev }

func TestDeathPublishesMaterializedGroundPG(t *testing.T) {
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, stale := range []bool{false, true} {
		name := "Success"
		if stale {
			name = "Stale"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			victim := pgAccountChar(t, q, name, name)
			pgBootstrapState(t, ctx, pool, victim)
			killer := pgAccountChar(t, q, "killer"+name, "Killer"+name)
			pgBootstrapState(t, ctx, pool, killer)
			if _, err := pool.Exec(ctx, "UPDATE item_locations SET slot='pack' WHERE kind=0"); err != nil {
				t.Fatal(err)
			}
			var executor *DeathExecutor
			now := time.Now().Unix() - 3 // Owner sampled before the database transaction.
			// Another corpse of the same victim at this exact position and
			// expiry must never be published instead of the committed row.
			expiry := time.Unix(now, 0).Add(time.Duration(sim.PlayerCorpseDecomposeMs) * time.Millisecond)
			if _, err := pool.Exec(ctx, `INSERT INTO corpses(character_id,pos_x,pos_y,pos_z,expires_at) VALUES ($1,400500,-1000,-300250,$2)`, victim, expiry); err != nil {
				t.Fatal(err)
			}
			ground := make(chan sim.WorldEvent, 8)
			deaths := make(liveDeaths, 1)
			failed := make(chan sim.DeathAttemptToken, 1)
			e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
				Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{},
				WorldEvents: func(ev sim.WorldEvent) { ground <- ev }, Death: deaths, DeathRuntime: sim.DeathRuntime{Cost: 90, NowSeconds: func() int64 { return now }, Underworld: world.Vec3{X: 512}, Reserve: func() (sim.ImmediateDeathWorkReservation, error) { return executor.ReserveImmediateDeath() }},
			})
			if err != nil {
				t.Fatal(err)
			}
			saver := mustSaverForPersist(t)
			players, err := NewPlayers(st, e, saver, 2)
			if err != nil {
				t.Fatal(err)
			}
			load := func(id int64) sim.EntityID {
				boot, err := players.LoadPlayerBootstrap(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				snap, err := e.AddPlayerEntityWithRecovery(boot)
				if err != nil {
					t.Fatal(err)
				}
				return snap.ID
			}
			a, b := load(killer), load(victim)
			if _, _, err := e.PlayerLoseHealth(b, 19, false); err != nil {
				t.Fatal(err)
			}
			if stale {
				if _, err := pool.Exec(ctx, "UPDATE characters SET revision=revision+1 WHERE id=$1", victim); err != nil {
					t.Fatal(err)
				}
			}
			executor, _ = startExecutor(t, DeathExecutorConfig{Store: st, Saver: saver, Sink: e, Workers: 1, QueueCapacity: 1, Materialized: players.MaterializeDeath, Failed: func(ctx context.Context, token sim.DeathAttemptToken, err error) {
				if fenceErr := players.FenceDeath(ctx, token); fenceErr != nil {
					t.Errorf("fence: %v", fenceErr)
				}
				t.Logf("death outcome: %v", err)
				failed <- token
			}})
			done := make(chan error, 1)
			go func() { done <- e.Run(ctx) }()
			defer func() { cancel(); <-done }()
			for {
				_, err = e.EnqueuePlayerView(ctx, b)
				if !errors.Is(err, sim.ErrEngineNotRunning) {
					break
				}
				if ctx.Err() != nil {
					t.Fatal(ctx.Err())
				}
				runtime.Gosched()
			}
			if err != nil {
				t.Fatal(err)
			}
			r, err := e.EnqueuePlayerAttack(ctx, a, b)
			if err != nil || !r.Killed {
				t.Fatalf("attack %+v %v", r, err)
			}
			select {
			case ev := <-deaths:
				if stale || ev.Token != r.Token || ev.Snapshot.Position.X != 512 {
					t.Fatalf("completion %+v", ev)
				}
				if len(ground) != 3 {
					t.Fatalf("published %d ground objects", len(ground))
				}
				for _, kind := range []uint8{sim.KindGroundItem, sim.KindGroundItem, sim.KindCorpse} {
					if o := <-ground; o.Kind != kind || o.Position.X != 400.5 || o.Position.Y != -1 || o.Position.Z != -300.25 {
						t.Fatal(o)
					}
				}
			case tok := <-failed:
				if !stale || tok != r.Token || len(ground) > 0 {
					t.Fatalf("unexpected failure %+v", tok)
				}
				if _, err := e.EnqueuePlayerView(ctx, b); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
					t.Fatalf("unfenced %v", err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			for _, pair := range []struct {
				id  sim.EntityID
				cid int64
			}{{a, killer}, {b, victim}} {
				if err := e.EnqueueRemoveEntity(ctx, pair.id); err != nil {
					t.Fatal(err)
				}
				if err := players.Release(ctx, pair.cid); err != nil {
					t.Fatal(err)
				}
			}
			if !stale {
				restartSaver := mustSaverForPersist(t)
				restart, err := NewPlayers(st, mustSimEngine(t), restartSaver, 1)
				if err != nil {
					t.Fatal(err)
				}
				if err := restart.LoadGround(ctx, time.Unix(now, 0)); err != nil {
					t.Fatal(err)
				}
				if restartSaver.TrackedCount() != 3 {
					t.Fatalf("restart ground items=%d", restartSaver.TrackedCount())
				}
			}
			if stale && saver.TrackedCount() != 0 || !stale && saver.TrackedCount() != 3 {
				t.Fatalf("keys after logout %d", saver.TrackedCount())
			}
		})
	}
}

func TestRecoveredCorpseProjection(t *testing.T) {
	req := store.DeathEntryRequest{Character: store.CharacterSnapshot{ID: 99}, DeathTimeSeconds: 1200, CorpseLifetime: time.Minute}
	first := store.GroundCorpse{ID: 1, VictimID: 99, CreatedAt: time.Unix(1210, 0), ExpiresAt: time.Unix(1260, 0)}
	second := first
	second.ID = 2
	rows := []store.GroundCorpse{first, second}
	if got, err := committedCorpses(req, 2, rows); err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Fatal(got, err)
	}
	if got, err := committedCorpses(req, 0, rows); err != nil || len(got) != 0 {
		t.Fatal("expired reference", got, err)
	}
	req.NewbieHomeRespawn = true
	if _, err := committedCorpses(req, 0, rows); err == nil {
		t.Fatal("ambiguous direct-home placement")
	}
	rows[0].ExpiresAt = time.Unix(1259, 0)
	if got, err := committedCorpses(req, 0, rows); err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Fatal(got, err)
	}
}
