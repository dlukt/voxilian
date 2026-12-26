package sim

import "context"

type checkpointFence struct {
	character CharacterID
	entity    EntityID
}

// A late stale write for an older incarnation must never close its
// replacement. Also fence a matching resident temporarily detached for
// retirement, so a failed exit cannot restore it to writable gameplay.
func (r checkpointFence) apply(e *Engine) (bool, error) {
	id, ok := e.registry.liveEntityForCharacter(r.character)
	if !ok || id != r.entity {
		return false, nil
	}
	p, err := e.registry.lookup(id)
	if v, ok := e.registry.retiring[id]; ok {
		p, err = v.player, nil
	}
	if m := e.registry.migrations[id]; m != nil {
		p, err = m.entity, nil
	}
	if err != nil {
		return false, err
	}
	if p.recoveryRequired {
		return false, nil
	}
	p.recoveryRequired = true
	return true, nil
}

func (e *Engine) EnqueueFenceCheckpoint(ctx context.Context, ch CharacterID, id EntityID) (bool, error) {
	return submitOwner(ctx, e, checkpointFence{ch, id})
}
