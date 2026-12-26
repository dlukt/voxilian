package persist

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestSweepAllRootsOneTransactionPG(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{true: "reject second pickup", false: "commit"}[fail], func(t *testing.T) {
			pool, q := openPG(t)
			st, err := store.New(pool, nil)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			char := pgAccountChar(t, q, "sweep", "Tidepool")
			bag, coins := pgBootstrapState(t, ctx, pool, char)
			if _, err = pool.Exec(ctx, `UPDATE item_protos SET kind=8 WHERE id=1001;
       UPDATE item_locations SET slot='pack' WHERE kind=0;`); err != nil {
				t.Fatal(err)
			}
			var players *Players
			e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
				RNG: &captureTestRNG{}, Clock: captureTestClock{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{},
				DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return 100 }},
				Spells: func(id uint16) (sim.SpellProfile, bool) {
					return sim.SpellProfile{ID: 1, Effect: "sweep", School: 4, Level: 1, Target: "ground", Range: 3, Mana: 1}, id == 1
				},
				AutomaticTransfers: func(tr sim.Transfer) bool { return players.SubmitTransfer(tr) },
			})
			if err != nil {
				t.Fatal(err)
			}
			players, err = NewPlayers(st, e, mustSaverForPersist(t), 2)
			if err != nil {
				t.Fatal(err)
			}
			var fenced bool
			players.TransferFailed = func(tr sim.Transfer, reason error) { fenced = errors.Is(reason, sim.ErrPlayerRecoveryRequired) }
			boot, err := players.LoadPlayerBootstrap(ctx, char)
			if err != nil {
				t.Fatal(err)
			}
			ent, err := e.AddPlayerEntityWithRecovery(boot)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- e.Run(ctx) }()
			defer func() { cancel(); <-done }()
			for {
				_, err = e.EnqueuePlayerView(ctx, ent.ID)
				if !errors.Is(err, sim.ErrEngineNotRunning) {
					break
				}
				runtime.Gosched()
			}
			for _, id := range []int64{bag, coins} {
				if err = players.MoveItem(ctx, sim.ItemAction{Kind: sim.DropItem, Actor: ent.ID, Item: id}); err != nil {
					t.Fatal(err)
				}
			}
			if fail {
				// Reject the second ledger row after the first root has moved.
				_, err = pool.Exec(ctx, fmt.Sprintf(`ALTER TABLE ledger ADD CONSTRAINT reject_coins CHECK(kind<>3 OR item_id<>%d)`, coins))
				if err != nil {
					t.Fatal(coins, err)
				}
			}
			if err = players.Cast(ctx, ent.ID, 0, 1); err != nil {
				t.Fatal(err)
			}
			players.WaitTransfers()
			var count, rev, qty int
			if err = pool.QueryRow(ctx, `SELECT count(*),coalesce(sum(qty),0) FROM ledger WHERE kind=3`).Scan(&count, &qty); err != nil {
				t.Fatal(err)
			}
			if err = pool.QueryRow(ctx, `SELECT sum(revision) FROM item_instances WHERE id IN ($1,$2)`, bag, coins).Scan(&rev); err != nil {
				t.Fatal(err)
			}
			loaded, err := st.LoadPlayerBootstrapRecovery(ctx, char)
			if err != nil {
				t.Fatal(err)
			}
			if fail {
				if !fenced || count != 0 || qty != 0 || rev != 2 || len(loaded.Items) != 0 || len(loaded.Contents) != 0 {
					t.Fatal(fenced, count, qty, rev, loaded)
				}
				var left int
				if err = pool.QueryRow(ctx, `SELECT count(*) FROM item_locations WHERE item_id IN ($1,$2) AND character_id IS NULL`, bag, coins).Scan(&left); err != nil || left != 2 {
					t.Fatal(left, err)
				}
			} else if fenced || count != 2 || qty != 503 || rev != 4 || len(loaded.Items) != 2 || len(loaded.Contents) != 1 {
				t.Fatal(fenced, count, qty, rev, loaded)
			}
		})
	}
}
