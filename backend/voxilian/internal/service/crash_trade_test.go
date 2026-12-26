//go:build unix

package service

import (
	"context"
	"slices"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func (c *binaryClient) peer() uint32 {
	c.t.Helper()
	var id uint32
	for h, v := range c.entities {
		if v.Kind == sim.KindPlayer && h != 1 {
			if id != 0 {
				c.t.Fatal("multiple peer players in isolated world")
			}
			id = h
		}
	}
	if id == 0 {
		c.t.Fatal("missing peer")
	}
	return id
}

func (c *binaryClient) itemHandle(id uint16) uint32 {
	c.t.Helper()
	for _, item := range c.items {
		if item.Proto == id {
			return item.Item
		}
	}
	c.t.Fatal("missing item", id)
	return 0
}

func (c *binaryClient) terms(n int, state uint8) {
	c.t.Helper()
	offer, err := proto.DecodeOfferUpdate(c.until(proto.OpcodeOfferUpdate))
	if err != nil || len(offer.Items) != n || offer.State != state || offer.With == 0 {
		c.t.Fatal("unexpected offer", offer, err)
	}
	if c.in%128 != 0 {
		c.send(proto.OpcodeAck, proto.Ack{AckSeq: c.in}.Encode)
	}
}

func offerMaceForCoins(a, b *binaryClient) {
	a.t.Helper()
	a.send(proto.OpcodeOffer, proto.Offer{Target: a.peer(), Items: []uint32{a.itemHandle(1)}}.Encode)
	a.terms(1, 0)
	b.terms(1, 0)
	b.send(proto.OpcodeCounter, proto.Counter{Items: []uint32{b.itemHandle(2)}}.Encode)
	a.terms(2, 0)
	b.terms(2, 0)
	b.send(proto.OpcodeAccept, proto.Accept{}.Encode)
	a.terms(2, 2)
	a.send(proto.OpcodeAccept, proto.Accept{}.Encode)
}

// The player who offered the mace now owns the two coin stacks.
// The other owns both maces. Neither inventory may contain a preview.
func tradePack(t *testing.T, items []proto.InventoryEntry, id uint16) {
	t.Helper()
	qty := uint16(1)
	if id == 2 {
		qty = 500
	}
	if len(items) != 2 || items[0].Item == items[1].Item {
		t.Fatal("missing or duplicate stack", items)
	}
	for _, item := range items {
		if item.Item == 0 || item.Proto != id || item.Qty != qty || item.Location != proto.InventoryLocationDirect {
			t.Fatal("unexpected ownership", item)
		}
	}
}

type tradeStack struct {
	ID, Revision int64
	Proto, Qty   int
	Owner        string
}

func tradeRows(t *testing.T, ctx context.Context, db *pgx.Conn, revision int) []tradeStack {
	t.Helper()
	var players, total, verified int
	err := db.QueryRow(ctx, `SELECT
  (SELECT count(*) FROM characters WHERE revision=$1),count(*),
  count(DISTINCT a.item_id) FILTER(WHERE a.kind=$2 AND a.qty=i.qty AND a.cpty_character_id=l.character_id
    AND ((src.name='Finch' AND dst.name='Raven' AND i.proto=1) OR
         (src.name='Raven' AND dst.name='Finch' AND i.proto=2)))
 FROM ledger a LEFT JOIN item_instances i ON i.id=a.item_id
 LEFT JOIN item_locations l ON l.item_id=i.id
 LEFT JOIN characters src ON src.id=a.actor_character_id
 LEFT JOIN characters dst ON dst.id=a.cpty_character_id`, revision, store.LedgerTrade).Scan(&players, &total, &verified)
	if err != nil || players != 2 || total != 2*revision || verified != total {
		t.Fatal("trade revisions and audit", players, total, verified, err)
	}
	rows, err := db.Query(ctx, `SELECT i.id,i.revision,i.proto,i.qty,c.name::text
 FROM item_instances i LEFT JOIN item_locations l ON l.item_id=i.id AND l.kind=0
 LEFT JOIN characters c ON c.id=l.character_id ORDER BY i.id`)
	if err != nil {
		t.Fatal(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tradeStack])
	if err != nil || len(items) != 4 {
		t.Fatal("trade stacks", len(items), err)
	}
	return items
}

func TestCrashTradePG(t *testing.T) {
	ctx, f, game := crashDrill(t)
	pair := func(p *binaryProcess, create bool) (*binaryClient, *binaryClient) {
		t.Helper()
		raven, _ := compiledPlayer(t, ctx, f, p, "raven", "Raven", create)
		finch, _ := compiledPlayer(t, ctx, f, p, "finch", "Finch", create)
		return finch, raven
	}
	p := game.start(t)
	finch, raven := pair(p, true)
	b := interruptAfter(t, ctx, game, "INSERT ON ledger")
	original := tradeRows(t, ctx, b.observer, 0)
	offerMaceForCoins(finch, raven)
	b.crash(t, ctx, p, "INSERT INTO ledger")
	if got := tradeRows(t, ctx, b.observer, 0); !slices.Equal(got, original) {
		t.Fatal("partial trade", got)
	}
	p = game.start(t)
	finch, raven = pair(p, false)
	checkPurchase(t, finch.items, 0)
	checkPurchase(t, raven.items, 0)
	offerMaceForCoins(finch, raven)
	for _, c := range []*binaryClient{finch, raven} {
		m, err := proto.DecodeTradeResult(c.until(proto.OpcodeTradeResult))
		if err != nil || m.OK != 1 {
			t.Fatal("trade completion", m, err)
		}
	}
	killGame(t, p)
	waitForWorldRelease(t, ctx, b.observer)
	want := slices.Clone(original)
	for i, item := range want {
		switch {
		case item.Owner == "Finch" && item.Proto == 1:
			want[i].Owner = "Raven"
		case item.Owner == "Raven" && item.Proto == 2:
			want[i].Owner = "Finch"
		default:
			continue
		}
		want[i].Revision++
	}
	if got := tradeRows(t, ctx, b.observer, 1); !slices.Equal(got, want) {
		t.Fatal("transfer mismatch", got, want)
	}
	p = game.start(t)
	finch, raven = pair(p, false)
	tradePack(t, finch.items, 2)
	tradePack(t, raven.items, 1)
	if got := tradeRows(t, ctx, b.observer, 1); !slices.Equal(got, want) {
		t.Fatal("trade replay", got)
	}
	p.signal(t, syscall.SIGTERM, true)
	t.Log("verified two owners, four original item IDs, two maces, 1000 coins, two committed trade rows")
}
