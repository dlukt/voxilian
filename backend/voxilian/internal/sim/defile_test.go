package sim

import "testing"

func TestDefileRewardAfterCommitAndRecentVictims(t *testing.T) {
	var proposal PlayerChange
	practices := 0
	h := testTraining(func(c PlayerChange) bool { return false })
	h.Lookup = func(ref AbilityRef) (AbilityProfile, bool) { practices++; return AbilityProfile{}, false }
	s := corpseSpell("defile", 49)
	s.Mana = 0
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, AutomaticChanges: func(c PlayerChange) bool { proposal = c; return true }, Progression: h}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	cast := func(victim CharacterID, outcome ChangeOutcome, wantPractice bool) {
		t.Helper()
		id := playerBody(t, e, victim, true)
		practices = 0
		p.durable.Karma = 20
		p.durable.Advancement = []byte("{}")
		p.vitals.Mana = 20
		before := p.durable.Karma
		payNow(t, e, a, id, 49)
		if !proposal.Corpse.RequireGood || proposal.Corpse.Victim != victim || proposal.After.Status.Vitals.Mana != 44 || p.vitals.Mana != 20 {
			t.Fatal(proposal, p.vitals)
		}
		if _, err := e.BeginCast(b, id, s.ID); err == nil {
			t.Fatal("already claimed")
		}
		if _, err := e.FinishPlayerChange(proposal.Token, outcome); err != nil {
			t.Fatal(err)
		}
		if (practices > 0) != wantPractice {
			t.Fatal(victim, practices, wantPractice)
		}
		if outcome == ChangeAborted {
			if p.vitals.Mana != 20 || p.durable.Karma != before {
				t.Fatal("rollback")
			}
			e.removeGround(id)
		} else if p.vitals.Mana != 44 || (p.durable.Karma < before) != wantPractice {
			t.Fatal(victim, p.vitals, p.durable, before)
		}
		steps(t, e, 40)
	}
	cast(3, ChangeAborted, false)
	cast(3, ChangeCommitted, true)
	cast(3, ChangeCommitted, false)
	for victim := CharacterID(4); victim <= 8; victim++ {
		cast(victim, ChangeCommitted, true)
	}
	cast(3, ChangeCommitted, true)
	if q.vitals.Mana != 20 {
		t.Fatal(q.vitals)
	}
}
func TestDefileRejectsNeutralAndTripleMana(t *testing.T) {
	s := corpseSpell("defile", 49)
	s.Mana = 0
	e, a, _ := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, AutomaticChanges: func(PlayerChange) bool { return true }}, s)
	id := playerBody(t, e, 9, false)
	if _, err := e.BeginCast(a, id, 49); err == nil {
		t.Fatal("neutral victim")
	}
	steps(t, e, 40)
	e.removeGround(id)
	id = playerBody(t, e, 9, true)
	p, _ := e.registry.lookup(a)
	p.vitals.Mana = p.vitals.MaxMana * 3
	if _, err := e.BeginCast(a, id, 49); err == nil {
		t.Fatal("already at limit")
	}
}
