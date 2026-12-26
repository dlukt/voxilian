package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestMoodSongsUseOneEntryRollAndTargetKarma(t *testing.T) {
	for _, tc := range []struct {
		effect  string
		karma   int32
		roll    uint64
		boosted bool
	}{
		{"mirth", -10, 61, true}, {"mirth", -10, 62, false}, {"mirth", 0, 0, false}, {"mirth", 10, 0, false},
		{"melancholy", 10, 61, true}, {"melancholy", -10, 0, false},
	} {
		s := songProfile(tc.effect, 179, 2)
		rng := &scriptRNG{vals: []uint64{0, tc.roll, tc.roll}}
		e, a, b := spellPair(t, EngineDeps{RNG: rng}, s)
		singer, _ := e.registry.lookup(a)
		singer.durable.Karma = tc.karma
		singer.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
		payNow(t, e, a, a, s.ID)
		steps(t, e, 5)
		if rng.at != 3 {
			t.Fatal(tc, "expected success and two occupants", rng.at)
		}
		e.rng = &scriptRNG{vals: []uint64{0, 0, 4}}
		r, err := e.PlayerAttack(b, a)
		offense, raw := 160, 1
		if tc.boosted {
			offense, raw = 260, 6
		}
		if err != nil || r.Offense != offense || r.Raw != raw || r.Applied != raw {
			t.Fatal(tc, r, err)
		}
		// The damage disrupted the performance, so a second attack loses the bonus.
		steps(t, e, 40)
		e.rng = &scriptRNG{}
		r, err = e.PlayerAttack(b, a)
		if err != nil || r.Offense != 160 || r.Raw != 1 {
			t.Fatal(tc, r, err)
		}
	}
}

func TestMirthRerollsOnlyAfterLeaving(t *testing.T) {
	s := songProfile("mirth", 179, 2)
	e, a, b := spellPair(t, EngineDeps{}, s)
	p, _ := e.registry.lookup(a)
	p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
	payNow(t, e, a, a, s.ID)
	q, _ := e.registry.lookup(b)
	rng := &scriptRNG{vals: []uint64{99}}
	e.rng = rng
	steps(t, e, 10)
	if rng.at != 0 || !q.listener.affected {
		t.Fatal(q.listener, rng.at)
	}
	if err := e.relocate(q, world.Vec3{X: 23}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if q.listener.area != nil {
		t.Fatal("did not leave")
	}
	if err := e.relocate(q, world.Vec3{X: 20}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 12)
	if rng.at != 1 || q.listener.affected || q.listener.area == nil {
		t.Fatal(q.listener, rng.at)
	}
}
