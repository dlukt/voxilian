package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jws"
	"github.com/lestrrat-go/jwx/v4/jwt"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

const fixtureAccessLifetime = 5 * time.Minute

func (f *fixture) token(t *testing.T, sub string, operator bool) string {
	t.Helper()
	v, err := f.signToken(sub, operator, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *fixture) signToken(sub string, operator bool, now time.Time) (string, error) {
	claims := map[string]any{
		jwt.IssuerKey: f.cfg.OIDC.Issuer, jwt.SubjectKey: sub, jwt.AudienceKey: []string{f.cfg.OIDC.Audience},
		jwt.IssuedAtKey: now, jwt.ExpirationKey: now.Add(fixtureAccessLifetime), "typ": "Bearer", "azp": f.cfg.OIDC.ClientID,
	}
	if operator {
		claims["resource_access"] = map[string]any{f.cfg.OIDC.Audience: map[string]any{"roles": []string{"vox-admin"}}}
	}
	tok := jwt.New()
	for k, v := range claims {
		if err := tok.Set(k, v); err != nil {
			return "", err
		}
	}
	hdr := jws.NewHeaders()
	if err := hdr.Set(jws.KeyIDKey, "test"); err != nil {
		return "", err
	}
	wire, err := jwt.Sign(tok, jwt.WithKey(jwa.RS256(), f.key, jws.WithProtectedHeaders(hdr)))
	if err != nil {
		return "", err
	}
	return string(wire), nil
}

// binaryClient uses only the public wire protocol. Each receive verifies
// the whole server sequence, including unsolicited traffic.
type binaryClient struct {
	t       *testing.T
	ctx     context.Context
	conn    *websocket.Conn
	out, in uint32
	counts  map[uint16]int
	// Last entry baseline. Entity and inventory handles are per session.
	entities map[uint32]proto.EntityEntry
	shops    map[uint32][]proto.ShopListingEntry
	items    []proto.InventoryEntry
}

func connectClient(t *testing.T, ctx context.Context, url string) *binaryClient {
	t.Helper()
	return dialClient(t, ctx, url, nil)
}

func dialClient(t *testing.T, ctx context.Context, url string, options *websocket.DialOptions) *binaryClient {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, url, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	conn.SetReadLimit(1 << 20)
	return &binaryClient{t: t, ctx: ctx, conn: conn, counts: make(map[uint16]int)}
}
func (c *binaryClient) send(op uint16, encode func(*proto.Encoder)) {
	c.t.Helper()
	c.out++
	frame, err := proto.EncodeFrame(proto.Header{Opcode: op, MsgVersion: proto.MessageVersion1, Seq: c.out}, func(e *proto.Encoder) error { encode(e); return e.Err() })
	if err != nil {
		c.t.Fatal(err)
	}
	if err = c.conn.Write(c.ctx, websocket.MessageBinary, frame); err != nil {
		c.t.Fatal(op, err)
	}
}
func (c *binaryClient) read() (uint16, *proto.Decoder) {
	c.t.Helper()
	kind, b, err := c.conn.Read(c.ctx)
	if err != nil || kind != websocket.MessageBinary {
		c.t.Fatal("binary read", err, c.counts)
	}
	h, d, err := proto.DecodeFrame(b)
	c.in++
	if err != nil || h.Seq != c.in || h.MsgVersion != proto.MessageVersion1 {
		c.t.Fatal("server sequence", h, c.in, err)
	}
	c.counts[h.Opcode]++
	if c.in%128 == 0 {
		c.send(proto.OpcodeAck, proto.Ack{AckSeq: c.in}.Encode)
	}
	return h.Opcode, d
}
func (c *binaryClient) until(want uint16) *proto.Decoder {
	c.t.Helper()
	for {
		op, d := c.read()
		if op == want {
			return d
		}
		if op == proto.OpcodeError {
			msg, err := proto.DecodeErrorMessage(d)
			c.t.Fatal("unexpected response", want, msg.Code, err)
		}
	}
}
func (c *binaryClient) hello(token string) proto.Welcome {
	c.t.Helper()
	c.send(proto.OpcodeHello, proto.Hello{ClientVersion: 1, ProtoVersion: 1, AccessToken: token}.Encode)
	m, err := proto.DecodeWelcome(c.until(proto.OpcodeWelcome))
	if err != nil {
		c.t.Fatal(err)
	}
	return m
}
func (c *binaryClient) admin(want admin.Status, args ...string) {
	c.t.Helper()
	c.send(proto.OpcodeAdminCommand, proto.AdminCommand{Args: args}.Encode)
	request := c.out
	m, err := proto.DecodeAdminResult(c.until(proto.OpcodeAdminResult))
	if err != nil || m.RequestSeq != request || m.Status != uint8(want) {
		c.t.Fatal("operator reply", m, err)
	}
}
func (c *binaryClient) create(name string) {
	c.t.Helper()
	c.send(proto.OpcodeCharacterCreate, proto.CharacterCreate{Name: name, Stats: [6]uint8{34, 34, 33, 33, 33, 33}}.Encode)
	m, err := proto.DecodeCharacterOp(c.until(proto.OpcodeCharacterOp))
	if err != nil || m.Op != proto.CharacterOpCreate || m.OK != proto.CharacterOpOK {
		c.t.Fatal(m, err)
	}
}
func (c *binaryClient) list(name string) {
	c.t.Helper()
	c.send(proto.OpcodeCharacterList, proto.CharacterListRequest{}.Encode)
	list, err := proto.DecodeCharacterList(c.until(proto.OpcodeCharacterListResult))
	if err != nil || len(list.Characters) != 1 || list.Characters[0].CharName != name || list.Characters[0].Slot != 0 {
		c.t.Fatal(list, err)
	}
}
func (c *binaryClient) enter() proto.Position {
	c.t.Helper()
	return c.enterBaseline(2)
}

// Empty inventories have no upserts. The ability count follows all
// private inventory batches, even when the player has no abilities.
func (c *binaryClient) enterBaseline(minimum int) proto.Position {
	c.t.Helper()
	c.send(proto.OpcodeEnterWorld, proto.EnterWorld{}.Encode)
	c.entities = make(map[uint32]proto.EntityEntry)
	c.shops = make(map[uint32][]proto.ShopListingEntry)
	c.items = nil
	var pos proto.Position
	var self, ready, status, abilities bool
	for !ready || !status || !abilities {
		op, d := c.read()
		switch op {
		case proto.OpcodeError:
			m, err := proto.DecodeErrorMessage(d)
			c.t.Fatal("failed entry", m.Code, err)
		case proto.OpcodeCellSnapshot:
			m, err := proto.DecodeCellSnapshot(d)
			if err != nil || ready {
				c.t.Fatal("late cell", err)
			}
			for _, e := range m.Entities {
				c.entities[e.Entity] = e
				if e.Entity == 1 {
					pos = e.Pos
					self = true
				}
			}
		case proto.OpcodeShopList:
			m, err := proto.DecodeShopList(d)
			if err != nil || c.entities[m.Vendor].Entity == 0 {
				c.t.Fatal("unknown shop", m.Vendor, err)
			}
			c.shops[m.Vendor] = m.Listings
		case proto.OpcodeWorldReady:
			if ready || !self {
				c.t.Fatal("invalid ready", c.counts)
			}
			if _, err := proto.DecodeWorldReady(d); err != nil {
				c.t.Fatal(err)
			}
			ready = true
		case proto.OpcodeInventoryDelta:
			m, err := proto.DecodeInventoryDelta(d)
			if err != nil || !ready || abilities {
				c.t.Fatal("inventory", len(m.Items), err)
			}
			c.items = append(c.items, m.Items...)
		case proto.OpcodeStatGroup:
			m, err := proto.DecodeStatGroup(d)
			if err != nil {
				c.t.Fatal(err)
			}
			if m.Entity == 1 {
				for _, s := range m.Stats {
					switch s.StatID {
					case 1:
						status = true
					case 8:
						if !ready || !status {
							c.t.Fatal("ability list before private baseline")
						}
						abilities = true
					}
				}
			}
		}
	}
	if len(c.items) < minimum {
		c.t.Fatal("incomplete inventory", len(c.items), minimum)
	}
	c.send(proto.OpcodeAck, proto.Ack{AckSeq: c.in}.Encode)
	return pos
}

// Each single-lot purchase creates one fresh arrow stack.
func checkPurchase(t *testing.T, items []proto.InventoryEntry, lots int) {
	t.Helper()
	got := map[uint16]int{}
	for _, item := range items {
		if item.Item == 0 || item.Qty == 0 {
			t.Fatal("empty inventory entry")
		}
		if item.Proto == 2201 && item.Qty != 20 {
			t.Fatal("unexpected lot size", item.Qty)
		}
		got[item.Proto] += int(item.Qty)
	}
	if got[1] != 1 || got[2] != 500-200*lots || got[2201] != 20*lots || len(items) != 2+lots {
		t.Fatal("expected mace, coin balance and arrow lots", lots, got)
	}
}

func (c *binaryClient) fletcher() uint32 {
	c.t.Helper()
	for handle, entry := range c.entities {
		if entry.Proto == 2022 && slices.Contains(c.shops[handle], proto.ShopListingEntry{Listing: 2201, Qty: 20, Price: 200}) {
			return handle
		}
	}
	c.t.Fatal("no Saltwind fletcher with the expected arrow listing")
	return 0
}

func (c *binaryClient) move(input uint32, dir uint8) proto.Position {
	c.t.Helper()
	c.send(proto.OpcodeMove, proto.Move{InputSeq: input, HeldDirs: dir}.Encode)
	for {
		m, err := proto.DecodeEntityMove(c.until(proto.OpcodeEntityMove))
		if err != nil {
			c.t.Fatal(err)
		}
		if m.Entity == 1 && m.LastProcessedInputSeq == input {
			return m.Pos
		}
	}
}
func (c *binaryClient) say(text string) {
	c.t.Helper()
	c.send(proto.OpcodeSay, proto.Say{Channel: sim.ChatSpeech, Text: text}.Encode)
	m, err := proto.DecodeSaid(c.until(proto.OpcodeSaid))
	if err != nil || m.From != 1 || m.Text != text {
		c.t.Fatal(m, err)
	}
}
