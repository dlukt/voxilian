package content

import (
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
)

func TestRegisteredSkills(t *testing.T) {
	c, err := Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	registered := []struct {
		id                  uint16
		level, chance, cost int
		req                 string
	}{
		{401, 2, 20, 0, "agility"}, {402, 4, 20, 0, "agility"}, {403, 50, 25, 2, "agility"},
		{404, 1, 60, 0, "agility"}, {405, 4, 50, 0, "stamina"}, {406, 6, 30, 10, "agility"},
		{421, 1, 20, 2, "agility"}, {422, 50, 12, 500, "agility"}, {425, 4, 50, 2, "aim"},
		{430, 1, 60, 5, "agility"}, {431, 50, 25, 2000, "agility"},
		{450, 2, 25, 2, "might"}, {451, 3, 30, 2, "aim"}, {452, 1, 40, 2, "might"},
		{453, 4, 20, 2, "agility"}, {454, 3, 30, 2, "might"}, {455, 3, 20, 2, "might"},
		{456, 5, 15, 2, "aim"}, {457, 2, 60, 2, "aim"},
	}
	if n := c.Counts().Skills; n != len(registered) {
		t.Fatal(n)
	}
	for _, r := range registered {
		spec, ok := c.Skill(r.id)
		if !ok || spec.School != 7 || int(spec.Level) != r.level || spec.Offered != (r.level <= 2) || spec.Offered && spec.InitialAbility != 10 {
			t.Fatalf("skill %d: %+v", r.id, spec)
		}
		profile, ok := c.Ability(sim.AbilityRef{ID: r.id})
		if !ok || profile.Requisite != r.req || profile.Chance != r.chance || profile.Excluded != (r.level == 50) || int(c.skills[r.id].Exertion) != r.cost {
			t.Fatalf("advancement %d: %+v", r.id, c.skills[r.id])
		}
	}
	for level, want := range []int{0, 4, 3, 3, 4, 1, 1} {
		if n := c.Available(7, level); n != want {
			t.Fatal(level, n)
		}
	}
	if _, ok := c.Skill(420); ok {
		t.Fatal("abstract default is not a registered skill")
	}
}

func TestSpecialExertionBounds(t *testing.T) {
	for _, r := range []struct {
		id    uint16
		level uint8
		cost  int32
		ok    bool
	}{
		{422, 50, 500, true}, {431, 50, 2000, true}, {422, 1, 500, false}, {422, 50, 501, false}, {431, 50, 1999, false}, {403, 50, 500, false}, {421, 1, 101, false},
	} {
		a := ability{Record: record{ID: r.id}, Level: r.level, Exertion: r.cost, School: 7}
		if a.valid(false) != r.ok {
			t.Fatal(r)
		}
	}
}
