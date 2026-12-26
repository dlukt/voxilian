package sim

import "context"

// PlayerEntry is a detached, private preview for the entry handler.
// Only the public presentation belongs in cell snapshots.
type PlayerEntry struct {
	View       PlayerView
	Appearance Appearance
	Tick       uint32
}

// StagePlayerEntry uses the same validated recovery path as ordinary
// reconnect. Detach within this owner command, before any observer,
// gameplay command or tick can see the new resident. Keep the character
// reserved until activation or RemoveEntity on abort.
func (e *Engine) StagePlayerEntry(boot PlayerRecoveryBootstrap) (PlayerEntry, error) {
	snap, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		return PlayerEntry{}, err
	}
	r := e.registry
	p := r.cells[snap.Cell].entities[snap.ID]
	r.detachResident(p)
	p.healthArmed, p.manaArmed = false, false
	r.staged[p.id] = p
	return PlayerEntry{View: p.view(), Appearance: p.look(e.CurrentTick()), Tick: e.CurrentTick()}, nil
}

// ActivatePlayerEntry is admitted only after the physical ready barrier.
func (e *Engine) ActivatePlayerEntry(id EntityID) error {
	p := e.registry.staged[id]
	if p == nil {
		return ErrEntityNotFound
	}
	delete(e.registry.staged, id)
	e.initPlayerRuntime(p, p.runtimeInputs)
	e.registry.attachResident(p)
	return nil
}

type stageEntry PlayerRecoveryBootstrap

func (r stageEntry) apply(e *Engine) (PlayerEntry, error) {
	return e.StagePlayerEntry(PlayerRecoveryBootstrap(r))
}
func (e *Engine) EnqueueStagePlayerEntry(ctx context.Context, b PlayerRecoveryBootstrap) (PlayerEntry, error) {
	return submitOwner(ctx, e, stageEntry(freezePlayerRecoveryBootstrap(b)))
}

type activateEntry EntityID

func (r activateEntry) apply(e *Engine) (struct{}, error) {
	return struct{}{}, e.ActivatePlayerEntry(EntityID(r))
}
func (e *Engine) EnqueueActivatePlayerEntry(ctx context.Context, id EntityID) error {
	_, err := submitOwner(ctx, e, activateEntry(id))
	return err
}
