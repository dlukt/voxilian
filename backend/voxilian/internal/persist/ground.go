package persist

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

func groundPosition(p store.GroundPosition) world.Vec3 {
	return world.Vec3{X: float64(p.X) / 1000, Y: float64(p.Y) / 1000, Z: float64(p.Z) / 1000}
}
func groundObjects(g store.GroundSnapshot) []sim.GroundObject {
	objects := make([]sim.GroundObject, 0, len(g.Items)+len(g.Corpses)+len(g.Mobs))
	for _, i := range g.Items {
		o := sim.GroundObject{Contents: mapContents(i.Contents), Kind: sim.KindGroundItem, ID: i.ID, Revision: i.Revision, Position: groundPosition(i.Position), Victim: sim.CharacterID(i.VictimID),
			Item: sim.PlayerInventoryItemState{ID: i.ID, ProtoID: i.ProtoID, Qty: i.Qty, Hits: i.Hits, Enchants: i.Enchants}}
		if !i.ProtectedUntil.IsZero() {
			o.ProtectedUntil = i.ProtectedUntil.Unix()
		}
		objects = append(objects, o)
	}
	for _, c := range g.Corpses {
		objects = append(objects, sim.GroundObject{Kind: sim.KindCorpse, WasGood: c.WasGood, ID: c.ID, Position: groundPosition(c.Position), Victim: sim.CharacterID(c.VictimID), ExpiresAt: c.ExpiresAt.Unix()})
	}
	for _, c := range g.Mobs {
		objects = append(objects, sim.GroundObject{Kind: sim.KindMobCorpse, Mob: uint16(c.MobID), ID: c.ID, Position: groundPosition(c.Position), ExpiresAt: c.ExpiresAt.Unix()})
	}
	return objects
}

// LoadGround is a startup-only operation before Engine.Run. Every
// installed item participates in the same revision registry as players.
func (p *Players) LoadGround(ctx context.Context, now time.Time) error {
	g, err := p.store.LoadGround(ctx, nil, now)
	if err != nil {
		return err
	}
	var keys []sim.AggregateKey
	defer func() {
		if err != nil {
			for _, k := range keys {
				_ = p.saver.Untrack(k)
			}
		}
	}()
	for _, i := range g.Items {
		key := deathItemKey(i.ID)
		if err = p.saver.Track(key, i.Revision); err != nil {
			return err
		}
		keys = append(keys, key)
		for _, c := range i.Contents {
			child := deathItemKey(c.Item.ID)
			if err = p.saver.Track(child, c.Item.Revision); err != nil {
				return err
			}
			keys = append(keys, child)
		}
	}
	err = p.engine.InstallGround(groundObjects(g))
	return err
}

func retryOwner(ctx context.Context, op func() error) error {
	for {
		err := op()
		if !errors.Is(err, sim.ErrSimIngressFull) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
}

// The store query already restricts rows to the captured position.
// Creation uses the database clock and is not an identity. A recovered
// direct-home death has no pending row, so only its deterministic expiry
// and victim are available. Fail closed if there are multiple matches.
func committedCorpses(req store.DeathEntryRequest, id int64, rows []store.GroundCorpse) ([]store.GroundCorpse, error) {
	if id == 0 && !req.NewbieHomeRespawn {
		return nil, nil
	}
	expires := time.Unix(req.DeathTimeSeconds, 0).Add(req.CorpseLifetime).Truncate(time.Microsecond)
	var found []store.GroundCorpse
	for _, c := range rows {
		if c.VictimID != req.Character.ID || !c.ExpiresAt.Equal(expires) || id != 0 && c.ID != id {
			continue
		}
		found = append(found, c)
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("persist: expected one committed corpse for character %d, got %d", req.Character.ID, len(found))
	}
	return found, nil
}

// MaterializeDeath runs on the fixed worker after commit. Project only
// this death's placements, never replay older items at the same position.
func (p *Players) MaterializeDeath(ctx context.Context, req store.DeathEntryRequest, corpseID int64) error {
	pos := store.GroundPosition{X: req.DeathPosX, Y: req.DeathPosY, Z: req.DeathPosZ}
	g, err := p.store.LoadGround(ctx, &pos, time.Unix(req.DeathTimeSeconds, 0))
	if err != nil {
		return err
	}
	id := req.Character.ID
	dropped := make(map[int64]bool, len(req.Items))
	for _, v := range req.Items {
		dropped[v.Snapshot.ID] = true
	}
	g.Mobs = nil
	g.Items = slices.DeleteFunc(g.Items, func(i store.GroundItem) bool { return !dropped[i.ID] })
	g.Corpses, err = committedCorpses(req, corpseID, g.Corpses)
	if err != nil {
		return err
	}
	if len(g.Items) != len(dropped) {
		return fmt.Errorf("persist: missing committed death placements for character %d", id)
	}
	for _, item := range g.Items {
		for _, c := range item.Contents {
			dropped[c.Item.ID] = true
		}
	}
	// Retain dropped keys in the Saver, but no longer retire them at
	// character logout. No owner can take them before publication.
	p.mu.Lock()
	if roots, ok := p.roots[id]; ok {
		p.roots[id] = slices.DeleteFunc(slices.Clone(roots), func(k sim.AggregateKey) bool { return k.Kind == sim.AggregateItem && dropped[k.ID] })
	}
	p.mu.Unlock()
	objects := groundObjects(g)
	return retryOwner(ctx, func() error { return p.engine.EnqueueGround(ctx, objects) })
}

func (p *Players) FenceDeath(ctx context.Context, token sim.DeathAttemptToken) error {
	return retryOwner(ctx, func() error { return p.engine.EnqueueFailedDeath(ctx, token) })
}
