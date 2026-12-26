package sim

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestSeanceNeedsConfirmedMurderAndConnectedTarget(t *testing.T) {
	var r *fakeDeathReservation
	var notices []string
	var dst []EntityID
	s := fieldProfile("seance", 154)
	e, a, b := spellPair(t, EngineDeps{DeathRuntime: fatalTestRuntime(&r), Notice: func(id EntityID, text string) { dst = append(dst, id); notices = append(notices, text) }}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.name = "Orion"
	p.durable.Flags = FlagSafetyOff
	q.durable.Flags = 0
	r = newFakeReservation(e, b)
	e.rng = &scriptRNG{vals: []uint64{99}}
	if result, err := e.damagePlayer(p, q, 40, 0, true); err != nil || !result.Killed {
		t.Fatal(result, err)
	}
	e.rng = &scriptRNG{}
	caster := fighter(t, e, 3, world.Vec3{X: 124}, 40, PlayerDurableState{Karma: 20, Spells: []PlayerAbilityState{{ID: 154, Ability: 80}}})
	if _, err := e.BeginCast(caster, caster, s.ID); err == nil {
		t.Fatal("unconfirmed killer")
	}
	if _, _, err := e.PlayerAcceptImmediateDeathCompletion(fatalTestCompletion(r)); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 40)
	payNow(t, e, caster, caster, s.ID)
	if len(notices) != 2 || dst[0] != a || dst[1] != caster || !strings.Contains(notices[1], "Orion") || !strings.Contains(notices[1], "cell (0, 0)") {
		t.Fatal(notices, dst)
	}
	if err := e.RemoveEntity(a); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 40)
	if _, err := e.BeginCast(caster, caster, s.ID); err == nil {
		t.Fatal("offline target")
	}
}

func TestCloakCachesFalseSeance(t *testing.T) {
	var answers []string
	s := fieldProfile("seance", 154)
	cloak := restoreProfile("cloak", 152)
	e, a, b := spellPair(t, EngineDeps{Notice: func(id EntityID, text string) {
		if id == 1 {
			answers = append(answers, text)
		}
	}}, s, cloak)
	p, _ := e.registry.lookup(b)
	p.name = "Lyra"
	e.lastMurderer = p.characterID
	payNow(t, e, b, b, cloak.ID)
	payNow(t, e, a, a, s.ID)
	delete(p.conditions, "cloak")
	steps(t, e, 40)
	payNow(t, e, a, a, s.ID)
	if len(answers) != 2 || answers[0] != answers[1] || strings.Contains(answers[0], "cell (-1, 0)") {
		t.Fatal(answers)
	}
	steps(t, e, 2220)
	payNow(t, e, a, a, s.ID)
	if len(answers) != 3 || !strings.Contains(answers[2], "cell (-1, 0)") {
		t.Fatal(answers)
	}
}
