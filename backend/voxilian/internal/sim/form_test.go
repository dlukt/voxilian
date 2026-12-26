package sim

import "testing"

func formProfile(effect string, id uint16) SpellProfile {
	s := restoreProfile(effect, id)
	s.Target, s.School, s.CastMS = "self", 5, 6000
	return s
}
func formBeast(id uint16, key string, level int) MobProfile {
	m := creature(id, 0)
	m.Key, m.Level, m.Spawns, m.Flags = key, level, nil, MobMorphable
	return m
}
func startForm(t *testing.T, e *Engine, id EntityID, spell uint16) uint32 {
	t.Helper()
	plan, err := e.BeginCast(id, id, spell)
	if err != nil || !plan.Roll.Success || plan.TranceTicks < 1 {
		t.Fatal(plan, err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	return plan.TranceTicks
}

func TestSteeringIllusionaryFormIsPrivate(t *testing.T) {
	s := formProfile("illusionary_form", 77)
	e, a, b := spellPair(t, EngineDeps{}, s)
	unavailable := formBeast(5, "dragon", 10)
	unavailable.Flags = 0
	if err := e.InstallPopulation([]MobProfile{formBeast(7, "rat", 6), unavailable, formBeast(8, "wizard", 50), formBeast(9, "spider", 32)}); err != nil {
		t.Fatal(err)
	}
	duration := startForm(t, e, a, s.ID)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	say := func(text string) {
		t.Helper()
		r := ChatRequest{Speaker: ChatViewer{Entity: a}, Channel: ChatSpeech, Text: text, Viewers: []ChatViewer{{Entity: b}}}
		if got, err := r.apply(e); err != nil || len(got) != 0 {
			t.Fatal(err, got)
		}
	}
	say("dragon")
	say("wizard")
	if p.trance == nil {
		t.Fatal("unavailable form")
	}
	say("Spider")
	if p.trance != nil {
		t.Fatal("steering did not resolve")
	}
	if v := q.look(0).Project(p.look(0), KindPlayer); v != (VisualState{Flags: 64, Kind: KindHostile, Proto: 9}) {
		t.Fatal(v)
	}
	if c := p.condition(s.Effect, 0); c == nil || c.duration != 85*20 {
		t.Fatal(c)
	}
	startForm(t, e, b, s.ID)
	steps(t, e, int(duration))
	if v := p.look(duration).Project(q.look(duration), KindPlayer); v.Proto != 7 {
		t.Fatal(v)
	}
	if _, err := e.BeginCast(a, a, s.ID); err == nil {
		t.Fatal("replaced active disguise")
	}
	steps(t, e, 1700-int(duration))
	if v := q.look(1700).Project(p.look(1700), KindPlayer); v != (VisualState{}) {
		t.Fatal("stale", v)
	}
}
func TestFormWeightBoundariesAndMissingRoster(t *testing.T) {
	for _, tc := range []struct{ level, want int }{{1, 1}, {52, 52}, {53, 50}, {78, 1}, {128, 0}} {
		if got := formWeight(40, tc.level, false); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	s := formProfile("illusionary_form", 77)
	e, a, _ := spellPair(t, EngineDeps{}, s)
	if _, err := e.BeginCast(a, a, s.ID); err == nil {
		t.Fatal("missing roster")
	}
}
