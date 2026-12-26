package sim

import (
	"errors"
	"maps"
	"testing"
)

// Track every identity independently of inventory ordering, equipment
// slots and the server's movement list. A bag's children must follow it
// without changing parent, quantity, prototype, hits or enchantments.
type custody struct {
	owner            EntityID
	root, parent     int64
	proto, qty, hits int32
	enchants         string
}

func custodyOf(t *testing.T, e *Engine, players ...EntityID) map[int64]custody {
	t.Helper()
	got := make(map[int64]custody)
	for _, p := range players {
		v, err := e.PlayerView(p)
		if err != nil || ValidateInventory(v.Durable.Items, v.Contents) != nil {
			t.Fatal(v, err)
		}
		add := func(i PlayerInventoryItemState, root, parent int64) {
			if _, duplicate := got[i.ID]; duplicate {
				t.Fatal("duplicate ownership", i.ID)
			}
			got[i.ID] = custody{p, root, parent, i.ProtoID, i.Qty, i.Hits, string(i.Enchants)}
		}
		for _, i := range v.Durable.Items {
			add(i, i.ID, 0)
		}
		for _, c := range v.Contents {
			add(c.Item, c.RootID, c.ParentID)
		}
	}
	return got
}

func FuzzTradeConservation(f *testing.F) {
	// Both directions, reoffers, interrupted final acceptance and replay.
	for _, seed := range [][]byte{{0, 3, 4, 5}, {1, 2, 5, 4, 0, 3, 4, 5}, {0, 3, 4, 2, 5, 4}, {0, 3, 4, 133, 5}, {0, 4, 7, 5}, {0, 3, 69, 4, 5}, {16, 35, 4, 5}} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, steps []byte) {
		if len(steps) > 128 {
			steps = steps[:128]
		}
		e, a, b, events := tradePair(t)
		model := custodyOf(t, e, a, b)
		var current TradeEvent
		for i, op := range steps {
			actor, peer := a, b
			if op&1 != 0 {
				actor, peer = peer, actor
			}
			m := TradeRequest{Actor: actor, Target: peer, Action: TradeAction((op>>1)&3) + 1, Revision: current.Revision}
			if op&64 != 0 {
				m.Revision--
			}
			if m.Action == OpenTrade || m.Action == CounterTrade {
				v, _ := e.PlayerView(actor)
				if n := len(v.Durable.Items); n > 0 {
					id := v.Durable.Items[int(op>>3)%n].ID
					m.Items = []int64{id}
					switch op & 48 {
					case 16:
						m.Items = nil
					case 32:
						m.Items = []int64{id, id}
					case 48:
						if n > 1 {
							m.Items = append(m.Items, v.Durable.Items[(int(op>>3)+1)%n].ID)
						}
					}
				}
			}
			before := len(*events)
			tr, err := e.ApplyTrade(m)
			if tr.ID != 0 {
				if err != nil || m.Action != AcceptTrade || current.Stage != TradeUpdated || m.Revision != current.Revision || len(*events) != before {
					t.Fatal("unconfirmed", i, m, current, err)
				}
				for _, id := range []EntityID{actor, peer} {
					if _, err := e.ApplyTrade(TradeRequest{Action: CancelTrade, Actor: id}); err == nil {
						t.Fatal("cancelled held trade")
					}
				}
				receipt := TransferReceipt{ID: tr.ID}
				outcome := ChangeCommitted
				if op&128 != 0 {
					outcome = ChangeAborted
				}
				if err := e.FinishTransfer(receipt, outcome); err != nil {
					t.Fatal(err)
				}
				if err := e.FinishTransfer(receipt, outcome); !errors.Is(err, ErrStaleChange) {
					t.Fatal(err)
				}
				if outcome == ChangeCommitted {
					for j, s := range current.Sides {
						if current.Accepted[j] != (s.Player == peer) {
							t.Fatal("confirmation mismatch", s.Player, current)
						}
						for _, root := range s.Items {
							if model[root.ID].owner != s.Player {
								t.Fatal("wrong owner", root.ID)
							}
							for id, state := range model {
								if state.root == root.ID {
									state.owner = current.Sides[1-j].Player
									model[id] = state
								}
							}
						}
					}
				}
			}
			if len(*events) > before {
				current = (*events)[len(*events)-1]
			}
			if got := custodyOf(t, e, a, b); !maps.Equal(got, model) {
				t.Fatal(i, m, got, model)
			}
		}
	})
}
