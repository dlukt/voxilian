package service

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func (f *fixture) boot(t *testing.T) *environment {
	t.Helper()
	f.migrate(t)
	f.seed(t)
	b, err := bootstrap(t.Context(), f.cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.close)
	return b
}

func (b *environment) newCharacterForTest(t *testing.T, sub, name string) (int64, int64) {
	t.Helper()
	ctx := t.Context()
	account, err := b.store.EnsureAccount(ctx, sub, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := b.characters.Create(ctx, account, character.CreateRequest{Name: name, Stats: [6]uint8{34, 34, 33, 33, 33, 33}})
	if err != nil {
		t.Fatal(err)
	}
	return account, id
}

func TestAssembleRejectsInvalidGround(t *testing.T) {
	ctx := t.Context()
	b := serviceFixture(t).boot(t)
	_, killer := b.newCharacterForTest(t, "stone", "Finch")
	// A row outside representable cells must fail the entire startup.
	_, err := b.store.CommitMobKill(ctx, store.MobKill{Operation: [16]byte{1}, KillerID: killer, MobID: int32(b.catalog.Mobs()[0].ID), At: time.Now().Unix(), Position: store.GroundPosition{X: 1 << 62}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := assemble(ctx, b)
	if r != nil {
		r.live.Close()
	}
	if err == nil || r != nil || b.availability.Ready() {
		t.Fatal("invalid ground admitted", err)
	}
}

func TestAssembleWorld(t *testing.T) {
	for _, mode := range []string{"classic", "procedural"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			f := serviceFixture(t)
			f.cfg.World.Mode = mode
			if mode == "procedural" {
				f.cfg.World.Seed = 527
			}
			b := f.boot(t)
			_, id := b.newCharacterForTest(t, "stone", "Finch")
			kill := store.MobKill{Operation: [16]byte{1}, KillerID: id, MobID: int32(b.catalog.Mobs()[0].ID), At: time.Now().Unix() - 360, Position: store.GroundPosition{X: 500, Z: 500}}
			if _, err := b.store.CommitMobKill(ctx, kill); err != nil {
				t.Fatal(err)
			}
			kill.Operation[0]++
			kill.At += 360
			kill.Drops = []store.MobLoot{{ProtoID: 3, Qty: 7}}
			loot, err := b.store.CommitMobKill(ctx, kill)
			if err != nil {
				t.Fatal(err)
			}
			r, err := assemble(ctx, b)
			if err != nil {
				t.Fatal(err)
			}
			defer r.live.Close()
			if b.availability.Ready() || r.engine.CurrentTick() != 0 || r.live.Engine != r.engine || r.players.AllowCompletion() {
				t.Fatal("premature admission")
			}
			if pop := r.engine.Population(); pop.Active != 148 || pop.Waiting != 0 {
				t.Fatal(pop)
			}
			if _, err := r.players.LoadPlayerBootstrap(ctx, id); !errors.Is(err, sim.ErrPersistenceUnavailable) {
				t.Fatal(err)
			}
			for _, node := range b.world.Landmarks().Nodes {
				cell, _ := world.CellForPosition(node.Position)
				found := 0
				for _, p := range r.live.Index.EntitiesInCell(cell) {
					if p.Kind == sim.KindManaNode && p.Proto == node.ID && p.Position == node.Position {
						found++
					}
				}
				if found != 1 {
					t.Fatal("missing or duplicate landmark", node)
				}
			}
			var items, corpses int
			cell, _ := world.CellForPosition(world.Vec3{X: 0.5, Z: 0.5})
			for _, p := range r.live.Index.EntitiesInCell(cell) {
				o, ok := r.engine.GroundObject(p.EntityID)
				if !ok {
					continue
				}
				if p.Position != o.Position || p.Kind != o.Kind || p.Tick != 0 {
					t.Fatal(p, o)
				}
				switch o.Kind {
				case sim.KindMobCorpse:
					corpses++
					if o.ID != loot.Mobs[0].ID || o.Mob != uint16(kill.MobID) {
						t.Fatal(o)
					}
				case sim.KindGroundItem:
					items++
					if o.ID != loot.Items[0].ID || o.Item.Qty != 7 {
						t.Fatal(o)
					}
					state, err := r.saver.Inspect(sim.AggregateKey{Kind: sim.AggregateItem, ID: o.ID})
					if err != nil || state != (sim.SaverEntrySnapshot{KnownRevision: o.Revision}) {
						t.Fatal(state, err)
					}
				}
			}
			if items != 1 || corpses != 1 {
				t.Fatal(items, corpses)
			}
			for _, ready := range []<-chan struct{}{r.deaths.Ready(), r.portals.Ready(), r.penalties.Ready()} {
				select {
				case <-ready:
					t.Fatal("worker started before supervision")
				default:
				}
			}
		})
	}
}
