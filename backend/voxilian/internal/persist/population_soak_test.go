package persist

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

const roamingCount = 2048
const populationHz = 20

// Small pillars force occasional detours without enclosing any spawn.
type populationTerrain struct{ captureTestCollision }

func (populationTerrain) SolidAt(p world.Vec3) bool {
	return p.X >= 900 && math.Abs(math.Remainder(p.X-1000, 64)) < 1 && math.Abs(math.Remainder(p.Z, 64)) < 1
}

// All observations are written on the owner and read only after it stops.
// This avoids per-tick synchronization changing the workload being timed.
type populationProbe struct {
	events       chan sim.WorldEvent
	seen         map[sim.EntityID]bool
	roam         map[sim.EntityID]uint32
	gap          uint32
	moves, casts int
	invalid      bool
}

func (p *populationProbe) event(ev sim.WorldEvent) {
	if !ev.Removed {
		if p.seen[ev.Entity] {
			p.invalid = true
		}
		p.seen[ev.Entity] = true
	}
	if ev.Kind == sim.KindHostile && ev.Proto == 35 {
		if ev.Removed {
			p.invalid = true
		}
		p.roam[ev.Entity] = ev.Tick
	}
	if ev.Kind == sim.KindGroundItem || ev.Kind == sim.KindHostile && ev.Proto == 33 {
		select {
		case p.events <- ev:
		default:
			p.invalid = true
		}
	}
}
func (p *populationProbe) OnMovement(u sim.MovementUpdate) {
	if last, ok := p.roam[u.EntityID]; ok && u.Speed != 0 {
		p.gap = max(p.gap, u.Tick-last)
		p.roam[u.EntityID] = u.Tick
		p.moves++
		if (populationTerrain{}).SolidAt(u.Position) {
			p.invalid = true
		}
	}
}

func huntPopulation(pos world.Vec3) []sim.MobProfile {
	target := pos
	target.X++
	caster := pos
	caster.Z += 6
	roam := sim.MobProfile{ID: 35, Level: 3, Difficulty: 1}
	for i := range 32 {
		roam.Spawns = append(roam.Spawns, sim.SpawnDisc{Center: world.Vec3{X: 1000 + float64(i%8)*64, Z: float64(i/8) * 64}, Radius: 20, Count: roamingCount / 32, Respawn: 5})
	}
	return []sim.MobProfile{
		{ID: 33, Level: 1, Difficulty: 1, Flags: sim.MobImmobile, Spawns: []sim.SpawnDisc{{Center: target, Count: 1, Respawn: 1}}, LootTID: "tid_hunt", Loot: []sim.LootEntry{{Item: 1002, Min: 2, Max: 9, Chance: 10000}}},
		{ID: 34, Level: 5, Difficulty: 1, Mana: 12, Flags: sim.MobAggressive | sim.MobImmobile, Spells: []sim.MobSpell{{ID: 1, Chance: 100}}, Spawns: []sim.SpawnDisc{{Center: caster, Count: 1, Respawn: 10}}},
		roam}
}

