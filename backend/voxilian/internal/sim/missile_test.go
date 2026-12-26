package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestInnateMissileRangesChanceAndVisibility(t *testing.T) {
	for _, tc := range []struct {
		kind       MobTraits
		rangeM     float64
		draw       uint64
		wall, fire bool
	}{
		{MobChiefSpear, 25, 0, false, true}, {MobChiefSpear, 26, 0, false, false}, {MobChiefSpear, 12, 1, false, false},
		{MobIceSpear, 8, 0, false, true}, {MobIceSpear, 9, 0, true, false}, {MobIceSpear, 10, 4, false, false},
		{MobRock, 10, 48, false, true}, {MobRock, 10, 49, false, false}, {MobRock, 10.01, 0, false, false},
	} {
		var events []CombatEvent
		ground := &fakeCollision{solid: func(p world.Vec3) bool { return tc.wall && p.X > 3 && p.X < 4 }, flags: func(world.Vec3) world.VolumeFlags { return world.NoMagic }}
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: ground, CombatEvents: func(ev CombatEvent) { events = append(events, ev) }})
		m := creature(13, 0)
		m.Flags = MobImmobile | tc.kind
		m.MinDamage, m.MaxDamage = 5, 5
		m.Exposures = []Exposure{{Kind: "poison", OneIn: 1, Amount: 3000, Seconds: 10}}
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		id := fighter(t, e, 3, world.Vec3{X: tc.rangeM}, 40, PlayerDurableState{})
		a, _ := e.registry.lookup(1)
		a.mob.ai.target = id
		e.rng = &scriptRNG{vals: []uint64{tc.draw, 0, 0}}
		e.Step()
		v, _, _ := e.PlayerVitalsOf(id)
		if (v.HP == 35) != tc.fire || v.Vigor != 100 || a.mob.mana != m.Mana || (len(events) == 1) != tc.fire {
			t.Fatal(tc, v, a.mob.mana, events)
		}
	}
}
func TestIceSpearRegeneratesEvenAfterMiss(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	e.tick.Store(^uint32(0) - 50)
	m := creature(13, 0)
	m.Flags = MobAggressive | MobImmobile | MobIceSpear
	m.MinDamage, m.MaxDamage = 5, 5
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	a := fighter(t, e, 1, world.Vec3{X: 8}, 40, PlayerDurableState{})
	rng := &scriptRNG{vals: []uint64{0, 99, 0, 0, 0}}
	e.rng = rng
	steps(t, e, 220)
	v, _, _ := e.PlayerVitalsOf(a)
	if v.HP != 40 || rng.at != 2 {
		t.Fatal(v, rng.at)
	}
	e.Step()
	v, _, _ = e.PlayerVitalsOf(a)
	if v.HP != 35 || rng.at != 5 {
		t.Fatal(v, rng.at)
	}
}

func TestOnlyOneInnateMissilePerCreature(t *testing.T) {
	m := creature(13, 0)
	m.Flags = MobChiefSpear | MobRock
	if m.Validate() == nil {
		t.Fatal("ambiguous missile type")
	}
}
