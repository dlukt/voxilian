package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestInnateBossControlRangeAndContact(t *testing.T) {
	for _, tc := range []struct {
		kind    MobTraits
		rangeM  float64
		noMagic bool
		draws   []uint64
		seconds int
		hit     bool
	}{
		{MobLich, 1, false, []uint64{0, 10}, 20, false},
		{MobLich, 1, false, []uint64{1, 0, 0}, 0, true},
		{MobLich, 12, false, []uint64{10}, 20, false},
		{MobLich, 12, true, []uint64{0}, 0, false},
		{MobLupoggKing, 1, false, []uint64{0, 15}, 45, false},
		{MobLupoggKing, 1, false, []uint64{11, 0, 0}, 0, true},
		{MobLupoggKing, 32, false, []uint64{0}, 30, false},
		{MobLupoggKing, 33, false, []uint64{0}, 0, false},
	} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
		m := creature(13, 0)
		m.Flags = MobAggressive | MobImmobile | MobHyperAggro | tc.kind
		m.MinDamage, m.MaxDamage = 3, 3
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		id := fighter(t, e, 3, world.Vec3{X: tc.rangeM}, 40, PlayerDurableState{})
		if tc.noMagic {
			e.collision = conditionGround(world.NoMagic)
		}
		e.rng = &scriptRNG{vals: tc.draws}
		e.Step()
		p, _ := e.registry.lookup(id)
		x := p.hold
		if tc.kind == MobLich {
			x = p.condition("blind", 1)
		}
		if (x == nil) != (tc.seconds == 0) || x != nil && x.duration != uint32(20*tc.seconds) || (p.vitals.HP == 37) != tc.hit {
			t.Fatal(tc, x, p.vitals)
		}
		mon, _ := e.Mob(1)
		if mon.Mana != m.Mana || mon.Activity == MobCasting {
			t.Fatal(mon)
		}
	}
}
func TestBossDoesNotRefreshInnateControl(t *testing.T) {
	for _, kind := range []MobTraits{MobLich, MobLupoggKing} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
		m := creature(13, 0)
		m.Flags = MobAggressive | MobImmobile | kind
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		id := fighter(t, e, 3, world.Vec3{X: 8}, 40, PlayerDurableState{})
		steps(t, e, 44)
		p, _ := e.registry.lookup(id)
		x := p.hold
		if kind == MobLich {
			x = p.condition("blind", 44)
		}
		if x == nil || x.start != 1 {
			t.Fatal(kind, x)
		}
	}
}

func TestBossProfileRejectsDoubleRegistration(t *testing.T) {
	for _, tc := range []struct {
		flags MobTraits
		id    uint16
	}{{MobLich, 46}, {MobLupoggKing, 47}, {MobLich | MobLupoggKing, 14}, {MobLich | MobRock, 14}} {
		m := creature(13, 0)
		m.Flags, m.Spells = tc.flags, []MobSpell{{tc.id, 50}}
		if m.Validate() == nil {
			t.Fatal(tc)
		}
	}
}
