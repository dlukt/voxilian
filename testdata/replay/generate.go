// Generate the offline Saltwind arrival. Run via overlay.json as described in README.md.
// The atlas and binary encoders are real. The account, private data and encounter are scripted.
package main

import (
	"fmt"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

type trace struct {
	tick           uint32
	client, server uint32
}

func (t *trace) frame(op uint16, m interface{ Encode(*proto.Encoder) }) {
	seq := &t.server
	if op < 200 {
		seq = &t.client
	}
	*seq++
	h := proto.Header{Opcode: op, MsgVersion: proto.MessageVersion1, Seq: *seq, Tick: t.tick}
	bytes, err := proto.EncodeFrame(h, func(e *proto.Encoder) error {
		m.Encode(e)
		return e.Err()
	})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%x\n", bytes)
}

func main() {
	atlas, err := world.Load("world.toml", "seed/world", world.Info{Mode: world.ModeClassic, Version: world.Version})
	if err != nil {
		panic(err)
	}
	// Start just after hello. There are no credentials in this trace.
	t := trace{tick: 4200, client: 1}
	t.frame(proto.OpcodeWelcome, proto.Welcome{ServerTimeMs: 1800000000000, Chunk: 16, AOIRadius: 96, TickRates: []uint16{20}, World: proto.WorldInfo{Version: world.Version}})
	t.frame(proto.OpcodeCharacterList, proto.CharacterListRequest{})
	t.frame(proto.OpcodeCharacterListResult, proto.CharacterList{Characters: []proto.CharacterSummary{{Slot: 0, CharName: "Mira", Level: 20}}})
	t.frame(proto.OpcodeEnterWorld, proto.EnterWorld{Slot: 0})
	t.frame(proto.OpcodeCharacterOp, proto.CharacterOp{Op: proto.CharacterOpEnterWorld, OK: proto.CharacterOpOK})

	var cells []proto.Cell
	for x := int32(-3); x <= 3; x++ {
		for z := int32(-3); z <= 3; z++ {
			c := proto.Cell{X: x, Z: z}
			cells = append(cells, c)
			m := proto.CellSnapshot{Cell: c}
			switch c {
			case proto.Cell{}:
				m.Entities = []proto.EntityEntry{{Entity: 1, Kind: 1, Angle: 112}}
			case proto.Cell{Z: -1}:
				m.Entities = []proto.EntityEntry{{Entity: 2, Kind: 3, Proto: 2022, Pos: proto.Position{X: 2000, Z: -2000}, Angle: 2560}}
			}
			t.frame(proto.OpcodeCellSnapshot, m)
		}
	}
	t.frame(proto.OpcodeShopList, proto.ShopList{Vendor: 2, Listings: []proto.ShopListingEntry{{Listing: 2201, Price: 200, Qty: 20}}})
	// Pace at one cell per 50 ms, below both gateway burst limits.
	for _, c := range cells {
		t.tick++
		wireBytes := 0
		for i := uint32(0); i < 4; i++ {
			chunk, ok := atlas.Chunk(world.CellCoord(c), i)
			if !ok {
				panic("missing Saltwind chunk")
			}
			data, err := world.EncodeChunk(chunk)
			if err != nil {
				panic(err)
			}
			wireBytes += 30 + len(data)
			if wireBytes > 6144 {
				panic("terrain burst too large")
			}
			t.frame(proto.OpcodeChunkFragment, proto.ChunkFragment{Cell: c, ChunkIdx: i, FragCount: 1, Bytes: data})
		}
	}
	t.frame(proto.OpcodeWorldReady, proto.WorldReady{})
	t.tick++
	t.frame(proto.OpcodeStatGroup, proto.StatGroup{Entity: 1, Stats: []proto.StatEntry{
		{StatID: 1, Value: 20, Max: 20, CurMax: 20},
		{StatID: 2, Value: 18, Max: 20, CurMax: 20},
		{StatID: 3, Value: 100, Min: 1, Max: 200, CurMax: 80},
		{StatID: 4, Value: 50, Max: 100, CurMax: 100},
		{StatID: 5, Max: 1, CurMax: 1}, {StatID: 6, Value: 1, Max: 1, CurMax: 1}, {StatID: 7, Max: 1, CurMax: 1},
		{StatID: 12, Value: 128, Max: 255, CurMax: 255}, {StatID: 13, Max: 255, CurMax: 255},
	}})

	t.tick += 19
	visitor := proto.EntityEntry{Entity: 3, Kind: 1, Pos: proto.Position{X: -3850, Z: -4500}, Angle: 1024}
	t.frame(proto.OpcodeEntityCreate, proto.EntityCreate{Entity: visitor})
	t.frame(proto.OpcodeInventoryDelta, proto.InventoryDelta{Items: []proto.InventoryEntry{
		{Item: 4, Proto: 1, Qty: 1, Hits: 200, Slot: "hand"},
		{Item: 5, Proto: 2, Qty: 500, Slot: "pack"},
	}})
	t.tick += 10
	for i := 0; i <= 44; i++ {
		p := visitor.Pos
		p.X += int32(i * 175)
		if atlas.SolidAt(world.Vec3{X: float64(p.X) / 1000, Z: float64(p.Z) / 1000}) {
			panic("visitor path blocked")
		}
		speed := uint8(35)
		if i == 44 {
			speed = 0
		}
		t.frame(proto.OpcodeEntityMove, proto.EntityMove{Entity: visitor.Entity, Pos: p, Angle: visitor.Angle, Speed: speed})
		switch i {
		case 6:
			t.frame(proto.OpcodeStatGroup, proto.StatGroup{Entity: 1, Stats: []proto.StatEntry{
				{StatID: 8, Value: 2},
				{StatID: 9, Value: 32}, {StatID: 11, Value: 10, Min: 1, Max: 99, CurMax: 99},
				{StatID: 10, Value: 452}, {StatID: 11, Value: 10, Min: 1, Max: 99, CurMax: 99},
			}})
		case 22:
			t.frame(proto.OpcodeStat, proto.Stat{Entity: 1, Stat: proto.StatEntry{StatID: 2, Value: 19, Max: 20, CurMax: 20}})
		}
		t.tick++
	}
	t.tick += 20
	t.frame(proto.OpcodeEntityRemove, proto.EntityRemove{Entity: visitor.Entity})
}
