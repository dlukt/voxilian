package persist

import (
	"context"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Only 112 can acquire a hold. Reserve capacity before sending it to
// the owner. In particular, cancellation never waits for a database slot.
func (p *Players) Trade(ctx context.Context, r sim.TradeRequest) error {
	if r.Action != sim.CancelTrade && !p.available() {
		return sim.ErrPersistenceUnavailable
	}
	if r.Action == sim.AcceptTrade {
		select {
		case p.permits <- struct{}{}:
			defer func() { <-p.permits }()
		default:
			return sim.ErrPlayerBusy
		}
	}
	tr, err := p.engine.EnqueueTrade(ctx, r)
	if err != nil || tr.ID == 0 {
		return err
	}
	return p.commitTransfer(ctx, tr, "trade")
}

// A traded child stays in its original parent. It has no new revision
// and is not part of the Saver's set of writes. Both owners are held,
// and PG locks and verifies its revision and placement in the same
// transaction as the root. Reject children with unresolved state.
func (p *Players) witnessContents(tr sim.Transfer, req *store.TransferRequest) error {
	roots := make(map[int64]bool)
	for _, m := range tr.Moves {
		if m.Kind == sim.TradeItem {
			roots[m.Item.ID] = true
		}
	}
	if len(roots) == 0 {
		return nil
	}
	for _, v := range tr.Players {
		for _, c := range v.Contents {
			if !roots[c.RootID] {
				continue
			}
			state, err := p.saver.Inspect(deathItemKey(c.Item.ID))
			if err != nil {
				return err
			}
			if state.Blocked {
				return sim.ErrSaverReconcileRequired
			}
			if state.InFlight || state.Dirty {
				return sim.ErrPlayerBusy
			}
			req.Contents = append(req.Contents, store.ItemWitness{ID: c.Item.ID, RootID: c.RootID, ParentID: c.ParentID, ExpectedRevision: state.KnownRevision})
		}
	}
	return nil
}

// A protection denial precedes the Store's commit. The generic Saver
// still correctly blocks the entire callback set. Confirm unchanged
// materialized ownership and all revisions before releasing either
// participant. Never discard newer dirty images to reconcile a denial.
func (p *Players) reconcileDeniedTrade(ctx context.Context, r store.TransferRequest, keys []sim.AggregateKey) bool {
	if len(r.Moves) == 0 || r.Moves[0].Kind != store.LedgerTrade {
		return false
	}
	versions := map[sim.AggregateKey]int64{}
	owners := map[int64]int64{}
	for _, c := range r.Characters {
		v, err := p.store.LoadPlayerBootstrapRecovery(ctx, c.ID)
		if err != nil {
			return false
		}
		versions[deathCharacterKey(c.ID)] = v.ExpectedRevision
		for _, it := range v.Items {
			versions[deathItemKey(it.ID)] = it.Revision
			owners[it.ID] = c.ID
		}
	}
	for _, m := range r.Moves {
		if owners[m.ID] != m.From.Owner {
			return false
		}
	}
	for _, key := range keys {
		v, ok := versions[key]
		state, err := p.saver.Inspect(key)
		if err != nil || !ok || !state.Blocked || state.Dirty || state.InFlight || v != state.KnownRevision {
			return false
		}
	}
	for _, key := range keys {
		if p.saver.ResolveReconciled(ctx, key, versions[key]) != nil {
			return false
		}
	}
	return true
}
