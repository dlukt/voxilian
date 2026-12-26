package sim

import (
	"context"
	"maps"
	"slices"
)

// Transfer is a detached record of an admitted operation. Database IDs
// for split stacks and spell products are the only missing item identities. The owner keeps
// its own proposal and never installs a worker-provided player image.
type Transfer struct {
	ID      OpID
	At      int64
	Players []PlayerView
	Moves   []ItemMove
}

type TransferReceipt struct {
	ID              OpID
	Created         []int64 // order of instance-creating movements
	GroundRevisions map[int64]int64
}
type pendingTransfer struct {
	activate *pendingCast
	helpers  []ritualHelper
	pulse    *areaSpell
	caster   EntityID
	release  *pendingCast
	trade    *exchange
	plan     itemPlan
	routes   []CrossCellOp
}

func cloneView(v PlayerView) PlayerView {
	v.Contents = cloneContents(v.Contents)
	v.Durable = freezePlayerDurableState(v.Durable)
	v.Suppressed = slices.Clone(v.Suppressed)
	return v
}
func (p itemPlan) freeze(id OpID) Transfer {
	out := Transfer{ID: id, At: p.At, Moves: slices.Clone(p.Moves)}
	for i := range out.Moves {
		it := &out.Moves[i].Item
		it.Enchants = slices.Clone(it.Enchants)
	}
	for _, v := range p.Players {
		out.Players = append(out.Players, cloneView(v))
	}
	return out
}

func (e *Engine) BeginItemAction(r ItemAction) (Transfer, error) {
	if r.Ground != 0 && e.ground.claims[r.Ground] != 0 {
		return Transfer{}, ErrPlayerBusy
	}
	p, err := e.planItemAction(r)
	if err != nil {
		return Transfer{}, err
	}
	return e.holdTransfer(p)
}

func (e *Engine) holdTransfer(p itemPlan) (Transfer, error) {
	if len(p.Players) == 0 || len(p.Players) > 2 || len(p.Moves) == 0 {
		return Transfer{}, ErrActionDenied
	}
	id, err := e.nextOperation()
	if err != nil {
		return Transfer{}, err
	}
	pending := &pendingTransfer{plan: p}
	var participants []*entity
	for _, v := range p.Players {
		ent, err := e.itemParticipant(v.Entity.ID)
		if err != nil {
			return Transfer{}, err
		}
		if ent.characterID != v.Entity.CharacterID || slices.Contains(participants, ent) {
			return Transfer{}, ErrActionDenied
		}
		participants = append(participants, ent)
		pending.routes = append(pending.routes, CrossCellOp{ID: id, Target: ent.id, TargetOwner: OwnerRef{Cell: ent.cell, Generation: ent.generation}})
	}
	for i, root := range p.pickups {
		if e.ground.claims[root] != 0 {
			return Transfer{}, ErrPlayerBusy
		}
		if e.ground.objects[root].Kind != KindGroundItem || slices.Contains(p.pickups[:i], root) {
			return Transfer{}, ErrActionDenied
		}
	}
	for _, root := range p.pickups {
		e.ground.claims[root] = id
	}
	if e.transfers == nil {
		e.transfers = make(map[OpID]*pendingTransfer)
	}
	e.transfers[id] = pending
	for _, ent := range participants {
		ent.change = &heldChange{transfer: id}
	}
	return p.freeze(id), nil
}

func (p *itemPlan) acceptCreated(ids []int64) bool {
	for _, m := range p.Moves {
		if !m.CreatesInstance() {
			continue
		}
		if len(ids) == 0 || ids[0] <= 0 || slices.ContainsFunc(p.Moves, func(move ItemMove) bool { return move.Item.ID == ids[0] }) {
			return false
		}
		found := false
		for i := range p.Players {
			v := &p.Players[i]
			if _, _, exists := v.owned(ids[0]); exists {
				return false
			}
			if v.Entity.CharacterID == m.To.Owner {
				it := m.Item
				it.ID, it.Qty = ids[0], m.Qty
				v.addPack(parcel{item: it})
				found = true
			}
		}
		if !found {
			return false
		}
		ids = ids[1:]
	}
	return len(ids) == 0
}

