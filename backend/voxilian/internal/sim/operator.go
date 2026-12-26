package sim

import (
	"context"

	"github.com/dlukt/voxilian/internal/world"
)

func (e *Engine) operatorDestination(dest world.Vec3) bool {
	w, ok := e.collision.(world.WorldSource)
	if !ok || dest.Y != 0 || w.SolidAt(dest) || w.VolumeFlagsAt(dest)&world.Underworld != 0 {
		return false
	}
	_, portal := w.PortalAt(dest)
	return !portal
}

// OperatorTeleport is owner-only. Resolve by character again on the
// owner to exclude inactive entries and stale connection handles.
func (e *Engine) OperatorTeleport(id CharacterID, dest world.Vec3) error {
	live, ok := e.registry.liveEntityForCharacter(id)
	if !ok {
		return ErrEntityNotFound
	}
	p, err := e.combatPlayer(live)
	if err != nil {
		return err
	}
	if p.pendingDeath != nil || p.portalInFlight || p.penaltyAttempt != nil || p.trance != nil || e.trades[live] != nil {
		return ErrPlayerBusy
	}
	if !e.operatorDestination(dest) || e.collision.VolumeFlagsAt(p.position)&world.Underworld != 0 {
		return ErrActionDenied
	}
	return e.relocate(p, dest)
}

type operatorTeleport struct {
	character CharacterID
	dest      world.Vec3
}

func (r operatorTeleport) apply(e *Engine) (struct{}, error) {
	return struct{}{}, e.OperatorTeleport(r.character, r.dest)
}
func (e *Engine) EnqueueOperatorTeleport(ctx context.Context, id CharacterID, dest world.Vec3) error {
	_, err := submitOwner(ctx, e, operatorTeleport{id, dest})
	return err
}

const operatorSummon = "operator"

// OperatorSpawn is owner-only. An independent, time-limited summon
// shares ordinary AI and visibility but has no permanent spawn slot.
func (e *Engine) OperatorSpawn(proto uint16, dest world.Vec3) (EntityID, error) {
	pop := e.population
	if pop == nil || pop.profiles[proto] == nil || !pop.profiles[proto].Hostile() || !e.operatorDestination(dest) || !e.mobAllowed(dest) {
		return 0, ErrActionDenied
	}
	if len(pop.slots)+pop.temporary >= MaxPopulation {
		return 0, ErrPlayerBusy
	}
	m := *pop.profiles[proto]
	m.Spawns, m.Loot, m.LootTID = nil, nil, ""
	m.Flags |= MobNoAdvancement
	if err := m.Validate(); err != nil {
		return 0, err
	}
	slot := &spawnSlot{profile: &m, disc: SpawnDisc{Center: dest}}
	binding := &summons{kind: operatorSummon, ends: e.elapsedTicks + uint64(300*e.tickHz)}
	p, err := e.activateMob(slot, dest, e.CurrentTick(), binding)
	if err != nil {
		return 0, err
	}
	pop.temporary++
	return p.id, nil
}

type operatorSpawn struct {
	proto uint16
	dest  world.Vec3
}

func (r operatorSpawn) apply(e *Engine) (EntityID, error) { return e.OperatorSpawn(r.proto, r.dest) }
func (e *Engine) EnqueueOperatorSpawn(ctx context.Context, proto uint16, dest world.Vec3) (EntityID, error) {
	return submitOwner(ctx, e, operatorSpawn{proto, dest})
}
