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

func TestHuntAndRecoverPG(t *testing.T) {
	t.Run("Melee", func(t *testing.T) { huntAndRecoverPG(t, false) })
	t.Run("Spell", func(t *testing.T) { huntAndRecoverPG(t, true) })
}
func huntAndRecoverPG(t *testing.T, cast bool) {
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	id := pgAccountChar(t, q, "hunt", "Hunter")
	pgBootstrapState(t, ctx, pool, id)
	if _, err = pool.Exec(ctx, `UPDATE item_locations SET slot='pack' WHERE kind=0;
 INSERT INTO mob_protos(id,key,level,difficulty,karma,atk,resists,spells,version) VALUES(33,'guard',1,1,0,'{}','{}','{}',1)`); err != nil {
		t.Fatal(err)
	}
	var worker *MobWorker
	now := time.Now().Unix()
	events := make(chan sim.WorldEvent, 8)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Spells: func(id uint16) (sim.SpellProfile, bool) {
			return sim.SpellProfile{ID: 1, School: 4, Level: 1, Range: 10, Min: 10, Max: 10, Effect: "attack", Harmful: true, Mana: 5, Reagents: []sim.ReagentCost{{ProtoID: 1002, Qty: 1}}}, id == 1
		},
		Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{},
		WorldEvents: func(ev sim.WorldEvent) { events <- ev }, DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return now }},
		MobKills: func() (sim.MobPermit, bool) { return worker.Reserve() },
	})
	if err != nil {
		t.Fatal(err)
	}
	saver := mustSaverForPersist(t)
	players, err := NewPlayers(st, e, saver, 2)
	if err != nil {
		t.Fatal(err)
	}
	worker, err = NewMobWorker(players, 1, func(_ sim.MobDefeatToken, err error) { t.Errorf("mob worker: %v", err) })
	if err != nil {
		t.Fatal(err)
	}
	boot, err := players.LoadPlayerBootstrap(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	pos := snap.Position
	pos.X++
	m := sim.MobProfile{ID: 33, Level: 1, Difficulty: 1, Spawns: []sim.SpawnDisc{{Center: pos, Count: 1, Respawn: 60}}, LootTID: "tid_hunt", Loot: []sim.LootEntry{{Item: 1002, Min: 5, Max: 5, Chance: 10000}}}
	if err = e.InstallPopulation([]sim.MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	mob := <-events
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() { worker.Drain(); cancel(); <-done }()
	for {
		_, err = e.EnqueuePlayerView(ctx, snap.ID)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		runtime.Gosched()
	}
	if err != nil {
		t.Fatal(err)
	}
	if cast {
		if err := players.Cast(ctx, snap.ID, mob.Entity, 1); err != nil {
			t.Fatal(err)
		}
		var qty int32
		if err := pool.QueryRow(ctx, "SELECT qty FROM item_instances i JOIN item_locations l ON l.item_id=i.id WHERE proto=1002 AND l.kind=0 AND l.character_id=$1", id).Scan(&qty); err != nil || qty != 499 {
			t.Fatal(qty, err)
		}
	} else if hit, err := e.EnqueuePlayerAttack(ctx, snap.ID, mob.Entity); err != nil || !hit.Killed || hit.Applied != 1 {
		t.Fatal(hit, err)
	}
	for _, kind := range []uint8{sim.KindGroundItem, sim.KindMobCorpse, sim.KindHostile} {
		select {
		case ev := <-events:
			if ev.Kind != kind || ev.Position != pos || ev.Removed != (kind == sim.KindHostile) {
				t.Fatal(ev)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if stats, err := e.EnqueuePopulation(ctx); err != nil || stats.Pending != 0 || stats.Defeats != 1 || stats.Waiting != 1 {
		t.Fatal(stats, err)
	}
	worker.Drain()
	if err = e.EnqueueRemoveEntity(ctx, snap.ID); err != nil {
		t.Fatal(err)
	}
	if err = players.Release(ctx, id); err != nil || saver.TrackedCount() != 1 {
		t.Fatal(err, saver.TrackedCount())
	}
	g, err := st.LoadGround(ctx, nil, time.Unix(now, 0))
	if err != nil || len(g.Items) != 1 || len(g.Mobs) != 1 || g.Mobs[0].MobID != 33 || g.Items[0].Qty != 5 || g.Items[0].VictimID != 0 {
		t.Fatal(g, err)
	}
}
