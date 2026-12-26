package service

import (
	"context"
	"time"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/gateway"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

type gameEdge struct {
	*gateway.Server
	reaper *gateway.SessionReaper
}

func (r *worldRuntime) welcome(context.Context) proto.Welcome {
	info := r.world.Info()
	return proto.Welcome{
		ServerTimeMs: uint64(time.Now().UnixMilli()), Chunk: world.ChunkEdgeVoxels,
		AOIRadius: world.DefaultAOIRadiusMeters, TickRates: []uint16{uint16(r.cfg.TickHz)},
		World: proto.WorldInfo{Mode: uint8(info.Mode), Seed: info.Seed, Version: info.Version},
	}
}

func (r *worldRuntime) gameplay() (gateway.MessageHandler, error) {
	shop := &gateway.ShopHandler{Presence: r.presence, Shop: r.players}
	trades := &gateway.TradeHandler{Fanout: r.live.FanoutRuntime, Trades: r.players, Next: shop}
	personal := &gateway.PersonalHandler{
		Sim: r.engine, Fanout: r.live.FanoutRuntime, Items: r.players, Banker: r.players, Nodes: r.players, Trials: r.players,
		Muted: func(ctx context.Context, id int64) (bool, error) { return r.store.Muted(ctx, id, time.Now()) },
		Next:  trades,
	}
	combat := &gateway.CombatHandler{Presence: r.presence, Attacks: r.engine, Casts: r.players, Next: personal}
	ack, err := gateway.NewDeathAckHandler(r.deathWire, r.engine, combat)
	if err != nil {
		return nil, err
	}
	ingress, err := gateway.NewGameplayIngressHandler(r.presence, r.engine, time.Now, ack)
	if err != nil {
		return nil, err
	}
	ingress.Ready = r.availability.Ready
	ingress.AllowMovement = r.availability.AllowMovement
	return ingress, nil
}

// newEdge installs one entry/exit runtime across baseline publication,
// leave, takeover and disconnect. Close stops its liveness supervisor.
func (r *worldRuntime) newEdge() (*gameEdge, error) {
	rt, err := gateway.NewPersistentWorldRuntime(r.live, r.players, time.Now)
	if err != nil {
		return nil, err
	}
	rt.SetRespawnForgetter(r.deathWire.ForgetSession)
	rt.SetEntryReadiness(r.availability.Ready)
	enter, err := gateway.NewEnterWorldHandler(gateway.EnterWorldHandlerDeps{
		Characters: r.characters, Registry: r.sessions, Baseline: rt, WorldEnter: rt, WorldExit: rt, Tick: r.engine.CurrentTick,
	})
	if err != nil {
		return nil, err
	}
	enter.Ready = r.availability.Ready
	enter.Next, err = r.gameplay()
	if err != nil {
		return nil, err
	}
	chars, err := gateway.NewCharacterHandler(r.characters, r.sessions, rt, enter)
	if err != nil {
		return nil, err
	}
	chars.Ready = r.availability.Ready
	reaper, err := gateway.NewSessionReaper(r.sessions, r.presence, rt)
	if err != nil {
		return nil, err
	}
	live, err := gateway.NewTransportLiveness(r.presence, r.sessions, reaper, time.Now, gateway.ProdTickerFactory)
	if err != nil {
		return nil, err
	}
	ops := admin.Operations{Ready: r.availability.Ready, Store: r.store, Characters: r.characters, Registry: r.sessions, Engine: r.engine, Now: time.Now, SaveNow: r.players.SaveNow}
	cfg := r.cfg.Outbound
	s := gateway.NewServer(gateway.ServerDeps{
		TrustedProxies: r.proxies, Registry: r.sessions, Validator: r.keys, Accounts: r.store,
		LoginReady: r.availability.Ready,
		Admin:      admin.Service{Logger: r.log, Ready: r.availability.Ready, Development: r.cfg.Development, AllowGive: r.cfg.AllowGive, Execute: ops.Execute},
		Welcome:    r.welcome, Tick: r.engine.CurrentTick, Handler: chars, Liveness: live,
		Outbound: gateway.OutboundPolicy{
			MaxMessages: cfg.MaxMessages, MaxBytes: cfg.MaxBytes, MaxUnackedMessages: cfg.MaxUnackedMessages,
			ReliableEnqueueTimeout: time.Duration(cfg.ReliableEnqueueTimeoutMS) * time.Millisecond,
			WriteTimeout:           time.Duration(cfg.WriteTimeoutMS) * time.Millisecond,
		},
		OutboundObserver: r.metrics.OutboundMetrics(), Traffic: r.metrics.RuntimeMetrics(),
	})
	return &gameEdge{Server: s, reaper: reaper}, nil
}
