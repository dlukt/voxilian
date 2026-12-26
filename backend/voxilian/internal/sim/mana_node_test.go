package sim

import (
	"bytes"
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestManaNodeMeldAndCommit(t *testing.T) {
	var obs []WorldEvent
	e, a, b := spellPair(t, EngineDeps{WorldEvents: func(ev WorldEvent) { obs = append(obs, ev) }})
	p, _ := e.registry.lookup(a)
	p.durable.Advancement = []byte(`{"extra":9007199254740993}`)
	for _, id := range []uint16{0, 3, 1024, 8192} {
		if _, err := e.AddManaNode(ManaNode{ID: id}); !errors.Is(err, ErrActionDenied) {
			t.Fatal(id, err)
		}
	}
	for _, tc := range []struct {
		id   uint16
		gain int
	}{{1, 6}, {512, 12}, {4096, 6}} {
		n := ManaNode{ID: tc.id, Position: world.Vec3{X: 2}}
		if n.ID == 4096 {
			n.Alignment = 1
		}
		snap, err := e.AddManaNode(n)
		if err != nil {
			t.Fatal(err)
		}
		last := obs[len(obs)-1]
		if last.Entity != snap.ID || last.Kind != KindManaNode || last.Proto != tc.id || last.Removed {
			t.Fatal(last)
		}
		if _, err := e.AddManaNode(n); !errors.Is(err, ErrActionDenied) {
			t.Fatal("duplicate id", err)
		}
		if _, err := e.BeginMeld(b, snap.ID); !errors.Is(err, ErrActionDenied) {
			t.Fatal("3m boundary", err)
		}
		v := p.vitals
		change, err := e.BeginMeld(a, snap.ID)
		if err != nil || p.vitals != v {
			t.Fatal(change, err)
		}
		if _, err = e.FinishPlayerChange(change.Token, ChangeAborted); err != nil || p.vitals != v {
			t.Fatal("abort", err)
		}
		change, err = e.BeginMeld(a, snap.ID)
		if err != nil {
			t.Fatal(err)
		}
		post, err := e.FinishPlayerChange(change.Token, ChangeCommitted)
		if err != nil || post.Status.Vitals.MaxMana != v.MaxMana+tc.gain || p.vitals.Mana != v.Mana || !p.manaArmed {
			t.Fatal(post, err)
		}
		data := post.Durable.Advancement
		adv, err := DecodeAdvancement(data)
		if err != nil || adv.ManaNodes[tc.id] != tc.gain || !bytes.Contains(data, []byte("9007199254740993")) {
			t.Fatal(string(data), err)
		}
		if _, err := e.BeginMeld(a, snap.ID); !errors.Is(err, ErrActionDenied) {
			t.Fatal("repeat", err)
		}
		if err := e.RemoveEntity(snap.ID); err != nil || !obs[len(obs)-1].Removed {
			t.Fatal(err, obs)
		}
	}
}

func TestNodeAlignmentMagicAndOwnership(t *testing.T) {
	e, id, other := spellPair(t, EngineDeps{})
	r, err := e.AddManaNode(ManaNode{ID: 4096, Alignment: -1})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []EntityID{other, r.ID} {
		if _, err = e.BeginMeld(id, target); !errors.Is(err, ErrActionDenied) {
			t.Fatal(target, err)
		}
	}
	p, _ := e.registry.lookup(id)
	p.durable.Karma = -20
	e.collision = openCollision{world.NoMagic}
	if _, err = e.BeginMeld(id, r.ID); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"mana_nodes":{"01":3}}`, `{"mana_nodes":{"1":11}}`, `{"mana_nodes":{"512":9}}`, `{"mana_nodes":{"7":5}}`, `{"mana_nodes":null}`, `{"nodeburst_day":-1}`} {
		if _, err := DecodeAdvancement([]byte(raw)); !errors.Is(err, ErrInvalidAdvancement) {
			t.Fatal(raw, err)
		}
	}
}

func TestNodeRecoveryRejectsImpossibleBonuses(t *testing.T) {
	e, _, _ := spellPair(t, EngineDeps{})
	for _, raw := range []string{`{"mana_nodes":{"512":20}}`, `{"mana_nodes":{"2":30}}`} {
		boot := PlayerRecoveryBootstrap{CharacterID: 7, Vitals: testVitals(), RuntimeInputs: testRuntimeInputs(), Durable: PlayerDurableState{Advancement: []byte(raw)}}
		if _, err := e.AddPlayerEntityWithRecovery(boot); !errors.Is(err, ErrInvalidAdvancement) {
			t.Fatal(raw, err)
		}
	}
}
