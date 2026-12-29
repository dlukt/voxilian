package service

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/persist"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

// worldRuntime owns a single release and revision registry. Workers
// share the owner and Saver and are started only by the supervisor.
type worldRuntime struct {
	*environment
	sessions   *session.Registry
	presence   *gateway.PresenceRegistry
	live       *gateway.PlayerFanout
	deathWire  *gateway.DeathWireRuntime
	engine     *sim.Engine
	saver      *sim.Saver
	players    *persist.Players
	deaths     *persist.DeathExecutor
	portals    *persist.PortalExecutor
	penalties  *persist.PenaltyExecutor
	mobs       *persist.MobWorker
	fatal      chan error
	anomalies  chan anomalyRecord
	suppressed atomic.Uint64
}

func (r *worldRuntime) fail(reason string) {
	r.availability.Drain()
	select {
	case r.fatal <- errors.New("service: " + reason):
	default:
	}
}

func assemble(ctx context.Context, b *environment) (*worldRuntime, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// No mutable rows are loaded until every subsequent data connection
	// is bound to this database's current owner.
	if err := b.store.ClaimWorld(ctx); err != nil {
		return nil, err
	}
	// A complete deployment could have fit between the first read-only
	// checks and this claim. Recheck before materializing any live state.
	if err := verifyRelease(ctx, b.cfg, b.store, b.catalog); err != nil {
		return nil, err
	}
	limits := b.cfg.RateLimits
	presence, err := gateway.NewWorldPresenceRegistry(gateway.RateLimitPolicy{MovePerSec: limits.MovePerSec, IntentPerSec: limits.IntentPerSec}, b.world)
	if err != nil {
		return nil, err
	}
	reg := session.NewRegistry()
	index := gateway.NewPresentationIndex()
	fan, err := gateway.NewFanoutRuntime(presence, reg, index, b.cfg.TickHz)
	if err != nil {
		return nil, err
	}
	r := &worldRuntime{environment: b, sessions: reg, presence: presence, live: &gateway.PlayerFanout{FanoutRuntime: fan, Index: index}, fatal: make(chan error, 1), anomalies: make(chan anomalyRecord, 64)}
	if err = r.setup(ctx); err != nil {
		fan.Close()
		return nil, err
	}
	r.metrics.WatchFanout(gateway.FanoutEventCapacity, fan.MovementQueueDepth, fan.DroppedMovementUpdates)
	return r, nil
}

func (r *worldRuntime) setup(ctx context.Context) error {
	var err error
	r.deathWire, err = gateway.NewDeathWireRuntime(r.presence, r.sessions, r.live.FanoutRuntime)
	if err != nil {
		return err
	}
	r.saver, err = sim.NewSaver(sim.SaverConfig{Interval: time.Duration(r.cfg.SnapshotIntervalSeconds) * time.Second, Clock: r.clock, Observer: r.metrics.SaverMetrics()})
	if err != nil {
		return err
	}
	r.engine, err = sim.NewEngine(sim.EngineConfig{TickHz: r.cfg.TickHz}, r.dependencies())
	if err != nil {
		return err
	}
	r.live.Engine = r.engine
	if err = r.setupPersistence(); err != nil {
		return err
	}
	if err = r.engine.InstallLandmarks(); err != nil {
		return err
	}
	profiles := r.catalog.Mobs()
	shops, err := gateway.NewShopCatalog(profiles)
	if err != nil {
		return err
	}
	if err = r.live.InstallShops(shops); err != nil {
		return err
	}
	if err = r.engine.InstallPopulation(profiles); err != nil {
		return err
	}
	if err = r.players.LoadGround(ctx, time.Now()); err != nil {
		return errors.Join(ctx.Err(), errors.New("service: durable ground recovery failed"))
	}
	return ctx.Err()
}

