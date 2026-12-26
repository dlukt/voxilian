package persist

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Keep the receipt boundary explicit. A transport failure here cannot
// establish whether the underlying transaction committed.
type transferCommitter interface {
	CommitTransfer(context.Context, store.TransferRequest) (store.TransferResult, error)
}

func (p *Players) MoveItem(ctx context.Context, r sim.ItemAction) error {
	return p.transfer(ctx, func() (sim.Transfer, error) { return p.engine.EnqueueBeginItemAction(ctx, r) })
}
func (p *Players) UseWand(ctx context.Context, r sim.WandAction) error {
	return p.transfer(ctx, func() (sim.Transfer, error) { return p.engine.EnqueueBeginWand(ctx, r) })
}
func (p *Players) transfer(ctx context.Context, begin func() (sim.Transfer, error)) error {
	if !p.available() {
		return sim.ErrPersistenceUnavailable
	}
	select {
	case p.permits <- struct{}{}:
		defer func() { <-p.permits }()
	default:
		return sim.ErrPlayerBusy
	}
	tr, err := begin()
	if err != nil {
		return err
	}
	return p.commitTransfer(ctx, tr, "transfer")
}

func storePlace(p sim.ItemPlace) (store.Place, error) {
	x, y, z, err := storePosition(p.Position.X, p.Position.Y, p.Position.Z)
	if err != nil {
		return store.Place{}, err
	}
	return store.Place{Owner: int64(p.Owner), Parent: p.Parent, Slot: p.Slot, Region: p.Region, Position: store.GroundPosition{X: x, Y: y, Z: z}}, nil
}

func transferRequest(tr sim.Transfer) (store.TransferRequest, []sim.AggregateKey, error) {
	req := store.TransferRequest{At: tr.At}
	var keys []sim.AggregateKey
	for _, v := range tr.Players {
		snap, err := characterImage(v)
		if err != nil {
			return req, nil, err
		}
		req.Characters = append(req.Characters, snap)
		keys = append(keys, deathCharacterKey(snap.ID))
	}
	for _, m := range tr.Moves {
		from, err := storePlace(m.From)
		if err != nil {
			return req, nil, err
		}
		to, err := storePlace(m.To)
		if err != nil {
			return req, nil, err
		}
		row := store.ItemMovement{Kind: int16(m.Kind), ID: m.Item.ID, ProtoID: m.Item.ProtoID, Before: m.Item.Qty, Qty: m.Qty, From: from, To: to}
		if m.Kind == sim.ModifyItem || m.Kind == sim.ConjureItem {
			row.Hits, row.Enchants = m.Item.Hits, slices.Clone(m.Item.Enchants)
		}
		if m.Kind == sim.ConjureItem {
			if m.Item.ID != 0 || m.Item.Qty != m.Qty {
				return req, nil, sim.ErrInvalidCriticalSet
			}
			row.Before = 0
		} else {
			keys = append(keys, deathItemKey(m.Item.ID))
		}
		req.Moves = append(req.Moves, row)
	}
	return req, keys, nil
}

// Capture revisions only while the canonical Saver set owns every
// changed root. Neither movement order nor actor order is lock order.
func (p *Players) writeTransfer(ctx context.Context, tr sim.Transfer) (sim.TransferReceipt, error) {
	receipt := sim.TransferReceipt{ID: tr.ID}
	req, keys, err := transferRequest(tr)
	if err != nil {
		return receipt, err
	}
	if err = p.witnessContents(tr, &req); err != nil {
		return receipt, err
	}
	_, err = p.saver.WriteCriticalSet(ctx, keys, func(ctx context.Context, expected []sim.AggregateRevision) ([]sim.AggregateRevision, error) {
		rev := make(map[sim.AggregateKey]int64, len(expected))
		for _, v := range expected {
			rev[v.Key] = v.Revision
		}
		for i := range req.Characters {
			c := &req.Characters[i]
			c.ExpectedRevision = rev[deathCharacterKey(c.ID)]
		}
		for i := range req.Moves {
			m := &req.Moves[i]
			m.ExpectedRevision = rev[deathItemKey(m.ID)]
			if m.Kind == store.LedgerDrop {
				if receipt.GroundRevisions == nil {
					receipt.GroundRevisions = make(map[int64]int64)
				}
				receipt.GroundRevisions[m.ID] = m.ExpectedRevision + 1
			}
		}
		res, err := p.transfers.CommitTransfer(ctx, req)
		if err != nil {
			return nil, mapStale("transfer", err)
		}
		receipt.Created = res.Created
		for i := range expected {
			expected[i].Revision++
		}
		return expected, nil
	})
	if errors.Is(err, store.ErrProtectedItem) && p.reconcileDeniedTrade(ctx, req, keys) {
		return receipt, sim.ErrActionDenied
	}
	return receipt, err
}

