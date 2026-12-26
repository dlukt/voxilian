package sim

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestHuntNamedPrismAndLiveMovement(t *testing.T) {
	s := prismProfile()
	s.ID, s.School, s.Effect, s.Harmful = 134, 3, "hunt", true
	notices := map[EntityID][]string{}
	e, a, b := spellPair(t, EngineDeps{Notice: func(id EntityID, text string) { notices[id] = append(notices[id], text) }}, s)
	d := fighter(t, e, 3, world.Vec3{}, 40, PlayerDurableState{Spells: []PlayerAbilityState{{ID: 134, Ability: 80}}})
	q := fighter(t, e, 4, world.Vec3{}, 40, PlayerDurableState{Spells: []PlayerAbilityState{{ID: 134, Ability: 80}}})
	target, _ := e.registry.lookup(q)
	target.name, target.spokenName = "Lyra", "lyra"
	if err := e.InstallGround([]GroundObject{prismObject(555, world.Vec3{X: 1})}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, a, s.ID)
	if len(notices[a]) != 1 || e.channel(a) != nil {
		t.Fatal(notices)
	}
	req := ChatRequest{Speaker: ChatViewer{Entity: a}, Channel: ChatSpeech, Text: "LYRA", Viewers: []ChatViewer{{Entity: b}, {Entity: q}}}
	if got, err := req.apply(e); err != nil || len(got) != 0 {
		t.Fatal(err, got)
	}
	if _, err := e.BeginCast(q, q, s.ID); err == nil {
		t.Fatal("quarry joined")
	}
	payNow(t, e, b, b, s.ID)
	payNow(t, e, d, d, s.ID)
	r := e.rituals[5]
	if r == nil || len(r.members) != 3 {
		t.Fatal(r)
	}
	r.charge = 5000
	e.Step()
	if len(e.rituals) != 0 || len(notices[q]) != 1 {
		t.Fatal(notices)
	}
	check := func(id EntityID, pos string) {
		t.Helper()
		lines := notices[id]
		if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], pos) {
			t.Fatal(id, lines, pos)
		}
	}
	for _, id := range []EntityID{a, b, d} {
		check(id, "cell (0, 0)")
	}
	if err := e.RemoveEntity(d); err != nil {
		t.Fatal(err)
	}
	if err := e.relocate(target, world.Vec3{X: 34}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	check(a, "cell (1, 0)")
	check(b, "cell (1, 0)")
	check(d, "cell (0, 0)")
	n := len(notices[b])
	steps(t, e, 5)
	if len(notices[b]) != n {
		t.Fatal("repeated stationary location")
	}
	if err := e.RemoveEntity(q); err != nil {
		t.Fatal(err)
	}
	e.Step()
	check(a, "ended")
	check(b, "ended")
}

func TestHuntDelayAndTimeout(t *testing.T) {
	s := prismProfile()
	s.ID, s.School, s.Effect, s.Harmful, s.CastMS = 134, 3, "hunt", true, 10000
	var log []string
	e, a, b := spellPair(t, EngineDeps{Notice: func(id EntityID, text string) { log = append(log, text) }}, s)
	p, _ := e.registry.lookup(a)
	p.name, p.spokenName = "Eir", "eir"
	if err := e.InstallGround([]GroundObject{prismObject(555, world.Vec3{})}); err != nil {
		t.Fatal(err)
	}
	plan, err := e.BeginCast(a, a, s.ID)
	if err != nil || plan.TranceTicks < 1 {
		t.Fatal(plan, err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	steps(t, e, int(plan.TranceTicks)-1)
	if len(log) != 0 {
		t.Fatal(log)
	}
	e.Step()
	if len(log) != 1 || p.trance == nil || p.trance.choice == nil {
		t.Fatal(log)
	}
	steps(t, e, 200)
	if p.trance != nil || e.channel(a) != nil || len(log) != 2 {
		t.Fatal(log)
	}
	if err = e.joinRitual(p, &pendingCast{spell: s, choice: &spokenChoice{answer: "Eir"}}); err == nil {
		t.Fatal("self hunt")
	}
	q, _ := e.registry.lookup(b)
	q.name, q.spokenName = "Abel", "abel"
	if err = e.joinRitual(p, &pendingCast{spell: s, choice: &spokenChoice{answer: "Abel"}}); err != nil {
		t.Fatal(err)
	}
	if err = e.RemoveEntity(b); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if e.channel(a) != nil || len(e.ground.claims) != 0 {
		t.Fatal("departed target retained a claim")
	}
}
