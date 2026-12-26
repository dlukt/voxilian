package persist

import (
	"context"
	"errors"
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
	if !p.available() {
		return sim.ErrPersistenceUnavailable
	}
	select {
	case p.permits <- struct{}{}:
		defer func() { <-p.permits }()
	default:
		return sim.ErrPlayerBusy
	}
	tr, err := p.engine.EnqueueBeginItemAction(ctx, r)
	if err != nil {
		return err
	}
	return p.commitTransfer(ctx, tr)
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
		req.Moves = append(req.Moves, store.ItemMovement{Kind: int16(m.Kind), ID: m.Item.ID, ProtoID: m.Item.ProtoID, Before: m.Item.Qty, Qty: m.Qty, From: from, To: to})
		keys = append(keys, deathItemKey(m.Item.ID))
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
	for _, m := range tr.Moves {
		if m.Qty >= m.Item.Qty {
			continue
		}
		if len(created) == 0 {
			return sim.ErrStaleChange
		}
		key := deathItemKey(created[0])
		if err := p.saver.Track(key, 0); err != nil {
			return err
		}
		id := int64(m.To.Owner)
		after[id] = append(after[id], key)
		created = created[1:]
	}
	if len(created) != 0 {
		return sim.ErrStaleChange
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
	return nil
}

func (p *Players) commitTransfer(ctx context.Context, tr sim.Transfer) error {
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
	if (outcome == sim.ChangeUncertain || finishErr != nil) && p.TransferFailed != nil {
		p.TransferFailed(tr, err)
	}
	return err
}

// SubmitTransfer admits a server-initiated transfer without blocking the
// owner. A false result leaves rollback to the submitting owner turn.
func (p *Players) SubmitTransfer(tr sim.Transfer) bool {
	if !p.available() {
		return false
	}
	select {
	case p.permits <- struct{}{}:
	default:
		return false
	}
	p.automaticTransfers.Add(1)
	go func() {
		defer p.automaticTransfers.Done()
		defer func() { <-p.permits }()
		// commitTransfer delivers every outcome to the owner, including a
		// clean rollback. Only ambiguous failures require a recovery callback.
		_ = p.commitTransfer(context.Background(), tr)
	}()
	return true
}

// WaitTransfers joins automatic deliveries after admission stops and
// before closing the simulation owner.
func (p *Players) WaitTransfers() { p.automaticTransfers.Wait() }
