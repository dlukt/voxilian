package sim

import "context"

// The caller resolves the holder's private item handle separately
// from the optional gear handle or visible world target. With neither,
// only a self-compatible effect can pass the ordinary targeting rules.
type WandAction struct {
	Actor, Target EntityID
	Item, Gear    int64
}

func (r WandAction) apply(e *Engine) (Transfer, error) { return e.BeginWand(r) }
func (e *Engine) EnqueueBeginWand(ctx context.Context, r WandAction) (Transfer, error) {
	return submitOwner(ctx, e, r)
}

func (e *Engine) BeginWand(r WandAction) (Transfer, error) {
	p, err := e.itemParticipant(r.Actor)
	if err != nil {
		return Transfer{}, err
	}
	if r.Item <= 0 || r.Gear < 0 || r.Gear != 0 && r.Target != 0 {
		return Transfer{}, ErrActionDenied
	}
	if r.Target == 0 {
		r.Target = p.id
	}
	plan := e.spellItems(p, p)
	item := plan.Players[0].direct(r.Item)
	if item == nil || item.ProtoID < 4201 || item.ProtoID > 4215 || item.Qty != 1 || item.Hits < 1 {
		return Transfer{}, ErrActionDenied
	}
	var c *pendingCast
	s, special := specialWand(item.ProtoID)
	if special {
		c, err = e.prepareImplement(p, *item, r, s, &plan.Players[0].Durable)
	} else {
		c, err = e.linkedCast(p, *item, r.Target, r.Gear, false)
	}
	if err != nil {
		return Transfer{}, err
	}
	if c.unlawful {
		plan.Players[0].Durable.Flags |= FlagOutlaw
	}
	if item.Hits == 1 && !special {
		err = plan.expend(0, r.Item, 1)
	} else {
		next := *item
		next.Hits--
		err = plan.modify(0, next)
	}
	if err != nil {
		return Transfer{}, err
	}
	tr, err := e.holdTransfer(plan)
	if err != nil {
		return Transfer{}, err
	}
	e.transfers[tr.ID].activate = c
	return tr, nil
}
