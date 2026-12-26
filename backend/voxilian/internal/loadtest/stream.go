package loadtest

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Profile describes one returning character in the Saltwind test group.
// The fixture has one character in slot zero and no interior cells.
type Profile struct {
	Name  string
	World proto.WorldInfo
}

type Rejection struct{ Code uint16 }

func (e *Rejection) Error() string {
	return fmt.Sprintf("server rejected request (202 code %d)", e.Code)
}

// Stats has constant size regardless of the number of nearby players.
// The driver can read it at input cadence without copying handle tables.
type Stats struct {
	Cells, Chunks                                                int
	Frames, Bytes, Moves, SelfMoves, Creates, Removes, Inventory uint64
	InputEchoes, Steps                                           uint64
	GiftsEnabled                                                 bool
	Reauths, Speech, OwnSpeech, Balances, Hits, Misses           uint64
	Balance                                                      int64
	LastInput                                                    uint32
	HP                                                           int32
	Position                                                     proto.Position
}

type View struct {
	Stats
	Entities map[uint32]proto.EntityEntry
	Items    map[uint32]proto.InventoryEntry
	Shops    map[uint32][]proto.ShopListingEntry
}

type stream struct {
	profile                                            Profile
	seq                                                uint32
	welcomed, listed, accepted, ready, status, entered bool
	cells                                              []proto.Cell
	retired                                            map[uint32]bool
	state                                              View
}

func newStream(p Profile) *stream {
	return &stream{
		profile: p, retired: map[uint32]bool{},
		state: View{
			Entities: map[uint32]proto.EntityEntry{},
			Items:    map[uint32]proto.InventoryEntry{},
			Shops:    map[uint32][]proto.ShopListingEntry{},
		},
	}
}

func (s *stream) view() View {
	v := s.state
	v.Entities = maps.Clone(v.Entities)
	v.Items = maps.Clone(v.Items)
	v.Shops = maps.Clone(v.Shops)
	for h, rows := range v.Shops {
		v.Shops[h] = slices.Clone(rows)
	}
	return v
}

// accept is called by the sole reader. Any error ends this stream.
// Neither rejected payloads nor token-bearing client frames are logged.
func (s *stream) accept(buf []byte) error {
	h, d, err := proto.DecodeFrame(buf)
	if err != nil {
		return err
	}
	if h.MsgVersion != proto.MessageVersion1 || h.Seq != s.seq+1 {
		return fmt.Errorf("invalid server header v%d seq %d after %d", h.MsgVersion, h.Seq, s.seq)
	}
	s.seq = h.Seq
	s.state.Frames++
	s.state.Bytes += uint64(len(buf))
	if h.Opcode == proto.OpcodeError {
		m, err := proto.DecodeErrorMessage(d)
		if err != nil {
			return err
		}
		return &Rejection{Code: m.Code}
	}
	if err = s.apply(h.Opcode, d); err != nil {
		return fmt.Errorf("server seq %d opcode %d: %w", h.Seq, h.Opcode, err)
	}
	return nil
}

func (s *stream) apply(op uint16, d *proto.Decoder) error {
	if !s.welcomed {
		if op != proto.OpcodeWelcome {
			return errors.New("expected welcome")
		}
		m, err := proto.DecodeWelcome(d)
		if err != nil || m.World != s.profile.World || m.ServerTimeMs == 0 ||
			m.Chunk != 16 || m.AOIRadius != 96 || !slices.Equal(m.TickRates, []uint16{20}) {
			return errors.New("unexpected world or tick rate")
		}
		s.welcomed = true
		return nil
	}
	if !s.listed {
		if op != proto.OpcodeCharacterListResult {
			return errors.New("expected returning character list")
		}
		m, err := proto.DecodeCharacterList(d)
		if err != nil || len(m.Characters) != 1 || m.Characters[0].Slot != 0 || m.Characters[0].CharName != s.profile.Name {
			return errors.New("wrong character binding")
		}
		s.listed = true
		return nil
	}
	if !s.accepted {
		if op != proto.OpcodeCharacterOp {
			return errors.New("missing entry confirmation")
		}
		m, err := proto.DecodeCharacterOp(d)
		if err != nil || m.Op != proto.CharacterOpEnterWorld || m.OK != proto.CharacterOpOK {
			return errors.New("entry rejected")
		}
		s.accepted = true
		return nil
	}
	switch op {
	case proto.OpcodeCellSnapshot:
		return s.cell(d)
	case proto.OpcodeShopList:
		m, err := proto.DecodeShopList(d)
		if err != nil || s.state.Entities[m.Vendor].Kind != sim.KindNPC || len(m.Listings) == 0 {
			return errors.New("invalid or unbound shop")
		}
		if !s.ready && (len(s.cells) != 49 || s.state.Chunks > 0 || s.state.Shops[m.Vendor] != nil) {
			return errors.New("misordered shop")
		}
		s.state.Shops[m.Vendor] = m.Listings
		return nil
	case proto.OpcodeChunkFragment:
		return s.chunk(d)
	case proto.OpcodeWorldReady:
		return s.finishBaseline(d)
	}
	// Public catch-up can be delivered before the private status group.
	if !s.ready {
		return errors.New("live update before 219")
	}
	return s.live(op, d)
}

