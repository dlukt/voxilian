//go:build linux

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Cross the first live ACK boundary after a fully acknowledged baseline.
func faultWire(t *testing.T, p Profile) ([][]byte, uint32) {
	t.Helper()
	var frames [][]byte
	send := func(op uint16, m message) { frames = append(frames, frame(t, uint32(len(frames)+1), op, m)) }
	send(200, proto.Welcome{ServerTimeMs: 1, World: p.World, Chunk: 16, AOIRadius: 96, TickRates: []uint16{20}})
	send(216, proto.CharacterList{Characters: []proto.CharacterSummary{{CharName: p.Name}}})
	send(217, proto.CharacterOp{Op: proto.CharacterOpEnterWorld, OK: proto.CharacterOpOK})
	for x := int32(-3); x <= 3; x++ {
		for z := int32(-3); z <= 3; z++ {
			m := proto.CellSnapshot{Cell: proto.Cell{X: x, Z: z}}
			if x == 0 && z == 0 {
				m.Entities = []proto.EntityEntry{{Kind: sim.KindPlayer, Entity: 1}}
			}
			send(203, m)
		}
	}
	send(219, proto.WorldReady{})
	send(208, hud())
	send(211, coins(3, 500))
	send(208, abilities())
	entered := uint32(len(frames))
	for len(frames) < 70 {
		send(205, proto.EntityMove{Entity: 1})
	}
	return frames, entered
}

func observeFault(ctx context.Context, conn *websocket.Conn, frames [][]byte, entry uint32, normal bool, sent chan struct{}) error {
	var seq uint32
	read := func(op uint16, ack uint32) error {
		kind, b, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		h, d, err := proto.DecodeFrame(b)
		seq++
		if kind != websocket.MessageBinary || err != nil || h.Seq != seq || h.Opcode != op {
			return fmt.Errorf("client opcode %d, want %d at %d", h.Opcode, op, seq)
		}
		if op == proto.OpcodeAck {
			a, err := proto.DecodeAck(d)
			if err != nil || a.AckSeq != ack {
				return fmt.Errorf("ack %d, want %d", a.AckSeq, ack)
			}
		}
		return nil
	}
	for i, buf := range frames {
		if i < 3 {
			if err := read([]uint16{100, 121, 124}[i], 0); err != nil {
				return err
			}
		} else if uint32(i) == entry {
			if err := read(125, entry); err != nil {
				return err
			}
		}
		if err := conn.Write(ctx, websocket.MessageBinary, buf); err != nil {
			return err
		}
	}
	close(sent)
	if normal {
		if err := read(125, 64); err != nil {
			return err
		}
	}
	// The test sends this marker when the expected reads have completed.
	return read(117, 0)
}

func TestFaultAfterEntry(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fault Fault
	}{{"normal", 0}, {"withhold", WithholdACK}, {"stall", StallReader}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			profile := Profile{Name: "Wren", World: proto.WorldInfo{Mode: world.ModeProcedural, Version: world.Version, Seed: 257}}
			wire, entry := faultWire(t, profile)
			sent := make(chan struct{})
			outcome := make(chan error, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					outcome <- err
					return
				}
				defer conn.CloseNow()
				outcome <- observeFault(ctx, conn, wire, entry, tc.fault == 0, sent)
				<-ctx.Done()
			}))
			defer server.Close()
			var c *Client
			var err error
			if tc.fault == 0 {
				c, err = Connect(ctx, server.Listener.Addr().String(), profile, "sentinel")
			} else {
				c, err = ConnectFault(ctx, server.Listener.Addr().String(), profile, "sentinel", tc.fault)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			select {
			case <-sent:
			case err := <-outcome:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal("wire blocked")
			}
			want := uint64(len(wire))
			if tc.fault == StallReader {
				want = uint64(entry)
			}
			for c.Stats().Frames < want && ctx.Err() == nil {
				time.Sleep(time.Millisecond)
			}
			if c.EntryFrames() != uint64(entry) || c.Stats().Frames != want {
				t.Fatal(c.EntryFrames(), c.Stats(), want)
			}
			if err = c.Say(ctx, 1, "marker"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-outcome:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("no marker")
			}
			cancel()
			select {
			case <-c.Done():
				if !errors.Is(c.Err(), context.Canceled) {
					t.Fatal(c.Err())
				}
			case <-time.After(2 * time.Second):
				t.Fatal("worker leak")
			}
		})
	}
}

func TestFaultAdmission(t *testing.T) {
	for _, fault := range []Fault{0, WithholdACK, StallReader, 255} {
		if _, err := ConnectFault(t.Context(), "example.invalid:8000", Profile{}, "sentinel", fault); err == nil {
			t.Fatal("allowed remote fault")
		}
	}
	for _, fault := range []Fault{0, 255} {
		if _, err := ConnectFault(t.Context(), "127.0.0.1:8000", Profile{}, "sentinel", fault); err == nil || err.Error() != "unknown client fault" {
			t.Fatal("unknown mode", err)
		}
	}
}
