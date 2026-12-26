package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestRetirePlayerOnce(t *testing.T) {
	e, id, b := spellPair(t, EngineDeps{})
	p, _ := e.registry.lookup(id)
	ch := p.characterID
	var seen []CharacterCheckpoint
	sink := func(v CharacterCheckpoint) error { seen = append(seen, v); return nil }
	failure := errors.New("store refused image")
	if _, err := e.BeginRetirement(ch, id, func(CharacterCheckpoint) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := e.BeginRetirement(ch, b, sink); !errors.Is(err, ErrEntityNotFound) {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(id, MoveIntent{InputSeq: 21, HeldDirs: MoveDirRight}); err != nil {
		t.Fatal(err)
	}
	first, err := e.BeginRetirement(ch, id, sink)
	if err != nil || first.Recovery || len(seen) != 1 || seen[0].Entity.ID != id {
		t.Fatal(first, err)
	}
	if got, ok := e.registry.liveEntityForCharacter(ch); !ok || got != id {
		t.Fatal(got, ok)
	}
	if _, err := e.BeginRetirement(ch, id, sink); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if _, err := e.CheckpointPlayer(ch, sink); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(id, MoveIntent{InputSeq: 22}); err == nil {
		t.Fatal("movement accepted")
	}
	if _, err := e.PlayerAttack(b, id); err == nil {
		t.Fatal("retiring target attacked")
	}
	if err := e.RemoveEntity(id); err == nil {
		t.Fatal("ordinary remove bypassed flush")
	}
	steps(t, e, 3)
	if p.position != seen[0].Entity.Position || p.vitals != seen[0].Vitals || len(seen) != 1 {
		t.Fatal("detached player advanced")
	}
	if err = e.FinishRetirement(first, false); err != nil {
		t.Fatal(err)
	}
	if now, err := e.registry.lookup(id); err != nil || now != p || !now.hasPending {
		t.Fatal("identity or pending input lost on retry")
	}
	e.Step()
	second, err := e.BeginRetirement(ch, id, sink)
	if err != nil || len(seen) != 2 || seen[1].Entity.Position == seen[0].Entity.Position {
		t.Fatal(seen, err)
	}
	if err = e.FinishRetirement(first, true); !errors.Is(err, ErrStaleRetirement) {
		t.Fatal(err)
	}
	if err = e.FinishRetirement(second, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.registry.liveEntityForCharacter(ch); ok {
		t.Fatal("binding leaked")
	}
	next := fighter(t, e, ch, world.Vec3{}, 40, PlayerDurableState{})
	if err = e.FinishRetirement(second, false); !errors.Is(err, ErrStaleRetirement) {
		t.Fatal(err)
	}
	if got, _ := e.registry.liveEntityForCharacter(ch); got != next || got == id {
		t.Fatal("replaced incarnation")
	}
}

func TestRetirementWaitsForProof(t *testing.T) {
	e, id, b := spellPair(t, EngineDeps{})
	p, _ := e.registry.lookup(id)
	victim, _ := e.registry.lookup(b)
	ch := p.characterID
	calls := 0
	sink := func(CharacterCheckpoint) error { calls++; return nil }
	busy := func() {
		t.Helper()
		if _, err := e.BeginRetirement(ch, id, sink); !errors.Is(err, ErrPlayerBusy) {
			t.Fatal(err)
		}
	}
	change, err := p.holdChange(p.view(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	busy()
	if _, err = e.FinishPlayerChange(change.Token, ChangeAborted); err != nil {
		t.Fatal(err)
	}
	p.portalInFlight = true
	busy()
	p.portalInFlight = false
	victim.contributors = []creditRecipient{{id: id}}
	busy()
	victim.contributors = nil
	p.vitals.HP = 0
	tok, err := e.PlayerBeginDeathPersistence(id)
	if err != nil {
		t.Fatal(err)
	}
	busy()
	if _, err = (failedDeath(tok)).apply(e); err != nil {
		t.Fatal(err)
	}
	ticket, err := e.BeginRetirement(ch, id, sink)
	if err != nil || !ticket.Recovery || calls != 0 {
		t.Fatal(ticket, calls, err)
	}
	if err = e.FinishRetirement(ticket, true); err != nil {
		t.Fatal(err)
	}
}

func TestRetirementOfCommittedDeathSkipsCapture(t *testing.T) {
	e, id, _ := spellPair(t, EngineDeps{})
	p, _ := e.registry.lookup(id)
	p.vitals.HP = 0
	token, err := e.PlayerBeginDeathPersistence(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.PlayerAcceptPostDeathState(token, world.Vec3{X: 1}, testVitals(), testRuntimeInputs()); err != nil {
		t.Fatal(err)
	}
	ticket, err := e.BeginRetirement(p.characterID, id, func(CharacterCheckpoint) error { return errors.New("unacknowledged HUD captured") })
	if err != nil || ticket.Recovery {
		t.Fatal(ticket, err)
	}
	if err = e.FinishRetirement(ticket, true); err != nil {
		t.Fatal(err)
	}
}
