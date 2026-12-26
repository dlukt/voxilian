package persist

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestPlayersPortalCastPG(t *testing.T) {
	ctx, pool, q, st, deathSaver, victim := portalPGSetup(t, "portal-target", "Awaiting")
	v := portalPGVitals(t)
	durable := portalPGDurable()
	durable.Karma = 20
	corpse := portalPGDeathEntry(t, ctx, deathSaver, st, victim, v, durable)
	profile := sim.SpellProfile{ID: 110, School: 1, Level: 6, Mana: 5, Range: 3, Target: "corpse", Effect: "portal_of_life"}
	if _, err := pool.Exec(ctx, `INSERT INTO spell_protos (id,school,level,mana,exertion,cast_ms,min_hp,outlaw,harmful,reagents,params,version)
 VALUES (110,1,6,5,0,0,0,false,false,'{}','{}',1)`); err != nil {
		t.Fatal(err)
	}
	caster := pgAccountChar(t, q, "portal-one", "Helper")
	other := pgAccountChar(t, q, "portal-two", "Second")
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{caster, other} {
		if _, err := st.SaveCharacterSnapshot(ctx, store.CharacterSnapshot{ID: id, Karma: 80, Vitals: raw, Advancement: []byte("{}"), Spells: []store.CharacterSpellSnapshot{{SpellID: 110, Ability: 99}}}); err != nil {
			t.Fatal(err)
		}
	}
	var executor *PortalExecutor
	var body sim.EntityID
	resolved := make(chan sim.CombatEvent, 4)
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{},
		WorldEvents: func(ev sim.WorldEvent) {
			if ev.Kind == sim.KindCorpse && !ev.Removed {
				body = ev.Entity
			}
		},
		CombatEvents: func(ev sim.CombatEvent) {
			if ev.Spell == 110 && ev.Effect != sim.EffectCastStarted {
				resolved <- ev
			}
		},
		DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return 1001 }, ReservePortal: func() (sim.PortalOfLifeWorkReservation, error) { return executor.ReservePortalOfLife() }},
		Spells:       func(id uint16) (sim.SpellProfile, bool) { return profile, id == profile.ID },
	})
	if err != nil {
		t.Fatal(err)
	}
	saver := mustSaverForPersist(t)
	service, err := NewPlayers(st.PGStore, e, saver, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.LoadGround(ctx, time.Unix(1001, 0)); err != nil || body == 0 {
		t.Fatal(err, body)
	}
	if o, ok := e.GroundObject(body); !ok || o.ID != corpse || !o.WasGood {
		t.Fatal(o)
	}
	add := func(id int64) sim.EntityID {
		t.Helper()
		boot, err := service.LoadPlayerBootstrap(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := e.AddPlayerEntityWithRecovery(boot)
		if err != nil {
			t.Fatal(err)
		}
		return snap.ID
	}
	add(victim)
	a, b := add(caster), add(other)
	run, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- e.Run(run) }()
	t.Cleanup(func() { cancel(); <-done })
	executor, _ = startPortalExecutor(t, PortalExecutorConfig{Store: st, Saver: saver, Sink: e, Workers: 1, QueueCapacity: 2})
	timeout, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	for {
		_, err = e.EnqueuePlayerView(timeout, a)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		if timeout.Err() != nil {
			t.Fatal(timeout.Err())
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = service.Cast(timeout, a, body, 110); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-resolved:
		if event.Source != a || event.Effect != sim.EffectCastResolved {
			t.Fatal(event)
		}
	case <-timeout.Done():
		t.Fatal(timeout.Err())
	}
	if err = service.Cast(timeout, b, body, 110); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal("repeat portal", err)
	}
	rec, err := st.PGStore.LoadDeathCharacterRecovery(timeout, victim)
	if err != nil || rec.Character.ExpectedRevision != 2 || rec.Pending == nil || rec.Pending.CorpseID == nil || *rec.Pending.CorpseID != corpse || rec.Pending.EffectiveCost != 5 || !rec.Pending.PortalUsed {
		t.Fatal(rec, err)
	}
	for _, id := range []int64{caster, other} {
		rec, err := st.PGStore.LoadDeathCharacterRecovery(timeout, id)
		var after sim.PlayerVitals
		if err != nil || json.Unmarshal(rec.Character.Vitals, &after) != nil {
			t.Fatal(err)
		}
		if id == caster && (rec.Character.ExpectedRevision != 2 || after.Mana >= v.Mana) || id == other && (rec.Character.ExpectedRevision != 1 || after.Mana != v.Mana) {
			t.Fatal(id, rec.Character, after)
		}
	}
}
