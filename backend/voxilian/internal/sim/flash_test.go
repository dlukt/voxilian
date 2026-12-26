package sim

import "testing"

func flashProfile() SpellProfile {
	s := fieldProfile("flash", 113)
	s.School, s.Harmful, s.Outlaw = 5, true, true
	return s
}

func TestFlashInterruptsSongAndTrance(t *testing.T) {
	for _, tc := range []struct {
		song, protected bool
		roll            uint64
		hit             bool
	}{
		{true, false, 58, true}, {false, false, 58, true}, {false, false, 59, false}, {true, true, 0, false},
	} {
		s := flashProfile()
		focus := restoreProfile("mana_focus", 7)
		focus.CastMS = 5000
		e, a, b := spellPair(t, EngineDeps{}, s, focus, songProfile("invigorate", 175, 1))
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		if tc.protected {
			q.durable.Flags = 0
		}
		if tc.song {
			q.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
			payNow(t, e, b, b, 175)
		} else {
			plan, err := e.BeginCast(b, b, 7)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
		}
		paid := q.vitals.Mana
		e.rng = &scriptRNG{vals: []uint64{0, tc.roll}}
		payNow(t, e, a, a, 113)
		if (q.trance == nil && e.channel(b) == nil) != tc.hit || q.vitals.Mana != paid {
			t.Fatal(tc, q.trance, e.channel(b))
		}
		steps(t, e, 14)
		if p.perception.Effects&visualFlash == 0 || (q.perception.Effects&visualFlash != 0) != tc.hit {
			t.Fatal(tc, p.perception, q.perception)
		}
		e.Step()
		if (p.perception.Effects|q.perception.Effects)&visualFlash != 0 {
			t.Fatal("whiteout persisted")
		}
	}
}

func TestFlashMonsterHold(t *testing.T) {
	e, id, _ := spellPair(t, EngineDeps{}, flashProfile())
	normal, immune := creature(13, 1), creature(14, 2)
	immune.Flags = MobRevenant
	if err := e.InstallPopulation([]MobProfile{normal, immune}); err != nil {
		t.Fatal(err)
	}
	m, _ := e.registry.lookup(3)
	other, _ := e.registry.lookup(4)
	payNow(t, e, id, id, 113)
	if !m.heldAt(19) || m.heldAt(20) || other.heldAt(1) {
		t.Fatal(m.hold, other.hold)
	}
}
