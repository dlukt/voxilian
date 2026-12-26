package loadtest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/dlukt/voxilian/internal/proto"
)

// The only caller is the test owning a fresh 127.0.0.1:0 listener.
// Reject hostnames, secondary URL components and non-loopback routes.
func endpoint(addr string) (string, error) {
	a, err := netip.ParseAddrPort(addr)
	if err != nil || !a.Addr().IsLoopback() || a.Addr().Zone() != "" || a.Port() == 0 {
		return "", errors.New("load client requires a literal loopback socket")
	}
	return "ws://" + a.String() + "/ws", nil
}

// Fault affects a single client and only stops reads or ACKs after
// consuming the initial stream and sending the final cumulative ACK.
type Fault uint8

const (
	WithholdACK Fault = iota + 1
	StallReader
)

type Client struct {
	entry  Stats
	fault  Fault
	conn   *websocket.Conn
	life   context.Context
	cancel context.CancelFunc
	done   chan struct{}
	err    error // published by closing done
	mu     sync.Mutex
	stream *stream
	writer sync.Mutex
	out    uint32
}

// Connect completes the public and private baseline synchronously,
// then runs a single reader until cancellation or a protocol failure.
// The supplied context owns the entire connection, including entry.
func Connect(ctx context.Context, address string, p Profile, token string) (*Client, error) {
	return connect(ctx, address, p, token, nil, 0)
}

func connect(ctx context.Context, address string, p Profile, token string, dialer *net.Dialer, fault Fault) (*Client, error) {
	url, err := endpoint(address)
	if err != nil {
		return nil, err
	}
	entry, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	// A dedicated transport has no proxy and doesn't reuse a connection
	// from another application. Redirects cannot change the destination.
	transport := &http.Transport{DisableKeepAlives: true}
	if dialer != nil {
		transport.DialContext = dialer.DialContext
	}
	httpClient := &http.Client{Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	conn, _, err := websocket.Dial(entry, url, &websocket.DialOptions{HTTPClient: httpClient})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(proto.MaxFrameSize)
	life, cancel := context.WithCancel(ctx)
	c := &Client{conn: conn, life: life, cancel: cancel, done: make(chan struct{}), stream: newStream(p)}
	if err = c.enter(entry, token); err != nil {
		cancel()
		_ = conn.CloseNow()
		if entry.Err() != nil {
			return nil, entry.Err()
		}
		return nil, err
	}
	c.entry = c.stream.state.Stats
	c.fault = fault
	go c.run()
	return c, nil
}

func (c *Client) enter(ctx context.Context, token string) error {
	hello := proto.Hello{ClientVersion: 1, ProtoVersion: 1, AccessToken: token}
	if err := c.send(ctx, proto.OpcodeHello, hello.Encode); err != nil {
		return err
	}
	if err := c.read(ctx); err != nil {
		return err
	}
	if err := c.send(ctx, proto.OpcodeCharacterList, proto.CharacterListRequest{}.Encode); err != nil {
		return err
	}
	if err := c.read(ctx); err != nil {
		return err
	}
	if err := c.send(ctx, proto.OpcodeEnterWorld, proto.EnterWorld{}.Encode); err != nil {
		return err
	}
	for !c.stream.entered {
		if err := c.read(ctx); err != nil {
			return err
		}
	}
	return nil
}

// EntryFrames is the physical sequence acknowledged at the private
// baseline boundary, captured before starting any live reader.
func (c *Client) EntryFrames() uint64 { return c.entry.Frames }

// EntryStats captures all messages through the last private baseline
// frame and excludes any live traffic during the rest of a group join.
func (c *Client) EntryStats() Stats { return c.entry }

func (c *Client) run() {
	if c.fault == StallReader {
		<-c.life.Done()
	} else {
		for c.err == nil {
			c.err = c.read(c.life)
		}
	}
	if err := c.life.Err(); err != nil {
		c.err = err
	}
	c.cancel()
	_ = c.conn.CloseNow()
	close(c.done)
}

func (c *Client) read(ctx context.Context) error {
	kind, buf, err := c.conn.Read(ctx)
	if err != nil {
		return err
	}
	if kind != websocket.MessageBinary {
		return errors.New("non-binary server message")
	}
	c.mu.Lock()
	entered := c.stream.entered
	err = c.stream.accept(buf)
	seq, complete := c.stream.seq, !entered && c.stream.entered
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if c.fault != WithholdACK && (seq%64 == 0 || complete) {
		return c.send(ctx, proto.OpcodeAck, proto.Ack{AckSeq: seq}.Encode)
	}
	return nil
}

// Gameplay, renewal and cumulative ACKs share one physical write order.
// Never hold the receive state lock across any socket operation.
func (c *Client) send(ctx context.Context, op uint16, encode func(*proto.Encoder)) error {
	c.writer.Lock()
	defer c.writer.Unlock()
	if err := c.life.Err(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	buf, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: proto.MessageVersion1, Seq: c.out + 1}, func(e *proto.Encoder) error { encode(e); return e.Err() })
	if err != nil {
		return fmt.Errorf("encode opcode %d: %w", op, err)
	}
	write, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err = c.conn.Write(write, websocket.MessageBinary, buf); err != nil {
		return fmt.Errorf("write opcode %d: %w", op, err)
	}
	c.out++
	return nil
}

func (c *Client) Move(ctx context.Context, m proto.Move) error {
	return c.send(ctx, proto.OpcodeMove, m.Encode)
}
func (c *Client) Say(ctx context.Context, channel uint8, text string) error {
	return c.send(ctx, proto.OpcodeSay, proto.Say{Channel: channel, Text: text}.Encode)
}
func (c *Client) Give(ctx context.Context, target, item uint32) error {
	return c.send(ctx, proto.OpcodeGive, proto.Give{Target: target, Item: item, Qty: 1}.Encode)
}
func (c *Client) Attack(ctx context.Context, target uint32) error {
	return c.send(ctx, proto.OpcodeAttack, proto.Attack{Target: target}.Encode)
}
func (c *Client) Reauth(ctx context.Context, token string) error {
	return c.send(ctx, proto.OpcodeReauth, proto.Reauth{AccessToken: token}.Encode)
}

func (c *Client) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stream.state.Stats
}
func (c *Client) View() View {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stream.view()
}

func (c *Client) Done() <-chan struct{} { return c.done }
func (c *Client) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}
func (c *Client) Close() {
	c.cancel()
	_ = c.conn.CloseNow()
	<-c.done
}
