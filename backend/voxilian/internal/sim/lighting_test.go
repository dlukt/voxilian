package sim

import "testing"

func TestShadowFormUsesDefenderRoomAndAttackerVision(t *testing.T) {
	for _, tc := range []struct {
		room             string
		viewer, defender bool
		want             int
	}{
		{"", false, false, 30}, {"light", false, false, 10}, {"darkness", false, false, 97}, {"darkness", true, false, 10}, {"darkness", false, true, 97},
	} {
		shadow := restoreProfile("shadow_form", 76)
		vision := restoreProfile("night_vision", 4)
		room := fieldProfile(tc.room, 30)
		e, a, b := spellPair(t, EngineDeps{}, shadow, vision, room)
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		l, _ := e.loadout(q)
		neutral, err := l.defenseRating(q, true)
		if err != nil {
			t.Fatal(err)
		}
		payNow(t, e, b, b, 76)
		if tc.room != "" {
			payNow(t, e, a, a, 30)
		}
		steps(t, e, 40)
		if tc.viewer {
			payNow(t, e, a, a, 4)
		}
		if tc.defender {
			payNow(t, e, b, b, 4)
		}
		out, err := e.PlayerAttack(a, b)
		if err != nil || out.Defense-neutral != tc.want {
			t.Fatal(tc, out, neutral, err)
		}
		if tc.viewer {
			v := p.condition("night_vision", e.CurrentTick())
			if v == nil || v.amount != 92 || v.duration != 25500 {
				t.Fatal(v)
			}
		}
	}
}
func TestLightAndDarknessIndependentExpiry(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{}, fieldProfile("darkness", 38), fieldProfile("light", 30))
	q, _ := e.registry.lookup(b)
	payNow(t, e, a, a, 38)
	payNow(t, e, b, b, 30)
	if e.roomAt(q, "light") == nil || e.roomAt(q, "darkness") == nil {
		t.Fatal("mutual suppression")
	}
	steps(t, e, 1140)
	if e.roomAt(q, "light") == nil || e.roomAt(q, "darkness") != nil {
		t.Fatal("darkness duration")
	}
	steps(t, e, 570)
	if e.roomAt(q, "light") != nil {
		t.Fatal("light duration")
	}
}

type seeingObserver struct {
	changes map[EntityID][]Perception
}

func (s *seeingObserver) OnPlayerVitalsChange(PlayerVitalsEvent) {}
func (s *seeingObserver) OnPerception(id EntityID, old, next Perception) {
	s.changes[id] = append(s.changes[id], next)
}
func TestPerceptionEntryAndChange(t *testing.T) {
	obs := &seeingObserver{changes: make(map[EntityID][]Perception)}
	e, a, b := spellPair(t, EngineDeps{Vitals: obs}, fieldProfile("darkness", 38), restoreProfile("night_vision", 4))
	payNow(t, e, a, a, 38)
	p, _ := e.registry.lookup(a)
	c := fighter(t, e, 3, p.position, 40, PlayerDurableState{})
	v, err := e.PlayerView(c)
	if err != nil || v.Status.Perception.LightDelta != -67 {
		t.Fatal(v, err)
	}
	steps(t, e, 2)
	if len(obs.changes[a]) != 1 || len(obs.changes[b]) != 1 || len(obs.changes[c]) != 0 {
		t.Fatal(obs.changes)
	}
	payNow(t, e, b, b, 4)
	e.Step()
	got := obs.changes[b]
	if len(got) != 2 || got[1].LightDelta != 25 || len(obs.changes[a]) != 1 {
		t.Fatal(obs.changes)
	}
	e.endAreas(a)
	e.Step()
	if obs.changes[b][2].LightDelta != 91 || obs.changes[c][0] != (Perception{}) {
		t.Fatal(obs.changes)
	}
}
