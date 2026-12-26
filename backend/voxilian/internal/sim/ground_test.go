package sim

import (
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestGroundInstallationAndExpiry(t *testing.T) {
	now := int64(100)
	var events []WorldEvent
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(1), Clock: newManualClock(), DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, WorldEvents: func(ev WorldEvent) { events = append(events, ev) }})
	item := GroundObject{Kind: KindGroundItem, ID: 77, Position: world.Vec3{X: 1}, Item: gearItem(77, ""), Victim: 2, ProtectedUntil: 700, Revision: 3}
	corpse := GroundObject{Kind: KindCorpse, ID: 77, Position: item.Position, Victim: 2, ExpiresAt: 700}
	invalid := corpse
	invalid.Position.Z = math.NaN()
	if err := e.InstallGround([]GroundObject{item, invalid}); err == nil || len(events) != 0 {
		t.Fatal("partial installation")
	}
	for range 2 {
		if err := e.InstallGround([]GroundObject{item, corpse}); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 2 || events[0].Entity == events[1].Entity || events[0].Proto != 77 || events[0].Kind != KindGroundItem {
		t.Fatalf("events %+v", events)
	}
	ground, ok := e.GroundObject(events[0].Entity)
	if !ok || ground.Victim != 2 || ground.Revision != 3 {
		t.Fatal(ground)
	}
	item.Item.Enchants[0] = 'x'
	ground.Item.Enchants[0] = 'y'
	if current, _ := e.GroundObject(events[0].Entity); string(current.Item.Enchants) != "{}" {
		t.Fatal("world object mutable")
	}
	player := fighter(t, e, 3, item.Position, 30, PlayerDurableState{})
	if player == events[1].Entity || player == events[0].Entity {
		t.Fatal("shared identity alias")
	}
	now = 699
	e.Step()
	if len(events) != 2 {
		t.Fatal("early expiry")
	}
	now = 700
	e.Step()
	if len(events) != 3 || events[2].Entity != events[1].Entity || !events[2].Removed {
		t.Fatal(events)
	}
	if _, ok := e.GroundObject(events[1].Entity); ok {
		t.Fatal("stale corpse")
	}
	if _, ok := e.GroundObject(events[0].Entity); !ok {
		t.Fatal("lost ground item")
	}
	if err := e.InstallGround([]GroundObject{corpse}); err != nil || len(events) != 3 {
		t.Fatal("resurrected expired corpse")
	}
}
