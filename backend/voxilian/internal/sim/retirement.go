package sim

import (
	"context"
	"errors"
	"math"
)

var ErrStaleRetirement = errors.New("sim: stale player retirement")

// Retirement is a receipt for one detached incarnation. It contains
// no pointer to a live entity and cannot be reused after a rollback.
type Retirement struct {
	Entity    EntityID
	Character CharacterID
	Recovery  bool
	attempt   uint64
}

type retiringPlayer struct {
	receipt Retirement
	player  *entity
}

// A successful lethal hit can still be waiting for the victim's
// transaction. Keep beneficiaries available until award admission.
// This scan runs on retirement only, with no second recipient index.
func (e *Engine) awaitingAward(p *entity) bool {
	if p.lifeState != PlayerLifeAlive {
		return false
	}
	if len(p.killCredits) > 0 {
		return true
	}
	for _, cell := range e.registry.cells {
		for _, victim := range cell.entities {
			if victim.recoveryRequired {
				continue
			}
			if victim.linkAtDeath.source == p.id || victim.hauntOnDeath.killer == p.id {
				return true
			}
			for _, c := range victim.contributors {
				if c.id == p.id {
					return true
				}
			}
		}
	}
	return false
}

// BeginRetirement stages the last write and removes the resident from
// all ordinary simulation lookup paths in the same owner turn. Keep
// character identity reserved until the matching persistence result.
func (e *Engine) BeginRetirement(ch CharacterID, id EntityID, sink CheckpointSink) (Retirement, error) {
	r := e.registry
	if active, ok := r.liveEntityForCharacter(ch); !ok || active != id {
		return Retirement{}, ErrEntityNotFound
	}
	if _, held := r.retiring[id]; held || r.staged[id] != nil || r.migrations[id] != nil {
		return Retirement{}, ErrPlayerBusy
	}
	p, err := r.lookup(id)
	if err != nil {
		return Retirement{}, err
	}
	if r.retirementSeq == math.MaxUint64 {
		return Retirement{}, ErrStaleRetirement
	}
	if p.change != nil || !p.recoveryRequired && e.awaitingAward(p) {
		return Retirement{}, ErrPlayerBusy
	}
	if !p.recoveryRequired {
		if err := p.recordCheckpoint(sink); err != nil {
			return Retirement{}, err
		}
	}
	r.retirementSeq++
	ticket := Retirement{Entity: id, Character: ch, Recovery: p.recoveryRequired, attempt: r.retirementSeq}
	r.detachResident(p)
	r.retiring[id] = retiringPlayer{receipt: ticket, player: p}
	return ticket, nil
}

// FinishRetirement restores the very same object, including timer
// anchors and pending input, or routes it through normal owner cleanup.
// No command or tick can run between reattachment and removal.
func (e *Engine) FinishRetirement(ticket Retirement, committed bool) error {
	r := e.registry
	held, ok := r.retiring[ticket.Entity]
	if !ok || held.receipt != ticket {
		return ErrStaleRetirement
	}
	delete(r.retiring, ticket.Entity)
	r.attachResident(held.player)
	if committed {
		return e.RemoveEntity(ticket.Entity)
	}
	return nil
}

type beginRetirement struct {
	character CharacterID
	id        EntityID
	sink      CheckpointSink
}

func (r beginRetirement) apply(e *Engine) (Retirement, error) {
	return e.BeginRetirement(r.character, r.id, r.sink)
}
func (e *Engine) EnqueueBeginRetirement(ctx context.Context, ch CharacterID, id EntityID, sink CheckpointSink) (Retirement, error) {
	return submitOwner(ctx, e, beginRetirement{ch, id, sink})
}

type finishRetirement struct {
	ticket    Retirement
	committed bool
}

func (r finishRetirement) apply(e *Engine) (struct{}, error) {
	return struct{}{}, e.FinishRetirement(r.ticket, r.committed)
}
func (e *Engine) EnqueueFinishRetirement(ctx context.Context, ticket Retirement, committed bool) error {
	_, err := submitOwner(ctx, e, finishRetirement{ticket, committed})
	return err
}
