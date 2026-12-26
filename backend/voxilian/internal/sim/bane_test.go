package sim

import "testing"

func TestSchoolBanesLiveAndExpiry(t *testing.T) {
	for _, tc := range []struct {
		effect        string
		id            uint16
		school, other int
		karma         int32
	}{
		{"qorbane", 119, 1, 2, 40}, {"shalillebane", 118, 2, 1, -40},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			s := harmfulProfile(tc.effect, tc.id, "room")
			s.School, s.Level, s.Range, s.Outlaw = tc.school, 4, 20, tc.school == 2
			focus := restoreProfile("mana_focus", 7)
			focus.School, focus.Level = tc.other, 3
			var events []CombatEvent
			e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s, focus)
			p, _ := e.registry.lookup(a)
			q, _ := e.registry.lookup(b)
			p.durable.Karma = tc.karma
			q.durable.Karma = -tc.karma
			payNow(t, e, a, a, s.ID)
			f := e.roomAt(q, tc.effect)
			if f == nil || f.power != 44 || f.duration != 1770 {
				t.Fatal(f)
			}
			payNow(t, e, b, b, 7)
			last := events[len(events)-1]
			if last.Effect != EffectHit || last.Source != a || last.Target != b || last.Spell != s.ID || last.Amount != 3 || q.vitals.HP != 37 || q.condition("mana_focus", e.CurrentTick()) != nil {
				t.Fatal(events, q.vitals)
			}
			// The source's safety protects a lawful caster.
			steps(t, e, 40)
			q.durable.Flags = 0
			payNow(t, e, b, b, 7)
			if q.vitals.HP != 37 || q.condition("mana_focus", e.CurrentTick()) == nil {
				t.Fatal("safety", q.vitals)
			}
			e.breakTrance(q)
			q.durable.Flags = FlagOutlaw
			steps(t, e, 1730)
			if !f.ended {
				t.Fatal("field did not expire")
			}
			hp := q.vitals.HP
			payNow(t, e, b, b, 7)
			if q.vitals.HP != hp {
				t.Fatal("expired field caused feedback")
			}
		})
	}
}

func TestSchoolBaneCreatureAfterCast(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 2000)
	e.Step()
	m, _ := e.registry.lookup(1)
	p, _ := e.registry.lookup(id)
	hp := m.mob.hp
	m.trance.spell.School = 2
	m.trance.spell.Level = 1
	if _, err := e.startArea(p, &pendingCast{spell: harmfulProfile("qorbane", 119, "room"), power: 42}, 5000); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 30)
	if len(events) != 3 || events[2].Spell != 119 || events[2].Amount != 1 || m.mob.hp != hp-1 {
		t.Fatal(events, m.mob.hp, hp)
	}
}
