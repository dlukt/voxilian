package sim

import "testing"

func seduceProfile() SpellProfile {
	s := harmfulProfile("seduce", 103, "combatant")
	s.School = 5
	return s
}

func TestSeductionFollowDrainAndRelease(t *testing.T) {
	for _, why := range []string{"leave", "distance", "mana", "dispel"} {
		t.Run(why, func(t *testing.T) {
			e, a, b := spellPair(t, EngineDeps{}, seduceProfile())
			m := creature(1007, 2)
			m.Level = 10
			if err := e.InstallPopulation([]MobProfile{m}); err != nil {
				t.Fatal(err)
			}
			id := e.population.slots[0].occupant
			p, _ := e.registry.lookup(a)
			ally, _ := e.registry.lookup(id)
			ai := &ally.mob.ai
			ai.target = b
			ally.trance = &pendingCast{spell: SpellProfile{ID: 3}}
			payNow(t, e, a, id, 103)
			if owner, _ := ally.controller(e.CurrentTick()); owner != a || ai.target != 0 || ally.trance != nil {
				t.Fatal("failed control", owner, ai, ally.trance)
			}
			if _, err := e.BeginCast(b, id, 103); err == nil {
				t.Fatal("stolen control")
			}
			before := p.vitals.Mana
			steps(t, e, 39)
			if p.vitals.Mana != before {
				t.Fatal("early drain", p.vitals)
			}
			e.Step()
			if p.vitals.Mana != before-1 {
				t.Fatal("missed drain", p.vitals)
			}
			switch why {
			case "leave":
				if err := e.RemoveEntity(a); err != nil {
					t.Fatal(err)
				}
			case "distance":
				p.position.X += 25
			case "mana":
				p.vitals.Mana = 0
				steps(t, e, 39)
			case "dispel":
				e.removeIllusions(ally, func() bool { return true })
			}
			e.Step()
			if owner, _ := ally.controller(e.CurrentTick()); owner != 0 || ally.mob.slot.occupant != id || e.Population().Active != 1 {
				t.Fatal("release changed the natural creature", owner, ally.mob)
			}
		})
	}
}

func TestSeducePlayerJustNotifiesBoth(t *testing.T) {
	notices := map[EntityID]int{}
	e, a, b := spellPair(t, EngineDeps{Notice: func(id EntityID, text string) {
		if text != "" {
			notices[id]++
		}
	}}, seduceProfile())
	payNow(t, e, a, b, 103)
	q, _ := e.registry.lookup(b)
	if q.condition("seduce", 0) != nil || notices[a] != 1 || notices[b] != 1 {
		t.Fatal(notices)
	}
}

func TestSeduceExceptionsAndFierceRetaliation(t *testing.T) {
	for _, id := range []uint16{1026, 1044, 1059, 1069, 1050, 1034, 1035, 1111} {
		e, a, _ := spellPair(t, EngineDeps{}, seduceProfile())
		m := creature(id, 2)
		m.Level = 100
		switch id {
		case 1050:
			m.Flags = MobRevenant
		case 1034:
			m.Flags = MobLich
		case 1035:
			m.Flags = MobLupoggKing
		}
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		mob := e.population.slots[0].occupant
		if id != 1111 {
			if _, err := e.BeginCast(a, mob, 103); err == nil {
				t.Fatal("excluded", id)
			}
			continue
		}
		payNow(t, e, a, mob, 103)
		b, _ := e.registry.lookup(mob)
		if b.mob.ai.target != a || b.condition("seduce", 0) != nil {
			t.Fatal("retaliation", b.mob.ai)
		}
	}
}
