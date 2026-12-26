package sim

import (
	"context"
	"math"
)

type BankAccount struct {
	Owner   CharacterID
	System  string
	Balance int64
}

// Settlement is a detached, uncommitted proposal. Issuance is absent
// from After until the database assigns an identity to the new stack.
type Settlement struct {
	At      int64
	Change  PlayerChange
	Quote   Quote
	Balance int64
}

func (e *Engine) BeginSettlement(q Quote, b BankAccount) (Settlement, error) {
	live, err := e.Quote(q.Input)
	if err != nil {
		return Settlement{}, err
	}
	if live != q {
		return Settlement{}, ErrActionDenied
	}
	switch q.Input.Kind {
	case BankDeposit, BankWithdraw:
		if b.Owner != q.Owner || b.System != q.Scope || b.Balance < 0 {
			return Settlement{}, ErrActionDenied
		}
		if q.Input.Kind == BankDeposit {
			if b.Balance > math.MaxInt64-q.Cost {
				return Settlement{}, ErrActionDenied
			}
			b.Balance += q.Cost
		} else {
			if b.Balance < int64(q.Qty) {
				return Settlement{}, ErrActionDenied
			}
			b.Balance -= int64(q.Qty)
		}
	case Purchase:
		if b != (BankAccount{}) {
			return Settlement{}, ErrActionDenied
		}
	default:
		return Settlement{}, ErrActionDenied
	}
	ent, err := e.itemParticipant(q.Input.Actor)
	if err != nil {
		return Settlement{}, err
	}
	after := ent.view()
	d, err := q.Payment(after)
	if err != nil {
		return Settlement{}, err
	}
	applyDebits(&after.Durable, d)
	if q.issues() && inventorySpace(after) < 1 {
		return Settlement{}, ErrActionDenied
	}
	return e.holdSettlement(ent, after, d, q, b.Balance)
}

func (e *Engine) holdSettlement(ent *entity, after PlayerView, d []StackDebit, q Quote, balance int64) (Settlement, error) {
	change, err := ent.holdChange(after, ent.stomachAnchorTick, d)
	if err != nil {
		return Settlement{}, err
	}
	ent.change.service = &q
	var now int64
	if e.deathRuntime.NowSeconds != nil {
		now = e.deathRuntime.NowSeconds()
	}
	return Settlement{Change: change, Quote: q, Balance: balance, At: now}, nil
}

func (q Quote) issues() bool { return q.Input.Kind == Purchase || q.Input.Kind == BankWithdraw }

// FinishSettlement correlates the committed receipt with the private
// quote. A missing or reused identity after COMMIT needs a full reload.
func (e *Engine) FinishSettlement(t ChangeToken, issued int64, outcome ChangeOutcome) (PlayerView, error) {
	p, err := e.resolvePlayerAnyLife(t.EntityID)
	if err != nil {
		return PlayerView{}, err
	}
	h := p.change
	if h == nil || h.token != t || h.service == nil || outcome < ChangeAborted || outcome > ChangeUncertain {
		return PlayerView{}, ErrStaleChange
	}
	q := *h.service
	if outcome == ChangeCommitted {
		if q.issues() {
			live := p.view()
			if _, _, exists := live.owned(issued); exists || issued <= 0 {
				outcome = ChangeUncertain
			} else {
				h.after.addPack(parcel{item: PlayerInventoryItemState{ID: issued, ProtoID: q.Proto, Hits: q.Hits, Qty: q.Qty, Enchants: []byte("{}")}})
			}
		} else if issued != 0 {
			outcome = ChangeUncertain
		}
	}
	h.service = nil
	v, err := e.FinishPlayerChange(t, outcome)
	if err == nil && outcome == ChangeCommitted && e.refresh != nil {
		e.refresh(p.view())
	}
	return v, err
}

type beginSettlement struct {
	quote Quote
	bank  BankAccount
}

func (r beginSettlement) apply(e *Engine) (Settlement, error) {
	return e.BeginSettlement(r.quote, r.bank)
}
func (e *Engine) EnqueueBeginSettlement(ctx context.Context, q Quote, b BankAccount) (Settlement, error) {
	return submitOwner(ctx, e, beginSettlement{q, b})
}

type finishSettlement struct {
	token   ChangeToken
	issued  int64
	outcome ChangeOutcome
}

func (r finishSettlement) apply(e *Engine) (PlayerView, error) {
	return e.FinishSettlement(r.token, r.issued, r.outcome)
}
func (e *Engine) EnqueueFinishSettlement(ctx context.Context, t ChangeToken, issued int64, outcome ChangeOutcome) (PlayerView, error) {
	return submitOwner(ctx, e, finishSettlement{t, issued, outcome})
}
