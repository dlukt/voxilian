//go:build linux

package service

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/simtest"
)

// Sample the driver and its PostgreSQL container outside the game's
// measurement, with the narrowest interval innermost. The Docker state
// query is outside the driver sample at both boundaries.
type outsideGame struct {
	Driver, Postgres loadtest.Cost
}

func (g *loadGroup) startMeter(t *testing.T, ctx context.Context) func() outsideGame {
	t.Helper()
	postgres := func() loadtest.Reading {
		t.Helper()
		pid, id, err := g.pg.ContainerIdentity(ctx)
		if err != nil {
			t.Fatal("database identity unavailable", err)
		}
		r, err := loadtest.ContainerReading(pid, id)
		if err != nil {
			t.Fatal("database sample unavailable", err)
		}
		return r
	}
	driver := func() loadtest.Reading {
		t.Helper()
		r, err := loadtest.DriverReading()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	cost := func(a, b loadtest.Reading) loadtest.Cost {
		t.Helper()
		c, err := loadtest.CostBetween(a, b)
		if err != nil || c.CPUSeconds <= 0 {
			t.Fatal("invalid participant cost", err)
		}
		return c
	}
	dbStart := postgres()
	start := driver()
	return func() outsideGame {
		t.Helper()
		return outsideGame{Driver: cost(start, driver()), Postgres: cost(dbStart, postgres())}
	}
}

func TestLoadCostPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LIMIT_DRILL") != "1" {
		t.Skip("requires local Docker with cgroup v2")
	}
	pg := simtest.StartDurablePostgres18(t)
	ctx := t.Context()
	g := &loadGroup{pg: pg}
	finish := g.startMeter(t, ctx)
	sample := func() loadtest.Reading {
		pid, id, err := pg.ContainerIdentity(ctx)
		if err != nil || pid == os.Getpid() {
			t.Fatal("unavailable container", err)
		}
		s, err := loadtest.ContainerReading(pid, id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	pgStart := sample()
	start, err := loadtest.DriverReading()
	if err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(ctx, pg.DSN)
	if err != nil {
		t.Fatal("cannot connect to disposable database")
	}
	defer db.Close(ctx)
	if _, err := db.Exec(ctx, "SELECT sum(i) FROM generate_series(1,100000) i"); err != nil {
		t.Fatal(err)
	}
	end, err := loadtest.DriverReading()
	if err != nil {
		t.Fatal(err)
	}
	pgEnd := sample()
	costs := finish()
	if costs.Driver.Seconds <= 0 || costs.Postgres.Seconds < costs.Driver.Seconds || costs.Postgres.MemoryPeak == 0 || costs.Driver.CPUSeconds <= 0 {
		t.Fatal(costs)
	}
	if _, err := loadtest.CostBetween(start, pgEnd); err == nil {
		t.Fatal("attributed PG sample to driver")
	}
	for name, pair := range map[string][2]loadtest.Reading{"postgres": {pgStart, pgEnd}, "driver": {start, end}} {
		cost, err := loadtest.CostBetween(pair[0], pair[1])
		if err != nil || cost.CPUSeconds <= 0 || cost.Cores <= 0 || cost.MemoryPeak == 0 {
			t.Fatal(name, cost, err)
		}
		t.Log(name, cost)
	}
}