// Held participants cannot leave. Reassign registrations before
// releasing the owner holds, including untouched children of moved bags.
func (p *Players) adoptTransfer(tr sim.Transfer, r sim.TransferReceipt) error {
	after := make(map[int64][]sim.AggregateKey, len(tr.Players))
	for _, v := range tr.Players {
		id := int64(v.Entity.CharacterID)
		keys := []sim.AggregateKey{deathCharacterKey(id)}
		for _, it := range v.Durable.Items {
			keys = append(keys, deathItemKey(it.ID))
		}
		for _, c := range v.Contents {
			keys = append(keys, deathItemKey(c.Item.ID))
		}
		after[id] = keys
	}
	created := r.Created
	var fresh []sim.AggregateKey
	for _, m := range tr.Moves {
		if !m.CreatesInstance() {
			continue
		}
		id := int64(m.To.Owner)
		if len(created) == 0 || created[0] <= 0 || after[id] == nil {
			return sim.ErrStaleChange
		}
		key := deathItemKey(created[0])
		fresh = append(fresh, key)
		after[id] = append(after[id], key)
		created = created[1:]
	}
	if len(created) != 0 || r.ID != tr.ID {
		return sim.ErrStaleChange
	}
	// Validate the entire receipt before changing Saver membership.
	// A malformed later ID must not leave the first one registered.
	var tracked []sim.AggregateKey
	adopted := false
	defer func() {
		if !adopted {
			for _, key := range tracked {
				_ = p.saver.Untrack(key)
			}
		}
	}()
	for _, key := range fresh {
		if err := p.saver.Track(key, 0); err != nil {
			return err
		}
		tracked = append(tracked, key)
	}
	for _, m := range tr.Moves {
		if m.Kind == sim.ExpendItem && m.Qty == m.Item.Qty {
			if err := p.retireKey(int64(m.From.Owner), deathItemKey(m.Item.ID)); err != nil {
				return err
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range after {
		if p.retiring[id] || p.roots[id] == nil {
			return sim.ErrStaleChange
		}
	}
	for id, keys := range after {
		p.roots[id] = keys
	}
	adopted = true
	return nil
}

func (p *Players) commitTransfer(ctx context.Context, tr sim.Transfer, op string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	receipt, err := p.writeTransfer(ctx, tr)
	outcome := sim.ChangeCommitted
	if err != nil {
		outcome = sim.ChangeAborted
		if errors.Is(err, sim.ErrSaverReconcileRequired) || errors.Is(err, sim.ErrAggregateNotTracked) {
			outcome = sim.ChangeUncertain
		}
	} else if err = p.adoptTransfer(tr, receipt); err != nil {
		outcome = sim.ChangeUncertain
	}
	// No deadline from an interrupted connection may abandon a hold.
	delivery := context.Background()
	finishErr := retryOwner(delivery, func() error { return p.engine.EnqueueFinishTransfer(delivery, receipt, outcome) })
	err = errors.Join(err, finishErr)
	p.observed(op, err)
	if (outcome == sim.ChangeUncertain || finishErr != nil) && p.TransferFailed != nil {
		p.TransferFailed(tr, err)
	}
	return err
}

// SubmitTransfer admits a server-initiated transfer without blocking the
// owner. A false result leaves rollback to the submitting owner turn.
func (p *Players) SubmitTransfer(tr sim.Transfer) bool {
	if !p.admitAutomatic(&p.automaticTransfers) {
		return false
	}
	go func() {
		defer p.automaticTransfers.finish()
		defer func() { <-p.permits }()
		// commitTransfer delivers every outcome to the owner, including a
		// clean rollback. Only ambiguous failures require a recovery callback.
		_ = p.commitTransfer(context.Background(), tr, "transfer")
	}()
	return true
}

// WaitTransfers joins automatic deliveries after admission stops and
// before closing the simulation owner.
func (p *Players) WaitTransfers() { _ = p.automaticTransfers.join(context.Background(), false) }

// DrainTransfers seals automatic transfer work and waits for owner receipts.
func (p *Players) DrainTransfers(ctx context.Context) error { return p.automaticTransfers.drain(ctx) }
