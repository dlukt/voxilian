//go:build linux

package service

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/simtest"
)

func TestLoadCostPG(t *testing.T) {
	if os.Getenv("VOXILIAN_LIMIT_DRILL") != "1" {
		t.Skip("requires local Docker with cgroup v2")
	}
	pg := simtest.StartDurablePostgres18(t)
	ctx := t.Context()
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
