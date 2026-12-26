package sim

import (
	"context"
	"slices"
)

// CharacterCheckpoint is a complete character root and its abilities.
// Items and banks have independent critical writes and revisions.
type CharacterCheckpoint struct {
	Entity         EntitySnapshot
	Vitals         PlayerVitals
	Flags, Karma   int32
	Advancement    []byte
	Spells, Skills []PlayerAbilityState
}

// CheckpointSink runs in owner order. It may publish an immutable
// snapshot to the Saver. It must never wait for database or network I/O.
type CheckpointSink func(CharacterCheckpoint) error

func (p *entity) recordCheckpoint(sink CheckpointSink) error {
	if sink == nil || p.durable == nil {
		return ErrInvalidSnapshot
	}
	if err := p.changeError(); err != nil {
		return err
	}
	if p.portalInFlight || p.penaltyAttempt != nil {
		return ErrPlayerBusy
	}
	// The death transaction has already installed the pending placement.
	// A pre-acknowledgement HUD is not a newer gameplay image.
	if p.lifeState == PlayerLifeAwaitingRespawn {
		return nil
	}
	if p.lifeState != PlayerLifeAlive || p.vitals.HP <= 0 {
		return ErrPlayerBusy
	}
	d := p.durable
	return sink(CharacterCheckpoint{
		Entity: p.snapshot(), Vitals: p.status().DurableVitals(),
		Karma: d.Karma, Flags: d.Flags, Advancement: slices.Clone(d.Advancement),
		Spells: slices.Clone(d.Spells), Skills: slices.Clone(d.Skills),
	})
}

// CheckpointPlayer captures and publishes in the same owner turn. A
// provisional entry or already retired player has no live work (ID 0).
// The returned incarnation identifies which player to fence on failure.
func (e *Engine) CheckpointPlayer(character CharacterID, sink CheckpointSink) (EntityID, error) {
	if character <= 0 {
		return 0, ErrInvalidCharacterID
	}
	if sink == nil {
		return 0, ErrInvalidSnapshot
	}
	id, ok := e.registry.liveEntityForCharacter(character)
	if !ok || e.registry.staged[id] != nil {
		return 0, nil
	}
	if _, retiring := e.registry.retiring[id]; retiring || e.registry.migrations[id] != nil {
		return id, ErrPlayerBusy
	}
	p, err := e.registry.lookup(id)
	if err != nil {
		return id, err
	}
	return id, p.recordCheckpoint(sink)
}

type recordCheckpoint struct {
	character CharacterID
	sink      CheckpointSink
}

func (r recordCheckpoint) apply(e *Engine) (EntityID, error) {
	return e.CheckpointPlayer(r.character, r.sink)
}
func (e *Engine) EnqueueCheckpointPlayer(ctx context.Context, character CharacterID, sink CheckpointSink) (EntityID, error) {
	return submitOwner(ctx, e, recordCheckpoint{character, sink})
}
