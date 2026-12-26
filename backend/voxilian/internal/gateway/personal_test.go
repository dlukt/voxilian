package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestPrivateInventoryEpoch(t *testing.T) {
	f := newFanoutFixture(t, 20)
	sid := f.addSession(DefaultOutboundPolicy())
	f.activate(sid, 7, 90, world.CellCoord{})
	f.source.put(EntityPresentation{EntityID: 90})
	f.bootstrap(sid)
	item := sim.PlayerInventoryItemState{ID: 9000000000, ProtoID: 42, Qty: 7, Hits: -1, Slot: "bag"}
	if err := f.fanout.SendInventory(90, []sim.PlayerInventoryItemState{item}); err != nil {
		t.Fatal(err)
	}
	calls := f.prods[sid].snapshot()
	got, err := proto.DecodeInventoryDelta(proto.NewDecoder(calls[len(calls)-1].payload))
	if err != nil || len(got.Items) != 1 || got.Items[0] != (proto.InventoryEntry{Item: 2, Proto: 42, Qty: 7, Hits: -1, Slot: "bag"}) {
		t.Fatalf("inventory %+v %v", got, err)
	}
	if id, ok := f.presence.ResolveInventory(sid, 2); !ok || id != item.ID {
		t.Fatalf("lookup = %d, %t", id, ok)
	}
	if _, ok := f.presence.ResolveHandle(sid, 2); ok {
		t.Fatal("inventory handle resolved as world entity")
	}
	if h, _, err := f.presence.EnsureVisible(sid, 91); err != nil || h != 3 {
		t.Fatalf("world collision: %d %v", h, err)
	}
	if err := f.fanout.RemoveInventory(90, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.presence.ResolveInventory(sid, 2); ok {
		t.Fatal("stale handle")
	}
	calls = f.prods[sid].snapshot()
	if c := calls[len(calls)-1]; c.opcode != 206 || decodeRemove(t, c.payload).Entity != 2 {
		t.Fatalf("retire %+v", c)
	}
	if err := f.fanout.SendInventory(90, []sim.PlayerInventoryItemState{item}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.presence.ResolveInventory(sid, 4); !ok {
		t.Fatal("retired handle reused")
	}
	if _, err := f.presence.Deactivate(sid); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.presence.ResolveInventory(sid, 4); ok {
		t.Fatal("leaked inventory")
	}
}

func TestPersonalIntentsAndChat(t *testing.T) {
	f := newFanoutFixture(t, 20)
	eng := realSimEngine(t, &gwTestClock{})
	cancel, done := runSimOwner(t, eng)
	defer stopSimOwner(t, cancel, done)
	var ids []session.ID
	for i, x := range []float64{0, 50, 51} {
		sid := f.addSession(DefaultOutboundPolicy())
		ids = append(ids, sid)
		v, _ := sim.NewPlayerVitals(25)
		v.Vigor = 20
		s, err := eng.EnqueueAddPlayerEntityWithRecovery(t.Context(), sim.PlayerRecoveryBootstrap{CharacterID: sim.CharacterID(7 + i), Position: world.Vec3{X: x}, Vitals: v, RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveStamina: 25, EffectiveMysticism: 25, RestRecoveryMultiplier: 1}, Durable: sim.PlayerDurableState{Advancement: []byte("{}"), Skills: []sim.PlayerAbilityState{{ID: 405, Ability: 50}}}})
		if err != nil {
			t.Fatal(err)
		}
		f.activate(sid, int64(7+i), s.ID, s.Cell)
		f.source.put(EntityPresentation{EntityID: s.ID, Position: s.Position})
		f.bootstrap(sid)
	}
	groups := map[int64]uint64{7: 1, 8: 1, 9: 2}
	muted := false
	p := &PersonalHandler{Sim: eng, Fanout: f.fanout, Group: func(id int64) uint64 { return groups[id] }, Muted: func(context.Context, int64) (bool, error) { return muted, nil }}
	now := time.Now()
	h, err := NewGameplayIngressHandler(f.presence, eng, func() time.Time { return now }, p)
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(opcode uint16, encode func(*proto.Encoder), want uint16) {
		t.Helper()
		frame, err := proto.EncodeFrame(proto.Header{Opcode: opcode, MsgVersion: 1}, func(e *proto.Encoder) error { encode(e); return nil })
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
		err = callIngress(t, h, ids[0], frame, nil)
		if want == 0 && err != nil || want != 0 && clientErrorOf(t, err).Code != want {
			t.Fatalf("opcode %d: %v, want %d", opcode, err, want)
		}
	}
	invoke(115, proto.Rest{State: 1}.Encode, 0)
	invoke(119, proto.SafetyToggle{}.Encode, 0)
	invoke(105, proto.Use{ID: 405}.Encode, 0)
	calls := f.prods[ids[0]].snapshot()
	status, err := proto.DecodeStatGroup(proto.NewDecoder(calls[len(calls)-1].payload))
	if err != nil || status.Entity != 1 || len(status.Stats) != 9 || status.Stats[7].StatID != 12 || status.Stats[7].Value != 164 || status.Stats[8].StatID != 13 || status.Stats[2].Value != 122 || status.Stats[4].Value != 1 || status.Stats[5].Value != 0 || status.Stats[6].Value != 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	invoke(115, proto.Rest{State: 2}.Encode, 2)
	invoke(105, proto.Use{Kind: 3}.Encode, 2)
	invoke(105, proto.Use{ID: 405}.Encode, 13)
	invoke(116, proto.Eat{Item: 1}.Encode, 12)
	invoke(105, proto.Use{Kind: 1, ID: 1}.Encode, 12)
	invoke(117, proto.Say{Channel: 4, Text: "spoof"}.Encode, 2)
	invoke(117, proto.Say{Channel: 1, Text: "hello\nworld"}.Encode, 2)
	invoke(117, proto.Say{Channel: 1, Text: "Привет"}.Encode, 0)
	invoke(117, proto.Say{Channel: 2, Text: "all"}.Encode, 0)
	invoke(118, proto.SayGroup{Text: "group"}.Encode, 0)
	muted = true
	invoke(117, proto.Say{Channel: 2, Text: "muted"}.Encode, 13)
	muted = false
	delete(groups, 7)
	invoke(118, proto.SayGroup{Text: "private"}.Encode, 13)
	for i, sid := range ids {
		var heard []proto.Said
		for _, c := range f.prods[sid].snapshot() {
			if c.opcode != 209 {
				continue
			}
			msg, err := proto.DecodeSaid(proto.NewDecoder(c.payload))
			if err != nil {
				t.Fatal(err)
			}
			heard = append(heard, msg)
		}
		if i == 2 {
			if len(heard) != 1 || heard[0].Text != "all" {
				t.Fatalf("outside audience: %+v", heard)
			}
		} else if len(heard) != 3 || heard[0].Text != "Привет" || heard[0].From != uint32(1+i) || heard[2].Channel != 4 || heard[2].Text != "group" {
			t.Fatalf("viewer %d: %+v", i, heard)
		}
	}
}