func TestPopulationSoakPG(t *testing.T) {
	raw := os.Getenv("VOXILIAN_POPULATION_SOAK")
	if raw == "" {
		t.Skip("set VOXILIAN_POPULATION_SOAK=5m and run with -timeout 20m -count=1")
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration < 5*time.Minute || duration > 15*time.Minute {
		t.Fatal("duration must be 5m to 15m")
	}
	exercisePopulation(t, duration)
}

func exercisePopulation(t *testing.T, duration time.Duration) {
	pool, q := openPG(t)
	st, err := store.New(pool, newPGRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), duration+30*time.Second)
	defer cancel()
	id := pgAccountChar(t, q, "soak", "Hunter")
	pgBootstrapState(t, ctx, pool, id)
	if _, err = pool.Exec(ctx, `UPDATE item_locations SET slot='pack' WHERE kind=0;
 UPDATE characters SET vitals=vitals||'{"base_max":150,"max":150,"hp":150}'::jsonb;
 INSERT INTO mob_protos(id,key,level,difficulty,karma,atk,resists,spells,version) VALUES(33,'guard',1,1,0,'{}','{}','{}',1)`); err != nil {
		t.Fatal(err)
	}
	probe := populationProbe{events: make(chan sim.WorldEvent, 32), seen: map[sim.EntityID]bool{}, roam: map[sim.EntityID]uint32{}}
	var worker *MobWorker
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: populationHz}, sim.EngineDeps{
		Clock: sim.NewSystemClock(), RNG: rand.NewPCG(1234, 5678), Collision: populationTerrain{}, RunGate: captureTestRunGate{}, Movement: &probe,
		WorldEvents: probe.event, DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return time.Now().Unix() }},
		CombatEvents: func(ev sim.CombatEvent) {
			if ev.Spell == 1 && ev.Effect == sim.EffectHit {
				probe.casts++
			}
		},
		Spells: func(id uint16) (sim.SpellProfile, bool) {
			return sim.SpellProfile{ID: 1, School: 4, Level: 1, Range: 10, Min: 1, Max: 1, Effect: "attack", Harmful: true, Mana: 12, CastMS: 600}, id == 1
		},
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
	worker, err = NewMobWorker(players, 2, func(_ sim.MobDefeatToken, err error) { t.Errorf("mob worker: %v", err) })
	if err != nil {
		t.Fatal(err)
	}
	boot, err := players.LoadPlayerBootstrap(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	player, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.InstallPopulation(huntPopulation(player.Position)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	run, stop := context.WithCancel(ctx)
	go func() { defer close(done); done <- e.Run(run) }()
	defer func() { worker.Drain(); stop(); <-done }()
	for {
		_, err = e.EnqueuePlayerView(ctx, player.ID)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		runtime.Gosched()
	}
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	attempts := time.NewTicker(150 * time.Millisecond)
	defer attempts.Stop()
	sample := time.NewTicker(time.Minute)
	defer sample.Stop()
	var target sim.EntityID
	var defeated, picked uint64
	var stats sim.PopulationStats
	check := func() {
		t.Helper()
		stats, err = e.EnqueuePopulation(ctx)
		if err != nil || stats.Active+stats.Waiting != roamingCount+2 || stats.Spawned != uint64(stats.Active)+stats.Defeats || stats.Pending > 1 {
			t.Fatalf("population %+v %v", stats, err)
		}
		t.Logf("elapsed=%s ticks=%d picked=%d stats=%+v", time.Since(start).Round(time.Millisecond), e.CurrentTick(), picked, stats)
	}
	for time.Since(start) < duration || picked != defeated {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-sample.C:
			check()
		case ev := <-probe.events:
			if ev.Removed {
				continue
			}
			if ev.Kind == sim.KindHostile {
				if target != 0 {
					t.Fatal("duplicate occupancy", ev)
				}
				target = ev.Entity
				continue
			}
			if err := players.MoveItem(ctx, sim.ItemAction{Kind: sim.PickupItem, Actor: player.ID, Ground: ev.Entity}); err != nil {
				t.Fatal("pickup", err)
			}
			picked++
			if picked > defeated {
				t.Fatal("unearned loot")
			}
		case <-attempts.C:
			if target == 0 || time.Since(start) >= duration {
				continue
			}
			hit, err := e.EnqueuePlayerAttack(ctx, player.ID, target)
			if errors.Is(err, sim.ErrCombatCooldown) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if hit.Killed {
				target = 0
				defeated++
			}
		}
	}
	worker.Drain()
	check()
	if stats.Pending != 0 || stats.Defeats != picked || picked < uint64(duration/(10*time.Second)) || picked == 0 || stats.WanderDecisions == 0 || stats.PathExpansions == 0 || stats.AttackDecisions == 0 {
		t.Fatal("missing AI, respawn or loot activity", stats)
	}
	if err = e.EnqueueRemoveEntity(ctx, player.ID); err != nil {
		t.Fatal(err)
	}
	if err = players.Release(ctx, id); err != nil || saver.TrackedCount() != 0 {
		t.Fatal("registration leak", saver.TrackedCount(), err)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	ticks := e.CurrentTick()
	for _, last := range probe.roam {
		probe.gap = max(probe.gap, ticks-last)
	}
	t.Logf("moves=%d longest_idle=%d ticks casts=%d", probe.moves, probe.gap, probe.casts)
	if probe.invalid || len(probe.roam) != roamingCount || probe.gap > populationHz*15 || probe.casts == 0 || int(ticks) < int(duration.Seconds()*populationHz*.98) {
		t.Fatal("stalled or invalid movement, identity reuse, or lag", ticks, probe.invalid, len(probe.roam))
	}
	// A kill must have exactly one fresh grant and pickup of the same
	// stack, still owned at logout. Compare IDs and quantities per row.
	var kills, grants, pickups, matches, quantity, total uint64
	err = pool.QueryRow(ctx, `SELECT
  (SELECT count(*) FROM kills),
  (SELECT count(*) FROM ledger WHERE kind=2),
  (SELECT count(*) FROM ledger WHERE kind=3),
  count(DISTINCT g.item_id),coalesce(sum(g.qty),0),
  (SELECT sum(i.qty) FROM item_instances i JOIN item_locations l ON l.item_id=i.id WHERE proto=1002 AND l.kind=0 AND l.character_id=$1)
 FROM ledger g JOIN ledger p USING(item_id,qty,actor_character_id)
 JOIN item_instances i ON i.id=g.item_id AND i.proto=1002 AND i.qty=g.qty
 JOIN item_locations l ON l.item_id=g.item_id AND l.kind=0 AND l.character_id=g.actor_character_id
 WHERE g.kind=2 AND p.kind=3 AND g.actor_character_id=$1`, id).Scan(&kills, &grants, &pickups, &matches, &quantity, &total)
	t.Logf("kills=%d grants=%d pickups=%d matched=%d qty=%d final=%d", kills, grants, pickups, matches, quantity, total)
	if err != nil || kills != picked || grants != picked || pickups != picked || matches != picked || total != 500+quantity {
		t.Fatal("ledger divergence", err)
	}
}
