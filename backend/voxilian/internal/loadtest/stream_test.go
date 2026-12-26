package loadtest

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

type message interface{ Encode(*proto.Encoder) }

func frame(t *testing.T, seq uint32, op uint16, m message) []byte {
	t.Helper()
	buf, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: 1, Seq: seq}, func(e *proto.Encoder) error { m.Encode(e); return e.Err() })
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

type feed struct {
	t *testing.T
	*stream
}

func (f feed) send(op uint16, m message) {
	f.t.Helper()
	if err := f.accept(frame(f.t, f.seq+1, op, m)); err != nil {
		f.t.Fatalf("seq %d op %d: %v", f.seq, op, err)
	}
}

func handshake(t *testing.T, mode uint8) feed {
	info := proto.WorldInfo{Mode: mode, Seed: 257, Version: world.Version}
	f := feed{t, newStream(Profile{Name: "Wren", World: info})}
	f.send(200, proto.Welcome{ServerTimeMs: 1, World: info, Chunk: 16, AOIRadius: 96, TickRates: []uint16{20}})
	f.send(216, proto.CharacterList{Characters: []proto.CharacterSummary{{CharName: "Wren"}}})
	f.send(217, proto.CharacterOp{Op: proto.CharacterOpEnterWorld, OK: proto.CharacterOpOK})
	return f
}

func (f feed) cells() {
	for x := int32(-3); x <= 3; x++ {
		for z := int32(-3); z <= 3; z++ {
			m := proto.CellSnapshot{Cell: proto.Cell{X: x, Z: z}}
			if x == 0 && z == 0 {
				m.Entities = []proto.EntityEntry{{Kind: sim.KindPlayer, Entity: 1}, {Kind: sim.KindNPC, Entity: 2, Proto: 2022}}
			}
			f.send(203, m)
		}
	}
	f.send(220, proto.ShopList{Vendor: 2, Listings: []proto.ShopListingEntry{{Listing: 2201, Price: 200, Qty: 20}}})
}

func hud() proto.StatGroup {
	m := proto.StatGroup{Entity: 1}
	for _, id := range []uint8{1, 2, 3, 4, 5, 6, 7, 12, 13} {
		m.Stats = append(m.Stats, proto.StatEntry{StatID: id, Value: 1})
	}
	return m
}
func coins(handle uint32, n uint16) proto.InventoryDelta {
	return proto.InventoryDelta{Items: []proto.InventoryEntry{{Item: handle, Proto: 2, Qty: n, Slot: "pack"}}}
}
func abilities() proto.StatGroup {
	return proto.StatGroup{Entity: 1, Stats: []proto.StatEntry{{StatID: 8}}}
}

func ready(t *testing.T, mode uint8) feed {
	f := handshake(t, mode)
	f.cells()
	if mode == world.ModeClassic {
		b, err := world.EncodeChunk(world.Chunk{})
		if err != nil {
			t.Fatal(err)
		}
		for x := int32(-3); x <= 3; x++ {
			for z := int32(-3); z <= 3; z++ {
				for i := range uint32(4) {
					f.send(218, proto.ChunkFragment{Cell: proto.Cell{X: x, Z: z}, ChunkIdx: i, FragCount: 1, Bytes: b})
				}
			}
		}
	}
	f.send(219, proto.WorldReady{})
	f.send(208, hud())
	f.send(211, coins(3, 500))
	if f.entered {
		t.Fatal("missing private barrier")
	}
	f.send(208, abilities())
	return f
}

func TestStream(t *testing.T) {
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		f := ready(t, mode)
		v := f.view()
		if !f.entered || v.Cells != 49 || (mode == world.ModeClassic) != (v.Chunks == 196) || v.Entities[2].Proto != 2022 || v.Items[3].Qty != 500 || v.Shops[2][0].Price != 200 {
			t.Fatal(v)
		}
		delete(v.Items, 3)
		v.Shops[2][0].Price = 0
		if f.view().Shops[2][0].Price != 200 || f.view().Items[3].Qty != 500 {
			t.Fatal("aliased client state")
		}
		f.send(201, proto.ReauthOK{})
		f.send(204, proto.EntityCreate{Entity: proto.EntityEntry{Kind: sim.KindPlayer, Entity: 4}})
		f.send(205, proto.EntityMove{Entity: 1, Pos: proto.Position{X: 400}, LastProcessedInputSeq: 21})
		f.send(205, proto.EntityMove{Entity: 4})
		f.send(206, proto.EntityRemove{Entity: 4})
		f.send(207, proto.Stat{Entity: 1, Stat: proto.StatEntry{StatID: 1, Value: 9}})
		f.send(209, proto.Said{From: 1, Channel: sim.ChatSpeech, Text: "Hello"})
		f.send(210, proto.Effect{Target: 1, ID: uint16(sim.EffectHit)})
		f.send(210, proto.Effect{Target: 1, ID: uint16(sim.EffectMiss)})
		f.send(211, coins(3, 300))
		f.send(206, proto.EntityRemove{Entity: 3})
		f.send(209, proto.Said{From: 1, Text: "Balance 300"})
		v = f.view()
		if v.HP != 9 || v.Hits != 1 || v.Misses != 1 || v.LastInput != 21 || v.Moves != 2 || v.Position.X != 400 || v.Entities[1].Pos.X != 400 || len(v.Entities) != 2 || len(v.Items) != 0 || v.Balances != 1 || v.Balance != 300 || v.Reauths != 1 || v.Speech != 1 || v.OwnSpeech != 1 || v.SelfMoves != 1 {
			t.Fatal(v)
		}
	}
}

