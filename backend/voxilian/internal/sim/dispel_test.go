package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestPurifyRollAndEligibility(t *testing.T) {
	s := restoreProfile("purify", 72)
	s.Target = "self"
	for _, roll := range []uint64{41, 42} {
		e, id := casterFixture(t, 0, s)
		if _, err := e.BeginCast(id, id, s.ID); !errors.Is(err, ErrActionDenied) {
			t.Fatal("unnecessary cast", err)
		}
		steps(t, e, 40)
		m := creature(1001, -1)
		m.Flags = MobAggressive | MobImmobile
		m.MinDamage, m.MaxDamage, m.Spawns[0].Respawn = 1, 1, 86400
		m.Exposures = []Exposure{{Kind: "palsy", OneIn: 1, Amount: 15, Seconds: 20}}
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		steps(t, e, 3)
		p, _ := e.registry.lookup(id)
		if p.combat.Might != 15 {
			t.Fatal("no disease")
		}
		p.touch = &timedSpell{duration: 500}
		e.rng = &scriptRNG{vals: []uint64{0, roll - 1}}
		payNow(t, e, id, 0, s.ID)
		if (p.combat.Might == 30) != (roll == 41) || p.touch == nil {
			t.Fatal(roll, p.combat, p.touch)
		}
	}
}

func TestPurgeOnPlayer(t *testing.T) {
	s := restoreProfile("purge", 168)
	s.Harmful = true
	e, a := casterFixture(t, 0, s)
	b := fighter(t, e, 2, world.Vec3{Z: -1}, 40, PlayerDurableState{Flags: FlagOutlaw})
	if _, err := e.BeginCast(a, b, s.ID); !errors.Is(err, ErrActionDenied) {
		t.Fatal("empty purge", err)
	}
	steps(t, e, 40)
	p, _ := e.registry.lookup(b)
	p.hold = &timedSpell{duration: 100}
	p.touch = &timedSpell{duration: 100}
	p.illusions = []timedSpell{{duration: 100, amount: 2}}
	payNow(t, e, a, b, s.ID)
	if p.hold == nil || p.touch != nil || len(p.illusions) != 1 {
		t.Fatal("removed unrelated effects")
	}
}

func TestMonsterPurgeGuaranteedOneInStableOrder(t *testing.T) {
	var events []CombatEvent
	rng := &scriptRNG{vals: []uint64{0, 0, 1, 99, 99}}
	e, b := mobCaster(t, &events, rng, 100, 0)
	e.spells = func(id uint16) (SpellProfile, bool) {
		return SpellProfile{ID: id, Effect: "purge", Harmful: true, Range: 10, Mana: 5}, true
	}
	p, _ := e.registry.lookup(b)
	p.touch = &timedSpell{spell: SpellProfile{ID: 21, Effect: "touch"}, duration: 100}
	p.conditions = map[string]*timedSpell{
		"resist_poison": {spell: SpellProfile{ID: 130, Effect: "resist_poison"}, amount: 80},
		"mana_focus":    {spell: focusSpell(0), power: 50},
		"poison":        {spell: SpellProfile{ID: 15, Effect: "poison", Harmful: true}, amount: 1000, next: 50},
	}
	e.Step()
	if len(events) != 2 || events[1].Effect != EffectCastResolved || events[1].Amount != 1 || focusOf(t, e, b) != 0 || p.touch == nil || p.conditions["resist_poison"] == nil || p.conditions["poison"] == nil || rng.at != 5 {
		t.Fatal(events, p.conditions, p.touch, rng.at)
	}
}
