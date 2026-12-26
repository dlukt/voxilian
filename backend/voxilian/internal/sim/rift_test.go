package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestShadowRiftLearnCarryOpenAndTraverse(t *testing.T) {
	s := prismProfile()
	var events []WorldEvent
	e, a, b := spellPair(t, EngineDeps{WorldEvents: func(ev WorldEvent) { events = append(events, ev) }}, s)
	d := fighter(t, e, 3, world.Vec3{}, 40, PlayerDurableState{Spells: []PlayerAbilityState{{ID: 147, Ability: 80}}})
	casters := []EntityID{a, b, d}
	anchor := world.Vec3{X: 128}
	if err := e.InstallGround([]GroundObject{prismObject(555, anchor)}); err != nil {
		t.Fatal(err)
	}
	ritual := func(pos world.Vec3) {
		t.Helper()
		for _, id := range casters {
			p, _ := e.registry.lookup(id)
			p.durable.Karma = -50
			p.vitals.MaxMana, p.vitals.Mana = 600, 600
			if err := e.relocate(p, pos); err != nil {
				t.Fatal(err)
			}
			payNow(t, e, id, 0, s.ID)
		}
		// 3 x 22 on entry and 3 x 1 per second at power 45.
		steps(t, e, 478*20-1)
		if e.channel(a) == nil || len(e.rituals) != 1 {
			t.Fatal("premature release")
		}
		e.Step()
		if len(e.rituals) != 0 || len(e.ground.claims) != 0 || e.channel(b) != nil {
			t.Fatal("circle still running")
		}
	}
	ritual(anchor)
	if len(events) != 1 {
		t.Fatal(events)
	}
	tr, err := e.BeginItemAction(ItemAction{Kind: PickupItem, Actor: a, Ground: events[0].Entity})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	if err = e.relocate(p, world.Vec3{}); err != nil {
		t.Fatal(err)
	}
	tr, err = e.BeginItemAction(ItemAction{Kind: DropItem, Actor: a, Item: 555})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.FinishTransfer(TransferReceipt{ID: tr.ID, GroundRevisions: map[int64]int64{555: 2}}, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	ritual(world.Vec3{})
	if len(events) != 4 || events[3].Kind != 9 || events[3].Proto != 147 || events[3].Removed {
		t.Fatal(events)
	}
	e.Step()
	if p.position == anchor {
		t.Fatal("stationary occupant teleported")
	}
	if err = e.SetPosition(a, world.Vec3{Z: 1.1}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.SubmitMove(a, MoveIntent{InputSeq: 1, SampleTick: e.CurrentTick(), HeldDirs: MoveDirForward}); err != nil {
		t.Fatal(err)
	}
	e.Step()
	if p.position != anchor || p.history.Len() != 1 || p.activeHeldDirs != 0 {
		t.Fatal(p.position, p.history.Len())
	}
	steps(t, e, 598)
	if len(events) != 5 || events[4].Entity != events[3].Entity || !events[4].Removed {
		t.Fatal(events)
	}
}

func TestRiftRejectsLoopsBlockedArrivalAndRecentAttackers(t *testing.T) {
	collision := &fakeCollision{}
	e, a, b := spellPair(t, EngineDeps{Collision: collision})
	anchor := prismObject(11, world.Vec3{X: 80})
	if err := e.openRift(anchor, nil); err != nil {
		t.Fatal(err)
	}
	close := prismObject(11, world.Vec3{X: 61})
	if err := e.openRift(close, nil); err == nil {
		t.Fatal("short hop")
	}
	start := prismObject(11, world.Vec3{})
	collision.solid = func(p world.Vec3) bool { return p.X > 79 }
	if err := e.openRift(start, nil); err == nil {
		t.Fatal("blocked destination")
	}
	collision.solid = nil
	if err := e.openRift(start, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.openRift(prismObject(12, world.Vec3{X: 80}), nil); err == nil {
		t.Fatal("overlapping endpoint")
	}
	actor, _ := e.registry.lookup(a)
	victim, _ := e.registry.lookup(b)
	e.markAggression(actor, victim)
	from := world.Vec3{Z: 1.1}
	if e.crossRift(actor, from) {
		t.Fatal("aggressor")
	}
	collision.flags = func(p world.Vec3) world.VolumeFlags {
		if p.X > 79 {
			return world.NoMagic
		}
		return 0
	}
	if e.crossRift(victim, from) {
		t.Fatal("entered no magic")
	}
	steps(t, e, 600)
	if len(e.rifts.cells) != 0 || len(e.rifts.live) != 0 || len(e.rifts.anchors) != 0 {
		t.Fatal("rift retained")
	}
}
