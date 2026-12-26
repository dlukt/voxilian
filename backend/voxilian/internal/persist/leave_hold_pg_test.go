package persist

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func TestUnderworldGateReconnectPG(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"commit", "lost_ack", "unproven"} {
		t.Run(mode, func(t *testing.T) {
			ctx, _, _, st, saver, id := penaltyPGSetup(t, "gate-"+mode, "Wanderer")
			v, err := json.Marshal(penaltyPGVitals(t))
			if err != nil {
				t.Fatal(err)
			}
			res, err := CommitDeathEntry(ctx, saver, st.PGStore, store.DeathEntryRequest{
				Character: store.CharacterSnapshot{ID: id, PosX: 512000, PosZ: -14900, Vitals: v, Advancement: []byte("{}"), Flags: sim.FlagOutlaw,
					Spells: []store.CharacterSpellSnapshot{{SpellID: 1, Ability: 50}}},
				DeathPosX: 143000, DeathPosZ: 120000, EffectiveDeathCost: 90, DeathTimeSeconds: 1000, CorpseLifetime: 10 * time.Minute,
			})
			if err != nil || res.CharacterRevision != 1 {
				t.Fatal(res, err)
			}
			switch mode {
			case "lost_ack":
				st.discardSuccess = true
				st.synthErr = errors.New("lost ack")
			case "unproven":
				st.failErr = errors.New("commit failed")
			}
			saver = mustSaverForPersist(t)
			var x *PenaltyExecutor
			provider := sim.DeathPenaltyWorkFunc(func(id sim.CharacterID) (sim.DeathPenaltyWorkReservation, error) {
				return x.ReserveDeathPenaltyWork(id)
			})
			refresh := make(chan sim.PlayerView, 2)
			e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
				Clock: sim.NewSystemClock(), RNG: &captureTestRNG{}, Collision: w, RunGate: captureTestRunGate{},
				DeathRuntime: sim.DeathRuntime{Cost: 90, Penalties: provider}, Refresh: func(v sim.PlayerView) { refresh <- v },
			})
			if err != nil {
				t.Fatal(err)
			}
			if err = e.InstallLandmarks(); err != nil {
				t.Fatal(err)
			}
			p, err := NewPlayers(st.PGStore, e, saver, 4)
			if err != nil {
				t.Fatal(err)
			}
			boot, err := p.LoadPlayerBootstrap(ctx, id)
			if err != nil || boot.Pending == nil || boot.Pending.EffectiveCost != 90 {
				t.Fatal(boot, err)
			}
			s, err := e.AddPlayerEntityWithRecovery(boot)
			if err != nil {
				t.Fatal(err)
			}
			timeout := runCorpseOwner(t, e, s.ID)
			failed := make(chan error, 2)
			x, err = NewPenaltyExecutor(PenaltyExecutorConfig{Store: st, Saver: saver, Sink: e, Workers: 1, QueueCapacity: 2,
				Failed: func(c context.Context, token sim.DeathPenaltyAttemptToken, cause error) {
					if token.CharacterID != sim.CharacterID(id) || token.EntityID != s.ID || cause == nil {
						failed <- errors.New("uncorrelated failure")
						return
					}
					failed <- p.FencePenalty(c, token)
				}})
			if err != nil {
				t.Fatal(err)
			}
			run, stop := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- x.Run(run) }()
			t.Cleanup(func() { stop(); <-done })
			select {
			case <-x.Ready():
			case <-timeout.Done():
				t.Fatal(timeout.Err())
			}
			if _, err = e.EnqueueMove(timeout, s.ID, sim.MoveIntent{InputSeq: 1, SampleTick: e.CurrentTick(), HeldDirs: sim.MoveDirForward}); err != nil {
				t.Fatal(err)
			}
			var live sim.PlayerView
			select {
			case live = <-refresh:
				if mode == "unproven" || live.Entity.Position != w.Landmarks().Home || live.Durable.Flags&sim.FlagOutlaw != 0 {
					t.Fatal(live)
				}
			case err = <-failed:
				if mode != "unproven" || err != nil {
					t.Fatal("failed", err)
				}
				if _, err = e.EnqueuePlayerView(timeout, s.ID); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
					t.Fatal("missing recovery fence", err)
				}
			case <-timeout.Done():
				t.Fatal(timeout.Err())
			}
			if err = e.EnqueueRemoveEntity(timeout, s.ID); err != nil {
				t.Fatal(err)
			}
			if err = p.Release(timeout, id); err != nil {
				t.Fatal(err)
			}
			b, err := p.LoadPlayerBootstrap(timeout, id)
			if err != nil {
				t.Fatal(err)
			}
			next, err := e.EnqueueAddPlayerEntityWithRecovery(timeout, b)
			if err != nil || next.ID == s.ID {
				t.Fatal(next, err)
			}
			state, err := saver.Inspect(deathCharacterKey(id))
			if err != nil || state.Blocked {
				t.Fatal(state, err)
			}
			if mode == "unproven" {
				if b.Pending == nil || b.Pending.EffectiveCost != 90 || next.Position != s.Position || b.Durable.Flags&sim.FlagOutlaw == 0 || state.KnownRevision != 1 {
					t.Fatal("torn failure", b, state)
				}
			} else if b.Pending != nil || next.Position != w.Landmarks().Home || b.Durable.Flags != live.Durable.Flags || b.Vitals != live.Status.Vitals || state.KnownRevision != 2 || b.Durable.Spells[0] != live.Durable.Spells[0] {
				t.Fatal("torn release", b, state)
			}
			if st.commitCalls != 1 || st.lastReq.Character.PosX != 0 || st.lastReq.Character.PosZ != 0 || (st.loadCalls == 1) != (mode != "commit") {
				t.Fatal(st.commitCalls, st.loadCalls, st.lastReq)
			}
		})
	}
}
