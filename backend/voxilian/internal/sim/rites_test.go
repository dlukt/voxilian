package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestFinalRitesStrikesOnlyEligibleUndead(t *testing.T) {
	s := hazardProfile("final_rites", 133)
	s.School = 1
	col := &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
		if p.X == 8 {
			return world.NoMagic
		}
		return 0
	}}
	e, a, b := spellPair(t, EngineDeps{Collision: col}, s)
	var ms []MobProfile
	for i, x := range []float64{2, 4, 6, 8, 21, 10} {
		m := creature(uint16(1001+i), x)
		m.Karma = -60
		if i != 2 {
			m.Flags = MobUndead
		}
		if i == 1 {
			m.Resists = []ResistanceEntry{{IsSpell: true, Tag: ResistSpellHoly, Value: 50}}
		}
		if i == 5 {
			m.Karma = 100
		}
		ms = append(ms, m)
	}
	if err := e.InstallPopulation(ms); err != nil {
		t.Fatal(err)
	}
	corpse := GroundObject{Kind: KindCorpse, ID: 5, Victim: 3, ExpiresAt: 60}
	if err := e.InstallGround([]GroundObject{corpse}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, a, s.ID)
	for i, want := range []int{7, 3, 0, 0, 0, 0} {
		mob, err := e.Mob(e.population.slots[i].occupant)
		if err != nil || mob.MaxHP-mob.HP != want {
			t.Fatal(i, mob, err)
		}
	}
	q, _ := e.registry.lookup(b)
	if q.vitals.HP != 40 || len(e.ground.objects) != 1 {
		t.Fatal("bystander or corpse affected")
	}
}
