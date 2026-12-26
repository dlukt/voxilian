package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func corpseSpell(key string, id uint16) SpellProfile {
	s := restoreProfile(key, id)
	s.Target, s.Range = "corpse", 3
	return s
}
func playerBody(t *testing.T, e *Engine, victim CharacterID, good bool) EntityID {
	t.Helper()
	err := e.InstallGround([]GroundObject{{Kind: KindCorpse, ID: 500, Victim: victim, ExpiresAt: 700, Position: world.Vec3{X: 1}, WasGood: good}})
	if err != nil {
		t.Fatal(err)
	}
	return e.ground.byKey[groundKey{KindCorpse, 500}]
}

func TestPortalSpellConfirmationAndRetry(t *testing.T) {
	r := &fakePortalReservation{}
	var result []CombatEffect
	deps := EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }, ReservePortal: func() (PortalOfLifeWorkReservation, error) { return r, nil }}, CombatEvents: func(ev CombatEvent) {
		if ev.Spell == 110 {
			result = append(result, ev.Effect)
		}
	}}
	e, a, b := spellPair(t, deps, corpseSpell("portal_of_life", 110))
	v, _ := portalAwaitingPlayer(t, e, 3, portalPending())
	id := playerBody(t, e, 3, false)
	payNow(t, e, a, id, 110)
	if len(result) != 1 || result[0] != EffectCastStarted || r.activates != 1 || r.prepares[0].Token.EntityID != v {
		t.Fatal(r, result)
	}
	if _, err := e.BeginCast(b, id, 110); err == nil {
		t.Fatal("concurrent portal")
	}
	if _, err := e.PlayerAbortPortalOfLifeAttempt(r.prepares[0].Token); err != nil || len(result) != 2 || result[1] != EffectCastFailed {
		t.Fatal(err, result)
	}
	steps(t, e, 40)
	payNow(t, e, b, id, 110)
	job := r.prepares[1]
	pending := job.PendingBefore
	pending.PortalUsed, pending.EffectiveCost = true, job.ExpectedEffectiveCost
	done := PortalOfLifeCompletion{Token: job.Token, Pending: pending}
	for _, want := range []PortalCompletionDisposition{PortalCompletionApplied, PortalCompletionDuplicate} {
		if d, err := e.PlayerAcceptPortalOfLifeCompletion(done); err != nil || d != want {
			t.Fatal(err, d)
		}
	}
	if len(result) != 4 || result[3] != EffectCastResolved {
		t.Fatal(result)
	}
	if _, err := e.BeginCast(a, id, 110); err == nil {
		t.Fatal("second benefit")
	}
	if _, ok := e.GroundObject(id); !ok {
		t.Fatal("portal consumed body")
	}
}

func TestCorpseSpellRechecksTarget(t *testing.T) {
	now := int64(100)
	r := &fakePortalReservation{}
	blocked := false
	col := &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
		if blocked && p.X == 1 {
			return world.NoMagic
		}
		return 0
	}}
	s := corpseSpell("portal_of_life", 110)
	s.CastMS = 500
	e, a, b := spellPair(t, EngineDeps{Collision: col, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }, ReservePortal: func() (PortalOfLifeWorkReservation, error) { return r, nil }}}, s)
	id := playerBody(t, e, 3, true)
	deny := func(dst EntityID) {
		t.Helper()
		if _, err := e.BeginCast(a, dst, s.ID); err == nil {
			t.Fatal("admitted", dst)
		}
		steps(t, e, 40)
	}
	deny(b)
	deny(0)
	deny(id)
	portalAlivePlayer(t, e, 3, portalPending())
	blocked = true
	deny(id)
	blocked = false
	p, _ := e.registry.lookup(a)
	p.position.X = -3
	deny(id)
	p.position.X = 0
	plan, err := e.BeginCast(a, id, s.ID)
	if err != nil || !plan.Roll.Success || plan.TranceTicks == 0 {
		t.Fatal(err, plan)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	now = 700
	steps(t, e, int(plan.TranceTicks))
	if r.activates != 0 || p.trance != nil {
		t.Fatal("expired corpse", r)
	}
}

func TestCorpseClaimOnlyConsumedOnConfirmation(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		var proposal PlayerChange
		e, a, b := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, AutomaticChanges: func(c PlayerChange) bool { proposal = c; return true }})
		id := playerBody(t, e, 3, true)
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		c := &pendingCast{spell: corpseSpell("defile", 49), target: id, power: 25}
		after := p.view()
		after.Durable.Karma = -50
		if err := e.beginCorpseChange(p, c, after); err != nil {
			t.Fatal(err)
		}
		if proposal.Corpse.ID != 500 || proposal.Corpse.Victim != 3 || proposal.Corpse.At != 100 || !proposal.Corpse.RequireGood || p.durable.Karma == -50 || len(e.ground.objects) != 1 {
			t.Fatal(proposal)
		}
		if err := e.beginCorpseChange(q, c, q.view()); err == nil {
			t.Fatal("second simultaneous claim")
		}
		_, err := e.FinishPlayerChange(proposal.Token, outcome)
		if (err != nil) != (outcome == ChangeUncertain) || len(e.ground.claims) != 0 {
			t.Fatal(err, e.ground.claims)
		}
		if _, ok := e.GroundObject(id); ok != (outcome == ChangeAborted) {
			t.Fatal(outcome, ok)
		}
		if (p.durable.Karma == -50) != (outcome == ChangeCommitted) || p.recoveryRequired != (outcome == ChangeUncertain) {
			t.Fatal(p.durable.Karma, p.recoveryRequired)
		}
	}
}

func TestCorpseQueueRejectionReturnsClaim(t *testing.T) {
	e, a, _ := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}, AutomaticChanges: func(PlayerChange) bool { return false }})
	id := playerBody(t, e, 3, true)
	p, _ := e.registry.lookup(a)
	c := &pendingCast{spell: corpseSpell("defile", 49), target: id}
	if err := e.beginCorpseChange(p, c, p.view()); err == nil || p.change != nil || len(e.ground.claims) != 0 || len(e.ground.objects) != 1 {
		t.Fatal(err, p.change, e.ground)
	}
}
