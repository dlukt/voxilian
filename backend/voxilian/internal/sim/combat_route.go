package sim

import "errors"

// One generator is owned by the simulation. The executable supplies a
// configured real clock. A Step-only simulation advances its logical
// clock even when the u32 wire tick wraps.
func (e *Engine) nextOperation() (OpID, error) {
	if e.operations == nil {
		e.operations, _ = NewOpIDGenerator(1, func() int64 { return OpIDEpochUnixMillis + int64(e.elapsedTicks*1000/uint64(e.tickHz)) })
	}
	id, err := e.operations.Next()
	if err != nil {
		return 0, errors.Join(ErrPlayerBusy, err)
	}
	return id, nil
}

func (e *Engine) nextRoute(b *entity) (CrossCellOp, error) {
	id, err := e.nextOperation()
	return CrossCellOp{ID: id, Target: b.id, TargetOwner: OwnerRef{Cell: b.cell, Generation: b.generation}}, err
}

// All values are final. A retry reuses both the original envelope
// identity and this payload, without repeating hit or damage draws.
type damageIntent struct {
	source         EntityID
	amount         int
	spell          uint16
	unlawful, miss bool
	illusion       *timedSpell
}

func (e *Engine) routeDamage(a, b *entity, d damageIntent) (DamageResult, error) {
	d.source = a.id
	if a.cell == b.cell {
		return e.applyDamageIntent(a, b, d)
	}
	route, err := e.nextRoute(b)
	if err != nil {
		return DamageResult{}, err
	}
	return e.deliverDamage(route, d)
}
func (e *Engine) deliverDamage(op CrossCellOp, d damageIntent) (DamageResult, error) {
	var result DamageResult
	_, err := e.deliverCrossCellOp(op, func(b *entity) error {
		a, err := e.registry.lookup(d.source)
		if err != nil {
			return err
		}
		result, err = e.applyDamageIntent(a, b, d)
		return err
	})
	return result, err
}

func (e *Engine) applyDamageIntent(a, b *entity, d damageIntent) (DamageResult, error) {
	if d.miss {
		e.markAggression(a, b)
		if b.mob != nil {
			e.retaliate(b, a)
		} else {
			b.recordFight(a.id, evadedAttack)
		}
		e.combatEffect(EffectMiss, a.id, b, d.spell, 0)
		return DamageResult{}, nil
	}
	var result DamageResult
	var err error
	if b.mob != nil {
		result, err = e.damageMob(a, b, d.amount, d.spell)
	} else {
		result, err = e.damagePlayer(a, b, d.amount, d.spell, d.unlawful)
	}
	if err == nil && result.Applied > 0 {
		e.markAggression(a, b)
	}
	if err == nil && result.Applied > 0 && d.illusion != nil {
		loss := *d.illusion
		loss.amount = result.Applied
		b.illusions = append(b.illusions, loss)
	}
	return result, err
}

func (e *Engine) routeEffect(a, b *entity, apply func(*entity) error) error {
	if a.cell == b.cell {
		return apply(b)
	}
	route, err := e.nextRoute(b)
	if err != nil {
		return err
	}
	_, err = e.deliverCrossCellOp(route, apply)
	return err
}
