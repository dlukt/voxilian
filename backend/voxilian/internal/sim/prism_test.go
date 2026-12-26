package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func prismProfile() SpellProfile {
	return SpellProfile{ID: 147, Level: 4, School: 2, Target: "self", Effect: "shadow_rift", Mana: 1, Drain: 1, DrainMS: 1000}
}
func prismObject(id int64, pos world.Vec3) GroundObject {
	item := gearItem(id, "")
	item.ProtoID = 3103
	return GroundObject{Kind: KindGroundItem, ID: id, Item: item, Position: pos}
}

func TestRitualClaimRotationAndPower(t *testing.T) {
	e, a, b := spellPair(t, EngineDeps{}, prismProfile())
	d := fighter(t, e, 3, world.Vec3{}, 40, PlayerDurableState{})
	f := fighter(t, e, 4, world.Vec3{}, 40, PlayerDurableState{})
	if err := e.InstallGround([]GroundObject{prismObject(555, world.Vec3{X: 1})}); err != nil {
		t.Fatal(err)
	}
	claim := ItemAction{Kind: PickupItem, Actor: f, Ground: 5}
	join := func(id EntityID) error {
		p, _ := e.registry.lookup(id)
		return e.joinRitual(p, &pendingCast{spell: prismProfile(), power: 50})
	}
	for _, id := range []EntityID{a, b, d} {
		if err := join(id); err != nil {
			t.Fatal(err)
		}
	}
	if join(f) == nil || join(a) == nil {
		t.Fatal("overfilled circle")
	}
	if _, err := e.BeginItemAction(claim); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	r := e.rituals[5]
	if r == nil || r.charge != 75 {
		t.Fatal(r)
	}
	steps(t, e, 20)
	if r.charge != 81 {
		t.Fatal(r.charge)
	}
	if _, _, err := e.PlayerLoseHealth(d, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := join(f); err != nil || r.charge != 106 {
		t.Fatal(err, r.charge)
	}
	p, _ := e.registry.lookup(f)
	p.vitals.Mana = 0
	steps(t, e, 20)
	if e.channel(f) != nil || r.charge != 110 {
		t.Fatal(r)
	}
	if err := e.RemoveEntity(a); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SubmitMove(b, MoveIntent{InputSeq: 1, SampleTick: e.CurrentTick(), HeldDirs: MoveDirForward}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if len(e.rituals) != 0 || len(e.ground.claims) != 0 {
		t.Fatal("claim leaked")
	}
	if _, err := e.BeginItemAction(claim); err != nil {
		t.Fatal(err)
	}
}

func TestPrismSelectionAndSightLoss(t *testing.T) {
	s := prismProfile()
	e, a, b := spellPair(t, EngineDeps{}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	if e.prismFor(p, s) != 0 {
		t.Fatal("missing prism")
	}
	first := prismObject(201, world.Vec3{X: -1})
	second := prismObject(202, world.Vec3{X: 1})
	if err := e.InstallGround([]GroundObject{first, second, prismObject(203, world.Vec3{Z: 8.1})}); err != nil {
		t.Fatal(err)
	}
	if e.prismFor(p, s) != 3 {
		t.Fatal("unstable tie break")
	}
	if err := e.joinRitual(p, &pendingCast{spell: s, power: 90}); err != nil {
		t.Fatal(err)
	}
	other := s
	other.ID, other.Effect = 135, "summon_cow"
	if e.prismFor(q, s) != 3 || e.prismFor(q, other) != 4 {
		t.Fatal("incompatible prism choice")
	}
	e.collision = &fakeCollision{solid: func(pos world.Vec3) bool { return pos.X < 0 }}
	e.Step()
	if len(e.rituals) != 0 || len(e.ground.claims) != 0 || e.prismFor(p, s) != 4 {
		t.Fatal(e.rituals, e.ground.claims)
	}
}
