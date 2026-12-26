package gateway

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

type inspectCells struct {
	OutboundProducer
	check func(session.ID, proto.CellSnapshot) error
	t     *testing.T
}

func (p inspectCells) TryCritical(sid session.ID, opcode, ver uint16, encode func(*proto.Encoder) error) error {
	if opcode == proto.OpcodeCellSnapshot {
		frame, err := proto.DecodeCellSnapshot(proto.NewDecoder(encodeCall(p.t, opcode, encode)))
		if err != nil {
			return err
		}
		if err = p.check(sid, frame); err != nil {
			return err
		}
	}
	return p.OutboundProducer.TryCritical(sid, opcode, ver, encode)
}

func TestEnteringCellSnapshots(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f, live := newLiveFanout(t)
		p := f.prods[f.addSession(DefaultOutboundPolicy())]
		defer p.StopOutbound("done")
		admitted := 0
		rejected := errors.New("saturated")
		sid := f.reg.Create(inspectCells{OutboundProducer: p, t: t, check: func(sid session.ID, m proto.CellSnapshot) error {
			for _, id := range []sim.EntityID{30, 40} {
				if _, visible, _ := f.presence.VisibleHandle(sid, id); visible {
					t.Fatal("unadmitted mapping", id)
				}
			}
			if fail && admitted == 4 {
				return rejected
			}
			admitted++
			return nil
		}})
		put := func(id sim.EntityID, x float64, kind uint8, protoID uint16) {
			t.Helper()
			if err := live.Index.Put(EntityPresentation{EntityID: id, Position: world.Vec3{X: x}, Kind: kind, Proto: protoID}); err != nil {
				t.Fatal(err)
			}
		}
		put(10, -96, sim.KindGroundItem, 3)
		put(20, 103, sim.KindHostile, 5)
		put(40, 140, sim.KindNPC, 2022)
		put(30, 129, sim.KindGroundItem, 4)
		plan, err := live.presence.prepareBaseline(entryPreview(), live.Index, live.shops.Load())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.presence.activateBaseline(sid, plan, worldRuntimeBase); err != nil {
			t.Fatal(err)
		}
		f.bootstrap(sid)
		if len(p.snapshot()) != 0 {
			t.Fatal(p.opcodes())
		}
		put(20, 132, sim.KindHostile, 5)  // retained between the two coverage sets
		put(50, 1, sim.KindGroundItem, 1) // newcomer in a retained cell
		delta, err := f.presence.UpdateCenter(sid, world.CellCoord{X: 1})
		if err != nil {
			t.Fatal(err)
		}
		err = live.publishCells(sid, delta.Entered, sim.MovementUpdate{EntityID: 99, Position: world.Vec3{X: 33}})
		if fail {
			if !errors.Is(err, rejected) || admitted != 4 || len(f.presence.Viewers(30)) != 0 || len(f.presence.Viewers(40)) != 0 {
				t.Fatal("partial visibility", err, admitted)
			}
			if h, _, err := f.presence.EnsureVisible(sid, 60); err != nil || h <= 5 {
				t.Fatal("reused a handle after partial admission", h, err)
			}
			continue
		}
		if err != nil || admitted != 7 {
			t.Fatal(err, admitted)
		}
		frames := callsFor(p, proto.OpcodeCellSnapshot)
		for i, c := range delta.Entered {
			m, err := proto.DecodeCellSnapshot(proto.NewDecoder(frames[i].payload))
			if err != nil || m.Cell != proto.Cell(c) {
				t.Fatal(i, m, err)
			}
			if c.Z == 0 {
				if len(m.Entities) != 3 || m.Entities[0].Entity != 3 || m.Entities[1].Entity != 4 || m.Entities[2].Entity != 5 || m.Entities[2].Proto != 2022 {
					t.Fatal("lost order or identity", m)
				}
			} else if len(m.Entities) != 0 {
				t.Fatal("expected empty cell", m)
			}
		}
		for i, id := range []sim.EntityID{20, 30, 40, 50} {
			if got, ok := f.presence.ResolveHandle(sid, NetEntityID(3+i)); !ok || got != id {
				t.Fatal(i, got, ok)
			}
		}
		if _, ok := f.presence.ResolveHandle(sid, 2); ok {
			t.Fatal("stale handle")
		}
		creates, removes, shops := callsFor(p, proto.OpcodeEntityCreate), callsFor(p, proto.OpcodeEntityRemove), callsFor(p, proto.OpcodeShopList)
		if len(creates) != 1 || len(removes) != 1 || len(shops) != 1 || decodeCreate(t, creates[0].payload).Entity.Entity != 6 || decodeRemove(t, removes[0].payload).Entity != 2 {
			t.Fatal("incorrect deltas", p.opcodes())
		}
		if list, err := proto.DecodeShopList(proto.NewDecoder(shops[0].payload)); err != nil || list.Vendor != 5 || p.opcodes()[7] != proto.OpcodeShopList {
			t.Fatal(list, err, p.opcodes())
		}
	}
}

func TestCellReservationRetiredDuringAdmission(t *testing.T) {
	r, _ := NewPresenceRegistry(testPolicy())
	snap, err := r.Activate(1, 8, 7, world.CellCoord{}, worldRuntimeBase)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = r.EnsureVisible(1, 12); err != nil {
		t.Fatal(err)
	}
	c, err := r.reserveCells(snap, []EntityPresentation{{EntityID: 12}, {EntityID: 13}})
	if err != nil {
		t.Fatal(err)
	}
	if _, h, err := r.inventoryHandle(7, 900, false); err != nil || h != 4 {
		t.Fatal("overlapping private handle", h, err)
	}
	if _, _, err = r.HideVisible(1, 12); err != nil {
		t.Fatal(err)
	}
	if err = r.publishReserved(snap, c); err == nil {
		t.Fatal("published past concurrent retirement")
	}
	if _, ok := r.ResolveHandle(1, 3); ok {
		t.Fatal("partial publication")
	}
	if _, err = r.Deactivate(1); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Activate(1, 8, 7, world.CellCoord{}, worldRuntimeBase); err != nil {
		t.Fatal(err)
	}
	if err = r.publishReserved(snap, c); !errors.Is(err, ErrPresenceNotFound) {
		t.Fatal("cross-epoch publication", err)
	}
}
