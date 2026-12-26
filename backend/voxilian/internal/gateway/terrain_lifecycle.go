package gateway

import (
	"context"
	"errors"

	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/world"
)

// One sender lives from the successful baseline through exit. Admission
// shares the fanout close gate, so no worker can be added after Wait.
func (r *FanoutRuntime) startTerrain(sid session.ID, s *TerrainStream, b terrainBudget) error {
	if s.source.Info().Mode != world.ModeClassic {
		return nil
	}
	p, err := r.producerFor(sid)
	if err != nil {
		return err
	}
	r.adm.RLock()
	defer r.adm.RUnlock()
	if r.admClosed {
		return ErrFanoutClosed
	}
	r.terrainMu.Lock()
	defer r.terrainMu.Unlock()
	if r.terrain[sid] != nil {
		return errors.New("gateway: duplicate session terrain sender")
	}
	worker := newTerrainSender(s, sid, p, b)
	worker.done = make(chan struct{})
	r.terrain[sid] = worker
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		if err := worker.run(); err != nil {
			r.failRecipient(sid, "terrain", err)
		}
		r.terrainMu.Lock()
		delete(r.terrain, sid)
		close(worker.done)
		r.terrainMu.Unlock()
	}()
	return nil
}

func (r *FanoutRuntime) terrainFor(sid session.ID) *terrainSender {
	r.terrainMu.Lock()
	defer r.terrainMu.Unlock()
	return r.terrain[sid]
}

// Never wait for an in-flight write on the pump or sim owner. The
// account lifecycle caller joins before it can enter another epoch.
func (r *FanoutRuntime) stopTerrain(sid session.ID, join bool) {
	if s := r.terrainFor(sid); s != nil {
		s.cancel()
		if join {
			<-s.done
		}
	}
}
func (r *FanoutRuntime) stopAllTerrain() {
	r.terrainMu.Lock()
	defer r.terrainMu.Unlock()
	for _, s := range r.terrain {
		s.cancel()
	}
}

func (r *FanoutRuntime) refreshTerrain(sid session.ID, d SubscriptionDelta) {
	if s := r.terrainFor(sid); s != nil {
		if err := s.replace(d); err != nil && !errors.Is(err, context.Canceled) {
			r.failRecipient(sid, "terrain coverage", err)
		}
	}
}
