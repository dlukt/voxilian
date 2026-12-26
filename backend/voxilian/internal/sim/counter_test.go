package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestDisablingSpellCounterStrength(t *testing.T) {
	for _, tc := range []struct {
		effect             string
		id                 uint16
		strength, duration int
	}{
		{"free_action", 151, 26, 153},
		{"eagle_eyes", 162, 43, 102},
	} {
		s := restoreProfile(tc.effect, tc.id)
		e, a, b := spellPair(t, EngineDeps{}, s)
		payNow(t, e, a, b, s.ID)
		p, _ := e.registry.lookup(b)
		x := p.condition(s.Effect, 0)
		if x == nil || x.amount != tc.strength || x.duration != uint32(20*tc.duration) {
			t.Fatal(tc, x)
		}
		hit, err := e.PlayerAttack(b, a)
		if err != nil || hit.Offense != 160 || hit.Applied != 1 {
			t.Fatal(hit, err)
		}
	}
}

func archerPair(t *testing.T, s SpellProfile) (*Engine, EntityID, EntityID, *PlayerChange) {
	t.Helper()
	var pending PlayerChange
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: rangedEquipment, Spells: func(id uint16) (SpellProfile, bool) { return s, id == s.ID }, AutomaticChanges: func(c PlayerChange) bool { pending = c; return true }})
	q := reagentStack(42, 13, 2)
	q.Slot = "quiver"
	bow := gearItem(10, "hand")
	bow.Hits = 100
	a := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{bow, q}, Skills: []PlayerAbilityState{{ID: 425, Ability: 80}, {ID: 456, Ability: 80}}})
	b := fighter(t, e, 2, world.Vec3{X: 15}, 40, PlayerDurableState{Flags: FlagOutlaw, Karma: 20, Spells: []PlayerAbilityState{{ID: int32(s.ID), Ability: 80}}})
	return e, a, b, &pending
}

func TestEagleEyesOnCommittedShot(t *testing.T) {
	s := restoreProfile("eagle_eyes", 162)
	e, a, b, pending := archerPair(t, s)
	payNow(t, e, b, a, s.ID)
	e.rng = &scriptRNG{vals: []uint64{0, 4}}
	hit, err := e.PlayerAttack(a, b)
	if err != nil || !hit.Pending || hit.Offense != 703 {
		t.Fatal(hit, err)
	}
	if _, err = e.FinishPlayerChange(pending.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	v, _, _ := e.PlayerVitalsOf(b)
	if v.HP != 28 {
		t.Fatal(v)
	}
}
