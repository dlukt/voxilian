package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func fatalTestRuntime(r **fakeDeathReservation) DeathRuntime {
	return DeathRuntime{Cost: 90, NowSeconds: func() int64 { return 1000 }, Underworld: world.Vec3{X: 512}, Reserve: func() (ImmediateDeathWorkReservation, error) { return *r, nil }}
}

func fatalTestCompletion(r *fakeDeathReservation) ImmediateDeathCompletion {
	c := r.gotCapture
	return ImmediateDeathCompletion{Token: c.Token, Placement: c.Placement, Vitals: c.Vitals, Durable: c.Durable, RuntimeInputs: r.gotInputs}
}

func TestDeathLinkCommittedPlayerDeath(t *testing.T) {
	var r *fakeDeathReservation
	link := fieldProfile("death_link", 111)
	link.School = 2
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: fatalTestRuntime(&r)}, link)
	p, _ := e.registry.lookup(a)
	p.durable.Karma = -50
	q, _ := e.registry.lookup(b)
	r = newFakeReservation(e, b)
	payNow(t, e, a, a, 111)
	field := e.roomAt(q, "death_link")
	if field == nil || field.duration != 116*20 {
		t.Fatal(field)
	}
	if _, _, err := e.PlayerLoseHealth(a, 15, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.PlayerLoseMana(a, 10); err != nil {
		t.Fatal(err)
	}
	before := p.vitals
	if res, err := e.damagePlayer(p, q, 40, 0, false); err != nil || !res.Killed || p.vitals != before {
		t.Fatal(res, err, p.vitals)
	}
	e.endArea(field)
	// The listener's pending durable image must not lose the gain.
	held, err := p.holdChange(p.view(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.rng = &scriptRNG{vals: []uint64{0, 1}}
	for range 2 {
		if _, _, err = e.PlayerAcceptImmediateDeathCompletion(fatalTestCompletion(r)); err != nil || p.vitals != before {
			t.Fatal(err, p.vitals)
		}
	}
	if _, err = e.FinishPlayerChange(held.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if p.vitals.HP != before.HP+4 || p.vitals.Mana != before.Mana+8 {
		t.Fatal(before, p.vitals)
	}
}
func TestDeathLinkMobBenefit(t *testing.T) {
	for _, exclude := range []bool{false, true} {
		var req MobDefeat
		e, id, _ := spellPair(t, EngineDeps{DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 1000 }}, MobKills: func() (MobPermit, bool) {
			return MobPermit{Operation: [16]byte{1}, Submit: func(d MobDefeat) { req = d }}, true
		}}, fieldProfile("death_link", 111))
		m := creature(29, 0)
		if exclude {
			m.Flags |= MobNoAdvancement
		}
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(id)
		b, _ := e.registry.lookup(3)
		payNow(t, e, id, id, 111)
		_, _, _ = e.PlayerLoseHealth(id, 5, false)
		before := p.vitals
		if _, err := e.damageMob(p, b, 100, 0); err != nil || before != p.vitals {
			t.Fatal(err)
		}
		corpse := GroundObject{Kind: KindMobCorpse, Mob: m.ID, ID: 4, Position: req.Position, ExpiresAt: 1180}
		if err := e.FinishMobDefeat(req.Token, []GroundObject{corpse}); err != nil {
			t.Fatal(err)
		}
		if !exclude {
			before.HP++
			before.Mana++
		}
		if p.vitals != before {
			t.Fatal(p.vitals, before)
		}
	}
}
