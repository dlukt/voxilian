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

type disarmRolls struct{}

func (disarmRolls) Uint64() uint64 { return 0 }

func TestAutomaticDisarmPG(t *testing.T) {
	pool, q := openPG(t)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	a, b := pgAccountChar(t, q, "striker", "Striker"), pgAccountChar(t, q, "target", "Target")
	pgBootstrapState(t, ctx, pool, a)
	_, weapon := pgBootstrapState(t, ctx, pool, b)
	_, err = pool.Exec(ctx, `UPDATE item_locations SET slot='pack' WHERE kind=0;
 UPDATE item_protos SET kind=1,slot='hand' WHERE id=1002;
 UPDATE item_instances SET qty=1,hits=100 WHERE proto=1002;
 UPDATE item_locations SET slot='hand' WHERE item_id IN (SELECT id FROM item_instances WHERE proto=1002);
 UPDATE characters SET pos_x=31000,pos_y=0,pos_z=0;
 UPDATE characters SET pos_x=33000 WHERE name='Target';
 INSERT INTO skill_protos (id,division,level,exertion,params,version) VALUES(406,1,6,10,'{}',1);
 INSERT INTO character_skills (character_id,skill_id,ability,atrophy_flag) SELECT id,406,99,false FROM characters WHERE name='Striker'`)
	if err != nil {
		t.Fatal(err)
	}
	var players *Players
	ground := make(chan sim.WorldEvent, 2)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: captureTestClock{}, RNG: disarmRolls{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{},
		WorldEvents: func(ev sim.WorldEvent) { ground <- ev },
		Equipment: func(id int32) (sim.Equipment, bool) {
			return sim.Equipment{Kind: sim.EquipWeapon, Slot: "hand", Proficiency: 452}, id == 1002
		},
		AutomaticTransfers: func(tr sim.Transfer) bool { return players.SubmitTransfer(tr) },
		DeathRuntime:       sim.DeathRuntime{NowSeconds: func() int64 { return 100 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	players, err = NewPlayers(st, e, mustSaverForPersist(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	load := func(id int64) sim.EntityID {
		boot, err := players.LoadPlayerBootstrap(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		s, err := e.AddPlayerEntityWithRecovery(boot)
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	x, y := load(a), load(b)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for {
		_, err = e.EnqueuePlayerView(ctx, x)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		runtime.Gosched()
	}
	if err != nil {
		t.Fatal(err)
	}
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err = lock.Exec(ctx, "LOCK TABLE ledger IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	attack, err := e.EnqueuePlayerAttack(ctx, x, y)
	if err != nil || attack.Applied == 0 || attack.Killed {
		t.Fatalf("swing %+v %v", attack, err)
	}
	waitBlockedBackend(t, pool, "%ledger%")
	canceled, stop := context.WithCancel(ctx)
	stop()
	if err = players.DrainTransfers(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if players.SubmitTransfer(sim.Transfer{}) {
		t.Fatal("transfer admitted after drain")
	}
	if err = lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = players.DrainTransfers(ctx); err != nil || len(players.permits) != 0 {
		t.Fatal("drain", err)
	}
	players.WaitTransfers()
	select {
	case ev := <-ground:
		if ev.Kind != sim.KindGroundItem || ev.Position.X != 33 {
			t.Fatal(ev)
		}
	default:
		t.Fatal("no confirmed drop")
	}
	after, err := e.EnqueuePlayerView(ctx, y)
	if err != nil || len(after.Durable.Items) != 1 || after.Status.Vitals.HP != 20-attack.Applied {
		t.Fatalf("victim %+v %v", after, err)
	}
	reload, err := LoadPlayerBootstrap(ctx, st, b)
	if err != nil || len(reload.Durable.Items) != 1 || reload.Durable.Items[0].ID != after.Durable.Items[0].ID {
		t.Fatalf("reload %+v %v", reload, err)
	}
	floor, err := st.LoadGround(ctx, nil, time.Now())
	if err != nil || len(floor.Items) != 1 || floor.Items[0].ID != weapon || floor.Items[0].Position.X != 33000 {
		t.Fatal(floor, err)
	}
	var receipts int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM ledger WHERE kind=$1 AND item_id=$2 AND qty=1 AND actor_character_id=$3`, store.LedgerDrop, weapon, b).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatal(receipts, err)
	}
}
