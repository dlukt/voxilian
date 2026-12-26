package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func hazardProfile(key string, id uint16) SpellProfile {
	s := fieldProfile(key, id)
	s.School, s.Harmful, s.Outlaw = 4, true, true
	return s
}
func TestHeatArmorEntryPulseAndExpiry(t *testing.T) {
	heat := hazardProfile("heat", 33)
	e, a, b := spellPair(t, EngineDeps{Equipment: func(id int32) (Equipment, bool) {
		return Equipment{Kind: EquipArmor, Slot: "chest", Heat: 4}, id == 2304
	}}, heat)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	q.durable.Items = []PlayerInventoryItemState{gearItem(2304, "chest")}
	payNow(t, e, a, a, 33)
	f := e.roomAt(p, "heat")
	if f == nil || f.duration != 6000 || q.vitals.HP != 40 {
		t.Fatal(f, q.vitals)
	}
	period := (170 - f.power) / 10 * 20
	steps(t, e, period-1)
	if q.vitals.HP != 40 || q.perception.Effects&visualHeat == 0 {
		t.Fatal(q.vitals, q.perception)
	}
	e.Step()
	if q.vitals.HP != 36 || p.vitals.HP != 40 {
		t.Fatal(p.vitals, q.vitals)
	}
	if err := e.relocate(q, world.Vec3{X: 21}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if q.perception.Effects&visualHeat != 0 {
		t.Fatal(q.perception)
	}
	if err := e.relocate(q, world.Vec3{X: 19}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if q.vitals.HP != 32 {
		t.Fatal("entry", q.vitals)
	}
	q.durable.Items = nil
	steps(t, e, period)
	if q.vitals.HP != 32 {
		t.Fatal("armor removed", q.vitals)
	}
}

func TestSandstormEntryAccuracyAndNonlethalPulses(t *testing.T) {
	sand := hazardProfile("sandstorm", 75)
	e, a, b := spellPair(t, EngineDeps{}, sand)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	payNow(t, e, a, a, 75)
	f := e.roomAt(p, "sandstorm")
	if f == nil || f.power != 45 || f.duration != 2500 || q.vitals.HP != 39 || q.vitals.Exertion != 10000 || p.vitals.HP != 39 || e.weatherAim(q) != 10 {
		t.Fatal(f, q.vitals, p.vitals, e.weatherAim(q))
	}
	q.healthArmed = false
	steps(t, e, 199)
	if q.vitals.HP != 39 || q.perception.Effects&visualSand == 0 {
		t.Fatal(q.vitals, q.perception)
	}
	e.Step()
	if q.vitals.HP != 37 || q.vitals.Vigor != 94 {
		t.Fatal(q.vitals)
	}
	if _, _, err := e.PlayerLoseHealth(b, 35, false); err != nil {
		t.Fatal(err)
	}
	q.healthArmed = false
	steps(t, e, 200)
	if q.vitals.HP != 1 {
		t.Fatal("lethal storm", q.vitals)
	}
	for _, draw := range []uint64{23, 24} {
		e.rng = &scriptRNG{vals: []uint64{draw}}
		if e.spoiledShot(q) != (draw == 23) {
			t.Fatal(draw)
		}
	}
	e.endArea(f)
	e.Step()
	if e.weatherAim(q) != 25 || q.perception.Effects&visualSand != 0 {
		t.Fatal(q.perception)
	}
}

func TestSandstormIgnoresProtectedOrBusyPlayer(t *testing.T) {
	for _, busy := range []bool{false, true} {
		e, a, b := spellPair(t, EngineDeps{}, hazardProfile("sandstorm", 75))
		p, _ := e.registry.lookup(b)
		if !busy {
			p.durable.Flags = 0
		}
		var held PlayerChange
		if busy {
			held, _ = p.holdChange(p.view(), 0, nil)
		}
		before := p.vitals
		payNow(t, e, a, a, 75)
		steps(t, e, 200)
		if p.vitals != before {
			t.Fatal("protected", p.vitals, before)
		}
		if busy {
			if _, err := e.FinishPlayerChange(held.Token, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
			e.Step()
			if p.vitals != before {
				t.Fatal("backlog", p.vitals, before)
			}
		} else if e.weatherAim(p) != 25 {
			t.Fatal("safety")
		}
	}
}
func TestMonsterSandstorm(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 0)
	s := hazardProfile("sandstorm", 75)
	e.spells = func(id uint16) (SpellProfile, bool) { return s, id == 75 }
	m, _ := e.registry.lookup(1)
	p, _ := e.registry.lookup(id)
	m.mob.slot.profile.Spells = []MobSpell{{ID: 75, Chance: 100}}
	if !e.tryMobCast(m, p, 0) || e.roomAt(p, s.Effect) == nil || p.vitals.HP != 39 || e.weatherAim(p) != 1 {
		t.Fatal(events, p.vitals)
	}
	if e.tryMobCast(m, p, 0) {
		t.Fatal("duplicate")
	}
	if err := e.RemoveEntity(1); err != nil || e.weatherAim(p) != 25 {
		t.Fatal(err)
	}
}

func TestSandstormOverlappingChecksAndFinalPartialPeriod(t *testing.T) {
	s := hazardProfile("sandstorm", 75)
	s.Duration = 25
	e, a, b := spellPair(t, EngineDeps{}, s)
	q, _ := e.registry.lookup(b)
	payNow(t, e, a, a, 75)
	e.stepWeather(q)
	q.healthArmed = false
	if q.vitals.HP != 39 {
		t.Fatal("double entry", q.vitals)
	}
	steps(t, e, 200)
	e.stepWeather(q)
	if q.vitals.HP != 37 {
		t.Fatal("double pulse", q.vitals)
	}
	q.healthArmed = false
	steps(t, e, 300)
	if q.vitals.HP != 37 || e.roomAt(q, "sandstorm") != nil || q.perception.Effects&visualSand != 0 {
		t.Fatal("final partial timer", q.vitals, q.perception)
	}
}
