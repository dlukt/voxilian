package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func bombProfile() SpellProfile {
	s := hazardProfile("mana_bomb", 68)
	s.School, s.Mana = 3, 0
	return s
}
func TestManaBombEligibilityRangeAndLoss(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{}, bombProfile())
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	c := fighter(t, e, 3, world.Vec3{X: 8.001}, 40, PlayerDurableState{Flags: FlagOutlaw})
	protected := fighter(t, e, 4, world.Vec3{X: 2}, 40, PlayerDurableState{})
	if err := e.SetPosition(b, world.Vec3{X: -8}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.PlayerLoseMana(a, 9); err != nil {
		t.Fatal(err)
	}
	if _, err := e.BeginCast(a, a, 68); !errors.Is(err, ErrActionDenied) || p.vitals.Mana != 11 {
		t.Fatal(err)
	}
	steps(t, e, 40)
	if _, _, err := e.PlayerGainMana(a, 20, true); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, a, 68)
	if p.vitals.Mana != 0 || q.vitals.Mana != 5 {
		t.Fatal(p.vitals, q.vitals)
	}
	for _, id := range []EntityID{c, protected} {
		v, _, _ := e.PlayerVitalsOf(id)
		if v.Mana != 20 {
			t.Fatal(id, v)
		}
	}
}
func TestManaBombMonsterPenaltyAndOrigin(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 500)
	s := bombProfile()
	m, _ := e.registry.lookup(1)
	p, _ := e.registry.lookup(id)
	p.durable.Flags |= FlagSafetyOff
	p.durable.Spells = []PlayerAbilityState{{ID: 68, Ability: 80}}
	e.spells = func(id uint16) (SpellProfile, bool) { return s, id == 68 }
	m.mob.slot.profile.Spells = []MobSpell{{ID: 68, Chance: 60}}
	if !e.tryMobCast(m, p, 0) || p.vitals.Mana != 0 || m.mob.mana != 12 {
		t.Fatal(events, p.vitals, m.mob.mana)
	}
	if _, _, err := e.PlayerGainMana(id, 20, true); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, id, id, 68)
	if e.mobChanceBase(m, 100) != 1100 {
		t.Fatal("missing penalty")
	}
	f, err := e.startArea(p, areaCast("antimagic_aura", 40), 15000)
	if err != nil || e.mobChanceBase(m, 100) != 1150 {
		t.Fatal(err)
	}
	m.mob.ai.attackDue = 300
	steps(t, e, 200)
	if e.mobChanceBase(m, 100) != 150 {
		t.Fatal("penalty survived deadline")
	}
	e.endArea(f)
}
