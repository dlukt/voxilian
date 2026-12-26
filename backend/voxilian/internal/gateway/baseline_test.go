package gateway

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func entryPreview() sim.PlayerEntry {
	return sim.PlayerEntry{View: sim.PlayerView{Entity: sim.EntitySnapshot{ID: 99, CharacterID: 3001, IsPlayer: true, Position: world.Vec3{X: 1, Z: 3}}}}
}

func TestDetachedEntryBaseline(t *testing.T) {
	r, err := NewPresenceRegistry(testPolicy())
	if err != nil {
		t.Fatal(err)
	}
	index := NewPresentationIndex()
	for _, p := range []EntityPresentation{
		{EntityID: 900, Kind: sim.KindNPC, Proto: 2022, Position: world.Vec3{X: -20}},
		{EntityID: 105, Kind: sim.KindGroundItem, Proto: 7, Position: world.Vec3{X: -32}},
		{EntityID: 61, Kind: sim.KindManaNode, Proto: 16, Position: world.Vec3{X: 96}},
		{EntityID: 15, Kind: sim.KindPlayer, Position: world.Vec3{X: 128}},
	} {
		if err := index.Put(p); err != nil {
			t.Fatal(err)
		}
	}
	shops := &ShopCatalog{rows: map[uint16][]proto.ShopListingEntry{2022: {{Listing: 2201, Price: 200, Qty: 20}}}}
	plan, err := r.prepareBaseline(entryPreview(), index, shops)
	if err != nil {
		t.Fatal(err)
	}
	index.Remove(900)
	if err := index.Put(EntityPresentation{EntityID: 105, Kind: sim.KindGroundItem, Proto: 7, Position: world.Vec3{X: 33}}); err != nil {
		t.Fatal(err)
	}
	if r.Len() != 0 || len(r.Viewers(105)) != 0 || len(r.Subscribers(world.CellCoord{})) != 0 {
		t.Fatal("provisional presence escaped")
	}
	if len(plan.frames) != 49 || len(plan.shops) != 1 || plan.shops[0].Vendor != 4 || plan.shops[0].Listings[0].Listing != 2201 {
		t.Fatal(plan.shops, len(plan.frames))
	}
	cells, _ := BaseAOICells(world.CellCoord{})
	count := 0
	for i, f := range plan.frames {
		if f.Cell != proto.Cell(cells[i]) {
			t.Fatal("cell order", f)
		}
		count += len(f.Entities)
		switch f.Cell {
		case proto.Cell{X: -1}:
			if len(f.Entities) != 2 || f.Entities[0].Entity != 3 || f.Entities[0].Pos.X != -32000 || f.Entities[1].Entity != 4 || f.Entities[1].Proto != 2022 {
				t.Fatal(f)
			}
		case proto.Cell{}:
			if len(f.Entities) != 1 || f.Entities[0].Entity != 1 || f.Entities[0].Kind != sim.KindPlayer {
				t.Fatal(f)
			}
		case proto.Cell{X: 3}:
			if len(f.Entities) != 1 || f.Entities[0].Entity != 2 {
				t.Fatal(f)
			}
		}
	}
	if count != 4 {
		t.Fatal(count)
	}
	if _, err = r.activateBaseline(1, plan, worldRuntimeBase); err != nil {
		t.Fatal(err)
	}
	for i, id := range []sim.EntityID{99, 61, 105, 900} {
		h := NetEntityID(i + 1)
		if got, ok := r.ResolveHandle(1, h); !ok || got != id || len(r.Viewers(id)) != 1 {
			t.Fatal(h, id, got, ok)
		}
	}
	if _, err = r.activateBaseline(2, plan, worldRuntimeBase); !errors.Is(err, ErrCharacterAlreadyPresent) {
		t.Fatal(err)
	}
	if _, h, err := r.inventoryHandle(99, 321, false); err != nil || h != 5 {
		t.Fatal(h, err)
	}
	if h, created, err := r.EnsureVisible(1, 901); err != nil || !created || h != 6 {
		t.Fatal(h, err)
	}
	if _, err = r.Deactivate(1); err != nil || len(r.Viewers(900)) != 0 {
		t.Fatal("teardown", err)
	}
}

func TestBaselineRejectsUnencodableCellBeforePublication(t *testing.T) {
	r, _ := NewPresenceRegistry(testPolicy())
	i := NewPresentationIndex()
	for n := range proto.MaxArrayCount {
		if err := i.Put(EntityPresentation{EntityID: sim.EntityID(100 + n), Kind: sim.KindManaNode, Proto: 4}); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := r.prepareBaseline(entryPreview(), i, nil); err == nil || b != nil || r.Len() != 0 {
		t.Fatal("oversize cell")
	}
	i.Remove(100)
	if b, err := r.prepareBaseline(entryPreview(), i, nil); err != nil || b == nil {
		t.Fatal(err)
	}
	if err := i.Put(EntityPresentation{EntityID: 99, Kind: sim.KindPlayer}); err != nil {
		t.Fatal(err)
	}
	if b, err := r.prepareBaseline(entryPreview(), i, nil); err == nil || b != nil {
		t.Fatal("duplicate owner")
	}
}

func TestSnapshotCaptureSpansCellHandoffs(t *testing.T) {
	i := NewPresentationIndex()
	r, _ := NewPresenceRegistry(testPolicy())
	x := EntityPresentation{EntityID: 80, Kind: sim.KindManaNode, Proto: 16, Position: world.Vec3{X: -1}}
	if err := i.Put(x); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			x.Position.X = -x.Position.X
			if i.Put(x) != nil {
				return
			}
		}
	}()
	defer func() { close(stop); <-done }()
	for range 500 {
		plan, err := r.prepareBaseline(entryPreview(), i, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.subjects) != 2 || plan.handles[80] != 2 {
			t.Fatal("inconsistent read", plan.handles)
		}
	}
}