func TestRejectBadEntry(t *testing.T) {
	tests := []struct {
		name    string
		mode    uint8
		prepare func(feed)
		op      uint16
		msg     message
	}{
		{"early ready", 1, nil, 219, proto.WorldReady{}},
		{"replayed list", 1, nil, 216, proto.CharacterList{}},
		{"late terrain", 1, feed.cells, 218, proto.ChunkFragment{}},
		{"missing terrain", 0, feed.cells, 219, proto.WorldReady{}},
		{"invalid chunk", 0, feed.cells, 218, proto.ChunkFragment{Cell: proto.Cell{X: -3, Z: -3}, FragCount: 1, Bytes: []byte{0}}},
		{"early move", 1, feed.cells, 205, proto.EntityMove{Entity: 1}},
		{"early abilities", 1, func(f feed) { f.cells(); f.send(219, proto.WorldReady{}) }, 208, abilities()},
		{"early inventory", 1, func(f feed) { f.cells(); f.send(219, proto.WorldReady{}) }, 211, coins(3, 500)},
		{"duplicate cell", 1, func(f feed) { f.send(203, proto.CellSnapshot{}) }, 203, proto.CellSnapshot{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := handshake(t, tc.mode)
			if tc.prepare != nil {
				tc.prepare(f)
			}
			if err := f.accept(frame(t, f.seq+1, tc.op, tc.msg)); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestRejectInvalidLiveFrame(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   uint16
		msg  message
	}{
		{"late movement", 205, proto.EntityMove{Entity: 2}},
		{"recycled handle", 204, proto.EntityCreate{Entity: proto.EntityEntry{Entity: 2, Kind: sim.KindNPC}}},
		{"private overwrite", 204, proto.EntityCreate{Entity: proto.EntityEntry{Entity: 3, Kind: sim.KindPlayer}}},
		{"public overwrite", 211, coins(1, 1)},
		{"second ready", 219, proto.WorldReady{}},
		{"self removal", 206, proto.EntityRemove{Entity: 1}},
		{"unknown sender", 209, proto.Said{From: 2, Text: "hello"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ready(t, world.ModeProcedural)
			f.send(206, proto.EntityRemove{Entity: 2})
			if err := f.accept(frame(t, f.seq+1, tc.op, tc.msg)); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	f := ready(t, world.ModeProcedural)
	if err := f.accept(frame(t, f.seq+2, 201, proto.ReauthOK{})); err == nil {
		t.Fatal("skipped sequence")
	}
	var rejected *Rejection
	err := f.accept(frame(t, f.seq+1, 202, proto.ErrorMessage{Code: 5}))
	if !errors.As(err, &rejected) || rejected.Code != 5 {
		t.Fatal(err)
	}
}

func TestWrongCharacterAndMoveOrder(t *testing.T) {
	p := Profile{Name: "Wren", World: proto.WorldInfo{Mode: world.ModeProcedural, Version: world.Version}}
	s := newStream(p)
	if err := s.accept(frame(t, 1, 200, proto.Welcome{ServerTimeMs: 1, World: p.World, Chunk: 16, AOIRadius: 96, TickRates: []uint16{20}})); err != nil {
		t.Fatal(err)
	}
	if err := s.accept(frame(t, 2, 216, proto.CharacterList{Characters: []proto.CharacterSummary{{CharName: "Rook"}}})); err == nil {
		t.Fatal("wrong character")
	}
	f := ready(t, world.ModeProcedural)
	f.send(205, proto.EntityMove{Entity: 1, LastProcessedInputSeq: 39})
	if err := f.accept(frame(t, f.seq+1, 205, proto.EntityMove{Entity: 1, LastProcessedInputSeq: 38})); err == nil {
		t.Fatal("regressing 205")
	}
}

func TestLoadClientEnterConfirmation(t *testing.T) {
	for _, tc := range []struct {
		op uint16
		m  message
	}{
		{203, proto.CellSnapshot{}},
		{217, proto.CharacterOp{Op: proto.CharacterOpEnterWorld, OK: proto.CharacterOpRejected}},
		{217, proto.CharacterOp{Op: proto.CharacterOpCreate, OK: proto.CharacterOpOK}},
	} {
		p := Profile{Name: "Wren", World: proto.WorldInfo{Mode: world.ModeProcedural, Version: world.Version}}
		f := feed{t, newStream(p)}
		f.send(200, proto.Welcome{ServerTimeMs: 1, World: p.World, Chunk: 16, AOIRadius: 96, TickRates: []uint16{20}})
		f.send(216, proto.CharacterList{Characters: []proto.CharacterSummary{{CharName: "Wren"}}})
		if err := f.accept(frame(t, 3, tc.op, tc.m)); err == nil {
			t.Fatal("missing confirmation")
		}
	}
}
