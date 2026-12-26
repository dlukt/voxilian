package service

import (
	"context"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Worker callbacks run after the owner has classified the result. Target
// one incarnation by entity. A reconnect always allocates a fresh ID.
// Closing the socket lets the normal reaper acquire the account guard.
// Never wait for that guard inside a persistence callback.
func (r *worldRuntime) disconnect(id sim.EntityID) {
	sid, ok := r.presence.Controller(id)
	if !ok {
		return
	}
	s, ok := r.sessions.Get(sid)
	if !ok || s.Conn == nil {
		return
	}
	p, err := r.presence.Snapshot(sid)
	if err == nil && p.EntityID == id && p.CharacterID == s.CharacterID {
		_ = s.Conn.CloseNow()
	}
}

func (r *worldRuntime) changeFailed(t sim.ChangeToken, _ error) {
	r.disconnect(t.EntityID)
}

func (r *worldRuntime) transferFailed(tr sim.Transfer, _ error) {
	for _, v := range tr.Players {
		r.disconnect(v.Entity.ID)
	}
}

func (r *worldRuntime) checkpointFailed(id sim.EntityID, _ error) { r.disconnect(id) }

// An unresolved attempt cannot be saved from memory. Stop serving the
// world if its fence cannot be established. This also covers a worker
// losing access to the owner during shutdown.
func (r *worldRuntime) recovery(id sim.EntityID, err error) {
	if err != nil {
		r.fail("could not isolate unresolved persistence")
		return
	}
	r.disconnect(id)
}

func (r *worldRuntime) deathFailed(ctx context.Context, t sim.DeathAttemptToken, _ error) {
	r.recovery(t.EntityID, r.players.FenceDeath(ctx, t))
}
func (r *worldRuntime) penaltyFailed(ctx context.Context, t sim.DeathPenaltyAttemptToken, _ error) {
	r.recovery(t.EntityID, r.players.FencePenalty(ctx, t))
}
func (r *worldRuntime) portalFailed(ctx context.Context, t sim.PortalAttemptToken, _ error) {
	r.recovery(t.EntityID, r.players.FencePortal(ctx, t))
}

// The ground index is shared. A committed drop that could not be
// published requires reloading the world, even after its owner exits.
func (r *worldRuntime) materializeDeath(ctx context.Context, req store.DeathEntryRequest, corpse int64) error {
	err := r.players.MaterializeDeath(ctx, req, corpse)
	if err != nil {
		r.fail("could not recover committed death placements")
	}
	return err
}
