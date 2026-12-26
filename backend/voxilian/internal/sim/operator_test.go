package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestOperatorTeleport(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	var updates []MovementUpdate
	e, a, _ := spellPair(t, EngineDeps{Collision: w, Movement: MovementSinkFunc(func(u MovementUpdate) { updates = append(updates, u) })})
	p, _ := e.registry.lookup(a)
	from := p.position
	generation := p.generation
	p.activeHeldDirs, p.hasPending = MoveDirRight, true
	dest := world.Vec3{X: 24, Z: 196}
	for _, bad := range []world.Vec3{{X: 1 << 30}, {Y: 1}, w.Landmarks().Underworld, {X: -87}} {
		if err := e.OperatorTeleport(p.characterID, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := e.OperatorTeleport(999, dest); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal(err)
	}
	p.recoveryRequired = true
	if err := e.OperatorTeleport(p.characterID, dest); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	p.recoveryRequired = false
	p.pendingDeath = &PendingDeathRuntime{}
	if err := e.OperatorTeleport(p.characterID, dest); err == nil {
		t.Error("left death hold")
	}
	p.pendingDeath = nil
	if p.position != from || !p.hasPending || len(updates) != 0 {
		t.Fatal("failed command mutated player")
	}
	if err := e.OperatorTeleport(p.characterID, dest); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || !updates[0].Remapped || updates[0].Position != dest || updates[0].EntityID != a || p.hasPending || p.activeHeldDirs != 0 || p.position != dest || p.generation == generation {
		t.Fatal(updates, p.position)
	}
	p.vitals.HP = 0
	if _, err := e.PlayerBeginDeathPersistence(a); err != nil {
		t.Fatal(err)
	}
	if err := e.OperatorTeleport(p.characterID, from); !errors.Is(err, ErrPlayerNotAlive) {
		t.Fatal(err)
	}
}

func TestOperatorTemporaryHostile(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	var seen []WorldEvent
	e, a, _ := spellPair(t, EngineDeps{Collision: w, WorldEvents: func(ev WorldEvent) { seen = append(seen, ev) }})
	m := creature(9, 104)
	m.Spawns[0].Center.Z = 28
	if err = e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	point := world.Vec3{X: 105, Z: 28}
	for _, bad := range []world.Vec3{w.Landmarks().Home, w.Landmarks().Underworld, {X: -87}, {X: 1 << 30}} {
		if _, err = e.OperatorSpawn(9, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if _, err = e.OperatorSpawn(500, point); err == nil {
		t.Error("unknown mob")
	}
	e.population.temporary = MaxPopulation - 1
	if _, err = e.OperatorSpawn(9, point); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	e.population.temporary = 0
	if len(seen) != 1 || e.Population().Active != 1 {
		t.Fatal(seen)
	}
	id, err := e.OperatorSpawn(9, point)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.registry.lookup(id)
	if err != nil || len(seen) != 2 || seen[1].Entity != id || seen[1].Position != point || p.mob.slot.profile.Flags&MobNoAdvancement == 0 || e.population.temporary != 1 {
		t.Fatal(seen, err)
	}
	e.elapsedTicks += 5998
	e.Step()
	if _, err = e.Mob(id); err != nil {
		t.Fatal("early expiry", err)
	}
	e.Step()
	if _, err = e.Mob(id); err == nil || e.Population().Active != 1 || e.Population().Waiting != 0 || e.population.temporary != 0 || !seen[len(seen)-1].Removed {
		t.Fatal(seen, err)
	}
	id, err = e.OperatorSpawn(9, point)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = e.registry.lookup(id)
	player, _ := e.registry.lookup(a)
	// No kill worker is configured. A permanent mob would require it.
	if r, err := e.damageMob(player, p, 10000, 0); err != nil || !r.Killed {
		t.Fatal(r, err)
	}
	if e.Population().Waiting != 0 || e.Population().Pending != 0 || e.population.temporary != 0 {
		t.Fatal(e.Population())
	}
}
