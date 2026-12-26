// Package service composes one authoritative world server. Library
// constructors remain independently usable by tools and tests.
package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	randv2 "math/rand/v2"
	"net/netip"
	"path/filepath"
	"time"

	"github.com/dlukt/voxilian/internal/auth"
	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/config"
	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/observe"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

type environment struct {
	cfg          config.Config
	log          *slog.Logger
	metrics      *observe.Server
	availability *observe.Availability
	proxies      []netip.Prefix
	keys         *auth.AccessValidator
	store        *store.PGStore
	characters   *character.Service
	catalog      *content.Catalog
	world        world.WorldSource
	ids          *sim.OpIDGenerator
	clock        sim.Clock
	rng          sim.RNG
}

func (b *environment) close() {
	b.availability.Drain()
	b.store.Close()
}

// Check before key discovery and once more on the claimed pool.
func verifyRelease(ctx context.Context, c config.Config, st *store.PGStore, catalog *content.Catalog) error {
	if c.PGRuntimeRole != "" {
		if err := st.VerifyRuntimeRole(ctx, c.PGRuntimeRole); err != nil {
			return errors.Join(ctx.Err(), store.ErrRuntimeRole)
		}
	}
	if err := catalog.VerifyDeployment(ctx, st); err != nil {
		if errors.Is(err, store.ErrIncompatibleSchema) {
			return err
		}
		return errors.Join(ctx.Err(), errors.New("service: content verification failed, check the seeded release"))
	}
	return nil
}

// bootstrap performs the read-only startup checks. Nothing listens or
// runs in the background on return. The supervisor owns the readiness
// transition after the owner and persistence workers are available.
func bootstrap(ctx context.Context, c config.Config, output io.Writer) (*environment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.ValidateServe(); err != nil {
		return nil, fmt.Errorf("service: config: %w", err)
	}
	proxies, err := c.ProxyNetworks()
	if err != nil {
		return nil, err
	}
	if output == nil {
		return nil, errors.New("service: missing log output")
	}
	log, err := observe.NewLogger(output, c.LogLevel)
	if err != nil {
		return nil, err
	}
	info := world.Info{Mode: world.ModeClassic, Version: world.Version, Seed: c.World.Seed}
	if c.World.Mode == "procedural" {
		info.Mode = world.ModeProcedural
	}
	w, err := world.Load(c.WorldConstantsPath, filepath.Join(c.SeedDataDir, "world"), info)
	if err != nil {
		return nil, fmt.Errorf("service: world: %w", err)
	}
	if err = w.ValidateRelease(); err != nil {
		return nil, fmt.Errorf("service: world: %w", err)
	}
	catalog, err := content.Load(c.SeedDataDir)
	if err != nil {
		return nil, fmt.Errorf("service: content: %w", err)
	}
	ids, err := sim.NewOpIDGenerator(uint16(c.WorkerID), sim.ProductionOpIDNow)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}

	ready := observe.NewReadiness()
	metrics := observe.New(ready)
	db := store.Database{DSN: c.PGDSN, RequireVerifiedTLS: c.Production}
	st, err := db.Open(ctx, metrics.Registry())
	if err != nil {
		return nil, errors.Join(ctx.Err(), fmt.Errorf("service: database: %w", err))
	}
	owned := true
	defer func() {
		if owned {
			st.Close()
		}
	}()
	if err = verifyRelease(ctx, c, st, catalog); err != nil {
		return nil, err
	}
	chars, err := character.NewService(catalog, catalog.NamePolicy(), st)
	if err != nil {
		return nil, fmt.Errorf("service: character policy: %w", err)
	}
	keys, err := auth.NewAccessValidator(ctx, c.AccessConfig())
	if err != nil {
		return nil, errors.Join(ctx.Err(), errors.New("service: could not initialize identity verification keys"))
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}

	// The world seed only selects terrain. Give this owner an independent
	// gameplay stream on every boot, with no global draws inside the sim.
	var seed [32]byte
	rand.Read(seed[:])
	b := &environment{
		cfg: c, log: log, metrics: metrics,
		availability: observe.NewAvailability(ready, st.Ping, time.Now),
		proxies:      proxies, keys: keys, store: st, characters: chars, catalog: catalog, world: w,
		ids: ids, clock: sim.NewSystemClock(), rng: randv2.NewChaCha8(seed),
	}
	owned = false
	return b, nil
}