func (s *stream) add(e proto.EntityEntry, refresh bool) error {
	h := e.Entity
	if h == 0 || e.Kind == 0 || s.retired[h] || s.state.Items[h].Item != 0 {
		return fmt.Errorf("invalid public handle %d", h)
	}
	if old, ok := s.state.Entities[h]; ok && (!refresh || old.Kind != e.Kind || old.Proto != e.Proto) {
		return fmt.Errorf("conflicting public handle %d", h)
	}
	s.state.Entities[h] = e
	if h == 1 {
		s.state.Position = e.Pos
	}
	return nil
}

func (s *stream) cell(d *proto.Decoder) error {
	m, err := proto.DecodeCellSnapshot(d)
	if err != nil {
		return err
	}
	if !s.ready {
		n := len(s.cells)
		if n >= 49 || n != 0 && world.CompareCellCoords(world.CellCoord(s.cells[n-1]), world.CellCoord(m.Cell)) >= 0 {
			return errors.New("duplicate or misordered cell")
		}
		s.cells = append(s.cells, m.Cell)
		s.state.Cells++
	}
	for _, e := range m.Entities {
		if err := s.add(e, s.ready); err != nil {
			return err
		}
		if !s.ready && e.Entity == 1 && len(s.cells) != 25 {
			return errors.New("owner outside center snapshot")
		}
	}
	return nil
}

func (s *stream) chunk(d *proto.Decoder) error {
	m, err := proto.DecodeChunkFragment(d)
	if err != nil || s.profile.World.Mode != world.ModeClassic || m.FragIdx != 0 || m.FragCount != 1 || m.ChunkIdx >= world.ChunksPerCell {
		return errors.New("invalid classic fragment")
	}
	if !s.ready {
		i := s.state.Chunks
		if len(s.cells) != 49 || i >= 49*world.ChunksPerCell || m.Cell != s.cells[i/world.ChunksPerCell] || m.ChunkIdx != uint32(i%world.ChunksPerCell) {
			return errors.New("misordered terrain")
		}
		s.state.Chunks++
	}
	_, err = world.DecodeChunk(m.Bytes)
	return err
}

func (s *stream) finishBaseline(d *proto.Decoder) error {
	if _, err := proto.DecodeWorldReady(d); err != nil {
		return err
	}
	n := 0
	if s.profile.World.Mode == world.ModeClassic {
		n = 49 * world.ChunksPerCell
	}
	if s.ready || len(s.cells) != 49 || s.state.Chunks != n || s.state.Entities[1].Kind != sim.KindPlayer {
		return errors.New("repeated or incomplete ready")
	}
	pos := s.state.Position
	center, err := world.CellForPosition(world.Vec3{X: float64(pos.X) / 1000, Z: float64(pos.Z) / 1000})
	if err != nil {
		return err
	}
	for i, c := range s.cells {
		if c.X != center.X+int32(i/7)-3 || c.Z != center.Z+int32(i%7)-3 {
			return errors.New("incomplete cell coverage")
		}
	}
	s.ready = true
	return nil
}
