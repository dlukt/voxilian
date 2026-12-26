package persist

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func serviceOrder(q sim.Quote) store.ServiceOrder {
	o := store.ServiceOrder{Kind: int16(q.Input.Kind), CharacterID: int64(q.Owner), ItemID: q.Input.Item, ServiceID: int32(q.Service), Version: q.Version, Scope: q.Scope, Coins: q.Coins, Proto: q.Proto, ProductVersion: q.ProductVersion, Hits: q.Hits, Qty: q.Qty, Listing: q.Input.Listing, Cost: q.Cost}
	if q.Input.Kind == sim.Purchase {
		o.Lots = q.Input.Qty
	}
	return o
}

// Bound service I/O before the initial read. Serialize per player so a
// second command cannot prepare against a balance in the middle of a write.
func (p *Players) reserveService(id sim.EntityID) (func(), error) {
	if !p.available() {
		return nil, sim.ErrPersistenceUnavailable
	}
	select {
	case p.permits <- struct{}{}:
	default:
		return nil, sim.ErrPlayerBusy
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.servicing[id] {
		<-p.permits
		return nil, sim.ErrPlayerBusy
	}
	p.servicing[id] = true
	return func() { p.mu.Lock(); delete(p.servicing, id); p.mu.Unlock(); <-p.permits }, nil
}

func (p *Players) Bank(ctx context.Context, r sim.ServiceRequest) (int64, error) {
	switch r.Kind {
	case sim.BankDeposit, sim.BankWithdraw, sim.BankBalance:
		return p.cash(ctx, r)
	}
	return 0, sim.ErrActionDenied
}

func (p *Players) cash(ctx context.Context, r sim.ServiceRequest) (int64, error) {
	release, err := p.reserveService(r.Actor)
	if err != nil {
		return 0, err
	}
	defer release()
	q, err := p.engine.EnqueueQuote(ctx, r)
	if err != nil {
		return 0, err
	}
	var account sim.BankAccount
	var b store.BankSnapshot
	if r.Kind != sim.Purchase {
		b, err = p.store.OpenBank(ctx, serviceOrder(q))
		if errors.Is(err, store.ErrInvalidService) {
			return 0, sim.ErrActionDenied
		}
		if err != nil {
			return 0, err
		}
		if r.Kind == sim.BankBalance {
			again, err := p.engine.EnqueueQuote(ctx, r)
			if err != nil {
				return 0, err
			}
			if q != again {
				return 0, sim.ErrActionDenied
			}
			return b.Balance, nil
		}
		account = sim.BankAccount{Owner: sim.CharacterID(b.CharacterID), System: b.System, Balance: b.Balance}
	}
	proposal, err := p.engine.EnqueueBeginSettlement(ctx, q, account)
	if err != nil {
		return 0, err
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	issued, err := p.writeCash(work, proposal, b)
	if err = p.finishService(proposal, issued, err); err != nil {
		return 0, err
	}
	return proposal.Balance, nil
}

func (p *Players) trackKey(id int64, key sim.AggregateKey, revision int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.retiring[id] || len(p.roots[id]) == 0 {
		return sim.ErrStaleChange
	}
	if err := p.saver.Track(key, revision); err != nil {
		return err
	}
	p.roots[id] = append(p.roots[id], key)
	return nil
}

func (p *Players) retireKey(id int64, key sim.AggregateKey) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	keys := p.roots[id]
	i := slices.Index(keys, key)
	if i < 0 || p.retiring[id] {
		return sim.ErrStaleChange
	}
	if err := p.saver.Untrack(key); err != nil {
		return err
	}
	p.roots[id] = slices.Delete(keys, i, i+1)
	return nil
}

func (p *Players) writeCash(ctx context.Context, s sim.Settlement, b store.BankSnapshot) (int64, error) {
	id := int64(s.Quote.Owner)
	var extra []sim.AggregateKey
	if b.CharacterID != 0 {
		key := sim.AggregateKey{Kind: sim.AggregateBank, ID: id, Scope: b.System}
		if err := p.trackKey(id, key, b.ExpectedRevision); err != nil {
			return 0, err
		}
		extra = append(extra, key)
	}
	issued, err := p.writeService(ctx, s, extra, func(r store.SettlementRequest, rev map[sim.AggregateKey]int64) (int64, error) {
		if len(extra) != 0 && b.ExpectedRevision != rev[extra[0]] {
			return 0, sim.ErrStaleChange
		}
		r.Bank = b
		return p.store.CommitSettlement(ctx, r)
	})
	// A blocked bank stays registered for Release to rehydrate it.
	if len(extra) != 0 && !errors.Is(err, sim.ErrSaverReconcileRequired) {
		if drop := p.retireKey(id, extra[0]); drop != nil {
			return 0, errors.Join(err, drop, sim.ErrPlayerRecoveryRequired)
		}
	}
	if err == nil && issued != 0 {
		if track := p.trackKey(id, deathItemKey(issued), 0); track != nil {
			return 0, errors.Join(track, sim.ErrPlayerRecoveryRequired)
		}
	}
	return issued, err
}

type serviceCommit func(store.SettlementRequest, map[sim.AggregateKey]int64) (int64, error)

func (p *Players) writeService(ctx context.Context, s sim.Settlement, extra []sim.AggregateKey, commit serviceCommit) (int64, error) {
	snap, err := characterImage(s.Change.After)
	if err != nil {
		return 0, err
	}
	keys := []sim.AggregateKey{deathCharacterKey(snap.ID)}
	for _, d := range s.Change.Debits {
		keys = append(keys, deathItemKey(d.ItemID))
	}
	keys = append(keys, extra...)
	var issued int64
	_, err = p.saver.WriteCriticalSet(ctx, keys, func(ctx context.Context, expected []sim.AggregateRevision) ([]sim.AggregateRevision, error) {
		rev := make(map[sim.AggregateKey]int64, len(expected))
		for _, v := range expected {
			rev[v.Key] = v.Revision
		}
		snap.ExpectedRevision = rev[keys[0]]
		req := store.SettlementRequest{Character: snap, Order: serviceOrder(s.Quote), At: s.At, Balance: s.Balance}
		for _, d := range s.Change.Debits {
			req.Debits = append(req.Debits, store.ItemDebit{ID: d.ItemID, ExpectedRevision: rev[deathItemKey(d.ItemID)], ProtoID: d.ProtoID, Before: d.Before, Amount: d.Amount})
		}
		id, err := commit(req, rev)
		if err != nil {
			return nil, mapStale("service", err)
		}
		issued = id
		for i := range expected {
			expected[i].Revision++
		}
		return expected, nil
	})
	if (errors.Is(err, store.ErrProtectedItem) || errors.Is(err, store.ErrVaultFull) || errors.Is(err, store.ErrInvalidService)) && p.reconcileService(ctx, keys) {
		return 0, sim.ErrActionDenied
	}
	return issued, err
}

func (p *Players) finishService(s sim.Settlement, issued int64, err error) error {
	outcome := sim.ChangeCommitted
	if err != nil {
		outcome = sim.ChangeAborted
		if errors.Is(err, sim.ErrPlayerRecoveryRequired) || errors.Is(err, sim.ErrSaverReconcileRequired) || errors.Is(err, sim.ErrAggregateNotTracked) {
			outcome = sim.ChangeUncertain
		}
	} else if err = p.retireConsumed(s.Change); err != nil {
		outcome = sim.ChangeUncertain
	}
	delivery := context.Background()
	finish := retryOwner(delivery, func() error {
		_, err := p.engine.EnqueueFinishSettlement(delivery, s.Change.Token, issued, outcome)
		return err
	})
	err = errors.Join(err, finish)
	p.observed("change", err)
	if (outcome == sim.ChangeUncertain || finish != nil) && p.Failed != nil {
		p.Failed(s.Change.Token, err)
	}
	return err
}

// Known pre-commit denials still block the Saver set. Lift that block
// only after checking every participant against its materialized root.
func (p *Players) reconcileService(ctx context.Context, keys []sim.AggregateKey) bool {
	versions := make(map[sim.AggregateKey]int64, len(keys))
	for _, key := range keys {
		state, err := p.saver.Inspect(key)
		if err != nil || !state.Blocked || state.InFlight || state.Dirty {
			return false
		}
		var v int64
		switch key.Kind {
		case sim.AggregateBank:
			b, e := p.store.LoadBankBalance(ctx, key.ID, key.Scope)
			v, err = b.ExpectedRevision, e
		case sim.AggregateItem:
			v, err = p.store.LoadItemRevision(ctx, key.ID)
		default:
			c, e := p.store.LoadPlayerBootstrapRecovery(ctx, key.ID)
			v, err = c.ExpectedRevision, e
		}
		if err != nil || v != state.KnownRevision {
			return false
		}
		versions[key] = v
	}
	for _, key := range keys {
		if p.saver.ResolveReconciled(ctx, key, versions[key]) != nil {
			return false
		}
	}
	return true
}
