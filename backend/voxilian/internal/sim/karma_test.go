package sim

import (
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestKarmaSourceActAndRemainder(t *testing.T) {
	for _, tc := range []struct {
		karma, act, swing int
		monster           bool
		delta             int
	}{
		{0, 0, 10, false, 0}, {21, 20, 6, true, 0}, {-21, -20, 6, true, 0},
		{0, 20, 6, true, 20}, {-10, 20, 6, true, 32}, {20, -50, 10, false, -487},
		{100, -100, 10, false, -4200}, {100, -100, 6, true, -150}, {-100, 100, 6, true, 150},
		{-40, -41, 4, false, 0}, {50, -51, 4, false, -131},
	} {
		got := karmaDelta(tc.karma, tc.act, tc.swing, tc.monster)
		if got != tc.delta {
			t.Fatal(tc, got)
		}
	}
	a := Advancement{KarmaRemainder: -90}
	k := a.addKarma(-20, 110)
	if k != -19 || a.KarmaRemainder != -80 {
		t.Fatal(k, a)
	}
	k = a.addKarma(0, 100)
	if k != 0 || a.KarmaRemainder != 20 {
		t.Fatal(k, a)
	}
	if a.addKarma(99, 150) != 100 || a.KarmaRemainder != 0 || a.addKarma(-99, -150) != -100 || a.KarmaRemainder != 0 {
		t.Fatal(a)
	}
	for _, bad := range []string{`{"karma_remainder":100}`, `{"karma_remainder":-100}`, `{"karma_remainder":null}`} {
		if _, err := DecodeAdvancement([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestConfirmedKillsUnlockHigherKarmaSchools(t *testing.T) {
	for _, sign := range []int{-1, 1} {
		var proposals []PlayerChange
		col := &fakeCollision{}
		h := testTraining(func(c PlayerChange) bool { proposals = append(proposals, c); return true })
		e, a, b := spellPair(t, EngineDeps{Progression: h, Collision: col})
		p, _ := e.registry.lookup(a)
		p.durable.Karma = int32(20 * sign)
		partner, _ := e.registry.lookup(b)
		m := creature(1006, 5)
		m.Level, m.Karma = 20, -100*sign
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		victim, _ := e.registry.lookup(e.population.slots[0].occupant)
		defeat := func() {
			t.Helper()
			p.recordFight(victim.id, dealtDamage)
			partner.recordFight(victim.id, dealtDamage)
			prior := len(proposals)
			e.recordDefeat(victim, p.id, m.Level, true, false)
			if len(proposals) != prior {
				t.Fatal("unconfirmed advancement")
			}
			e.confirmDefeat(victim)
			e.confirmDefeat(victim)
		}
		col.flags = func(world.Vec3) world.VolumeFlags { return world.NewbieArea }
		defeat()
		if len(proposals) != 0 {
			t.Fatal("newbie karma")
		}
		col.flags = nil
		school := SchoolShalille
		if sign < 0 {
			school = SchoolQor
		}
		if ok, _ := KarmaEligible(school, 6, int(p.durable.Karma)); ok {
			t.Fatal("already eligible")
		}
		for i := range 100 {
			defeat()
			if len(proposals) != i+1 || proposals[i].Token.EntityID != a {
				t.Fatal("expected only the killer", i, len(proposals))
			}
			if i == 0 {
				d := proposals[0].After.Durable
				state, err := DecodeAdvancement(d.Advancement)
				if err != nil || state.KarmaRemainder != 20*sign || d.Karma != int32(21*sign) || p.durable.Karma != int32(20*sign) {
					t.Fatal(d, state, err)
				}
			}
			if _, err := e.FinishPlayerChange(proposals[i].Token, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
			if ok, _ := KarmaEligible(school, 6, int(p.durable.Karma)); ok {
				break
			}
		}
		if ok, _ := KarmaEligible(school, 6, int(p.durable.Karma)); !ok || partner.durable.Karma != 20 {
			t.Fatal("gate not reachable", p.durable, partner.durable)
		}
	}
}