func (e *Engine) applyTransfer(t *pendingTransfer, r TransferReceipt) error {
	p := &t.plan
	if !p.acceptCreated(r.Created) {
		return ErrStaleChange
	}
	for i, op := range t.routes {
		ent, err := e.registry.lookup(op.Target)
		if err != nil || ent.change == nil || ent.change.transfer != op.ID || ent.cell != op.TargetOwner.Cell ||
			ent.generation != op.TargetOwner.Generation || ent.recentOps.contains(op.ID) {
			return ErrStaleChange
		}
		if p.Players[i].Status.Vitals.Validate() != nil {
			return ErrStaleChange
		}
		if err := ValidateInventory(p.Players[i].Durable.Items, p.Players[i].Contents); err != nil {
			return err
		}
	}
	if len(p.drops) != len(r.GroundRevisions) {
		return ErrStaleChange
	}
	for i := range p.drops {
		revision := r.GroundRevisions[p.drops[i].ID]
		if revision <= 0 {
			return ErrStaleChange
		}
		p.drops[i].Revision = revision
	}
	for _, root := range p.pickups {
		if e.ground.claims[root] != r.ID || e.ground.objects[root].Kind != KindGroundItem {
			return ErrStaleChange
		}
	}
	if len(p.drops) > 0 {
		if err := e.InstallGround(p.drops); err != nil {
			return err
		}
	}
	for _, root := range p.pickups {
		e.removeGround(root)
	}
	// Route preconditions were checked for both participants. Handoffs
	// cannot run during this synchronous owner turn.
	for i, op := range t.routes {
		disp, err := e.deliverCrossCellOp(op, func(ent *entity) error {
			v := &p.Players[i]
			ent.durable = &v.Durable
			ent.contents = v.Contents
			if p.Moves[0].Kind >= ConjureItem && ent.vitals != v.Status.Vitals {
				before := ent.vitals
				e.commitRuntimeVitals(ent, v.Status.Vitals, "item spell")
				if ent.vitals.Mana != before.Mana || ent.vitals.MaxMana != before.MaxMana {
					e.reconcileMana(ent, e.CurrentTick())
				}
				if ent.vitals.HP != before.HP || ent.vitals.MaxHP != before.MaxHP {
					e.reconcileHealth(ent, e.CurrentTick())
				}
			}
			ent.potionWarning = 0
			ent.actedSinceEntry = true
			return nil
		})
		if err != nil || disp != CrossCellApplied {
			return ErrStaleChange
		}
	}
	return nil
}

// FinishTransfer releases all holds together. An incomplete receipt
// after commit is an uncertain outcome and fences every participant.
func (e *Engine) FinishTransfer(r TransferReceipt, outcome ChangeOutcome) error {
	t := e.transfers[r.ID]
	if t == nil || outcome < ChangeAborted || outcome > ChangeUncertain {
		return ErrStaleChange
	}
	if outcome == ChangeCommitted && e.applyTransfer(t, r) != nil {
		outcome = ChangeUncertain
	}
	delete(e.transfers, r.ID)
	if t.pulse != nil && outcome != ChangeCommitted {
		e.endArea(t.pulse)
	}
	for _, id := range t.plan.pickups {
		delete(e.ground.claims, id)
		if outcome == ChangeUncertain {
			e.removeGround(id)
		}
	}
	for _, op := range t.routes {
		if ent, err := e.registry.lookup(op.Target); err == nil && ent.change != nil && ent.change.transfer == r.ID {
			ent.change = nil
			if outcome == ChangeUncertain {
				ent.recoveryRequired = true
			}
		}
	}
	if outcome == ChangeUncertain {
		return ErrPlayerRecoveryRequired
	}
	for _, op := range t.routes {
		if ent, err := e.registry.lookup(op.Target); err == nil {
			e.validateTrade(ent.id)
			if outcome == ChangeCommitted {
				e.refreshPerception(ent)
				if e.refresh != nil {
					e.refresh(ent.view())
				}
			}
			if outcome == ChangeCommitted && t.activate != nil {
				e.startPaidCast(ent, t.activate)
			}
			if t.release != nil && ent.id == t.caster {
				e.finishRelease(ent, t.release, outcome == ChangeCommitted)
			}
			e.applyCredits(ent)
		}
	}
	for _, h := range t.helpers {
		if p, err := e.registry.lookup(h.id); err == nil && !p.recoveryRequired {
			e.finishRelease(p, &pendingCast{spell: t.release.spell, power: h.power}, outcome == ChangeCommitted)
		}
	}
	if t.trade != nil {
		stage := TradeCanceled
		if outcome == ChangeCommitted {
			stage = TradeCompleted
		}
		e.publishTrade(t.trade, stage)
	}
	return nil
}

func (r ItemAction) apply(e *Engine) (Transfer, error) { return e.BeginItemAction(r) }
func (e *Engine) EnqueueBeginItemAction(ctx context.Context, r ItemAction) (Transfer, error) {
	return submitOwner(ctx, e, r)
}

type finishTransfer struct {
	receipt TransferReceipt
	outcome ChangeOutcome
}

func (r finishTransfer) apply(e *Engine) (struct{}, error) {
	return struct{}{}, e.FinishTransfer(r.receipt, r.outcome)
}
func (e *Engine) EnqueueFinishTransfer(ctx context.Context, r TransferReceipt, outcome ChangeOutcome) error {
	r.Created = slices.Clone(r.Created)
	r.GroundRevisions = maps.Clone(r.GroundRevisions)
	_, err := submitOwner(ctx, e, finishTransfer{r, outcome})
	return err
}
