package persist

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// MobWorker admits a fixed maximum of operations including all I/O,
// retry waits, Saver enrollment and delivery. A fatal error must fence
// serving until startup recovery reloads the durable world.
type MobWorker struct {
	observe  func(string, bool)
	saver    *sim.Saver
	commit   func(context.Context, store.MobKill) (store.GroundSnapshot, error)
	complete func(context.Context, sim.MobDefeatToken, []sim.GroundObject) error
	failed   func(sim.MobDefeatToken, error)
	slots    chan struct{}
	work     workSet
}

func NewMobWorker(p *Players, capacity int, failed func(sim.MobDefeatToken, error)) (*MobWorker, error) {
	if p == nil || capacity < 1 || failed == nil {
		return nil, errors.New("persist: invalid mob worker configuration")
	}
	return &MobWorker{observe: p.Observe, saver: p.saver, commit: p.store.CommitMobKill, complete: p.engine.EnqueueMobDefeat, failed: failed, slots: make(chan struct{}, capacity)}, nil
}
func (w *MobWorker) Reserve() (sim.MobPermit, bool) {
	select {
	case w.slots <- struct{}{}:
	default:
		return sim.MobPermit{}, false
	}
	if !w.work.begin() {
		<-w.slots
		return sim.MobPermit{}, false
	}
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	var submitted atomic.Bool
	return sim.MobPermit{Operation: id, Submit: func(d sim.MobDefeat) {
		if !submitted.CompareAndSwap(false, true) {
			return
		}
		d.Drops = slices.Clone(d.Drops)
		go func() {
			defer w.work.finish()
			defer func() { <-w.slots }()
			err := store.ErrMobConflict
			if d.Token.Operation == id {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				err = w.run(ctx, d)
				cancel()
			}
			if err != nil {
				w.failed(d.Token, err)
			}
			if w.observe != nil {
				w.observe("mob_kill", err == nil)
			}
		}()
	}}, true
}

// Drain closes admission before joining, while the owner still runs.
func (w *MobWorker) Drain() { _ = w.DrainContext(context.Background()) }

// DrainContext never cancels a submitted kill or reopens admission.
func (w *MobWorker) DrainContext(ctx context.Context) error { return w.work.drain(ctx) }

func (w *MobWorker) run(ctx context.Context, d sim.MobDefeat) error {
	x, y, z, err := storePosition(d.Position.X, d.Position.Y, d.Position.Z)
	if err != nil {
		return err
	}
	req := store.MobKill{Operation: d.Token.Operation, KillerID: int64(d.Killer), MobID: int32(d.Mob), At: d.At, Position: store.GroundPosition{X: x, Y: y, Z: z}}
	for _, drop := range d.Drops {
		req.Drops = append(req.Drops, store.MobLoot(drop))
	}
	// The same operation ID is safe even if a commit response was lost.
	var g store.GroundSnapshot
	for backoff := 10 * time.Millisecond; ; backoff = min(2*backoff, time.Second) {
		g, err = w.commit(ctx, req)
		if err == nil {
			break
		}
		if errors.Is(err, store.ErrInvalidMobKill) || errors.Is(err, store.ErrMobConflict) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(backoff):
		}
	}
	if len(g.Items) != len(req.Drops) || len(g.Mobs) != 1 {
		return errors.New("persist: mob receipt missing original roots")
	}
	var enrolled []sim.AggregateKey
	defer func() {
		if err != nil {
			for _, k := range enrolled {
				_ = w.saver.Untrack(k)
			}
		}
	}()
	for _, item := range g.Items {
		key := deathItemKey(item.ID)
		if err = w.saver.Track(key, item.Revision); err != nil {
			return err
		}
		enrolled = append(enrolled, key)
	}
	objects := groundObjects(g)
	err = retryOwner(ctx, func() error { return w.complete(ctx, d.Token, objects) })
	return err
}