// Callbacks close over the world because the completion sinks need the
// engine. setupPersistence fills every dependency before world load.
func (r *worldRuntime) dependencies() sim.EngineDeps {
	c, fan := r.catalog, r.live
	return sim.EngineDeps{
		Clock: r.clock, RNG: r.rng, Collision: r.world, OperationIDs: r.ids,
		Loop:   r.metrics.WatchOwner(time.Second / time.Duration(r.cfg.TickHz)),
		Policy: r.availability.Policy,
		// Real players use their Vigor. Generic fixtures cannot run.
		RunGate:  sim.RunGateFunc(func(sim.EntityID) bool { return false }),
		Movement: fan, Anomaly: r, Vitals: fan, Death: r.deathWire, Refresh: fan.OnPlayerRefresh,
		Notice: fan.OnNotice, TradeEvents: fan.OnTrade, WorldEvents: fan.OnWorldEvent, CombatEvents: fan.OnCombatEvent,
		Food: c.Food, Equipment: c.Equipment, Spells: c.CastProfile, ItemSpell: c.ItemSpell, PotionRecipe: c.PotionRecipe,
		Commerce: c.Commerce(), Container: c.Container,
		AutomaticChanges:   func(change sim.PlayerChange) bool { return r.players.SubmitChange(change) },
		AutomaticTransfers: func(tr sim.Transfer) bool { return r.players.SubmitTransfer(tr) },
		MobKills: func() (sim.MobPermit, bool) {
			if !r.players.AllowCompletion() {
				return sim.MobPermit{}, false
			}
			return r.mobs.Reserve()
		},
		Progression: sim.Progression{
			Lookup: c.Ability, Available: c.Available, Changed: fan.OnAbilityChange, Practiced: fan.OnWeaponPractice, ForgetSchool: c.ForgetSchool,
			NowMS: func() int64 { return time.Now().UnixMilli() }, Atrophy: r.cfg.Atrophy,
			Submit: func(change sim.PlayerChange) bool { return r.players.SubmitGain(change) },
		},
		DeathRuntime: sim.DeathRuntime{
			Cost: r.cfg.DeathCost, NowSeconds: func() int64 { return time.Now().Unix() },
			Reserve: func() (sim.ImmediateDeathWorkReservation, error) {
				if !r.players.AllowCompletion() {
					return nil, sim.ErrPersistenceUnavailable
				}
				return r.deaths.ReserveImmediateDeath()
			},
			ReservePortal: func() (sim.PortalOfLifeWorkReservation, error) {
				if !r.players.AllowCompletion() {
					return nil, sim.ErrPersistenceUnavailable
				}
				return r.portals.ReservePortalOfLife()
			},
			Penalties: sim.DeathPenaltyWorkFunc(func(id sim.CharacterID) (sim.DeathPenaltyWorkReservation, error) {
				if !r.players.AllowCompletion() {
					return nil, sim.ErrPersistenceUnavailable
				}
				return r.penalties.ReserveDeathPenaltyWork(id)
			}),
		},
	}
}

func (r *worldRuntime) setupPersistence() error {
	const (
		playerCapacity = 64
		workers        = 2
		queue          = 32
	)
	p, err := persist.NewPlayers(r.store, r.engine, r.saver, playerCapacity)
	if err != nil {
		return err
	}
	r.players = p
	p.Ready = r.availability.Ready
	p.Publish = r.live.PublishDebits
	p.Observe = r.metrics.RuntimeMetrics().Persistence
	p.Failed = r.changeFailed
	p.TransferFailed = r.transferFailed
	p.CheckpointFailed = r.checkpointFailed
	r.deaths, err = persist.NewDeathExecutor(persist.DeathExecutorConfig{
		Store: r.store, Saver: r.saver, Sink: r.engine, Workers: workers, QueueCapacity: queue, Observe: p.Observe,
		Materialized: r.materializeDeath,
		Failed:       r.deathFailed,
	})
	if err != nil {
		return err
	}
	r.portals, err = persist.NewPortalExecutor(persist.PortalExecutorConfig{
		Store: r.store, Saver: r.saver, Sink: r.engine, Workers: workers, QueueCapacity: queue, Observe: p.Observe,
		Failed: r.portalFailed,
	})
	if err != nil {
		return err
	}
	r.penalties, err = persist.NewPenaltyExecutor(persist.PenaltyExecutorConfig{
		Store: r.store, Saver: r.saver, Sink: r.engine, Workers: workers, QueueCapacity: queue, Observe: p.Observe,
		Failed: r.penaltyFailed,
	})
	if err != nil {
		return err
	}
	r.mobs, err = persist.NewMobWorker(p, queue, func(sim.MobDefeatToken, error) { r.fail("unresolved mob defeat") })
	return err
}
