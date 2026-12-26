package persist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Players owns the lifetime of Saver registrations for admitted players.
// Gateway callers perform I/O outside the owner. The existing per-account
// lifecycle guard serializes load/release for one character. No registry
// lock is held during I/O or owner admission.
type Players struct {
	// Observe receives a terminal result off the owner and outside locks.
	// Install observers and recovery hooks before admitting players.
	Observe   func(operation string, ok bool)
	quiescent atomic.Bool
	// Ready is wired before the first admission and must be nonblocking.
	// Admitted work and release still complete when readiness drops.
	Ready              func() bool
	CheckpointFailed   func(sim.EntityID, error)
	checkpoints        chan struct{}
	acknowledged       map[int64]checkpointReceipt
	TransferFailed     func(sim.Transfer, error)
	Failed             func(sim.ChangeToken, error)
	changes            workSet
	automaticTransfers workSet
	store              *store.PGStore
	transfers          transferCommitter
	engine             *sim.Engine
	saver              *sim.Saver
	permits            chan struct{}
	mu                 sync.Mutex
	roots              map[int64][]sim.AggregateKey
	retiring           map[int64]bool
	servicing          map[sim.EntityID]bool
	// Publish is installed before serving. It reports committed updates
	// only. A presentation failure cannot cause a second debit.
	Publish func(sim.PlayerView, []sim.StackDebit) error
}

func NewPlayers(st *store.PGStore, e *sim.Engine, saver *sim.Saver, capacity int) (*Players, error) {
	if st == nil || e == nil || saver == nil || capacity <= 0 {
		return nil, errors.New("persist: missing player service dependency or capacity")
	}
	return &Players{checkpoints: make(chan struct{}, 1), acknowledged: make(map[int64]checkpointReceipt), store: st, transfers: st, engine: e, saver: saver, permits: make(chan struct{}, capacity), roots: make(map[int64][]sim.AggregateKey), retiring: make(map[int64]bool), servicing: make(map[sim.EntityID]bool)}, nil
}

func (p *Players) observed(operation string, err error) {
	if p.Observe != nil {
		p.Observe(operation, err == nil)
	}
}

func (p *Players) available() bool { return !p.quiescent.Load() && (p.Ready == nil || p.Ready()) }

// LoadPlayerBootstrap reads values and Saver revisions in the SAME
// read-only transaction. Failed tracking rolls back just our own keys.
func (p *Players) LoadPlayerBootstrap(ctx context.Context, id int64) (sim.PlayerRecoveryBootstrap, error) {
	if !p.available() {
		return sim.PlayerRecoveryBootstrap{}, sim.ErrPersistenceUnavailable
	}
	p.mu.Lock()
	retry := p.retiring[id]
	p.mu.Unlock()
	if retry {
		if err := p.Release(ctx, id); err != nil {
			return sim.PlayerRecoveryBootstrap{}, err
		}
	}
	rec, err := p.store.LoadPlayerBootstrapRecovery(ctx, id)
	if err != nil {
		return sim.PlayerRecoveryBootstrap{}, err
	}
	boot, err := mapBootstrap(rec, id)
	if err != nil {
		return sim.PlayerRecoveryBootstrap{}, err
	}
	items := make([]store.PlayerBootstrapItemSnapshot, 0, len(rec.Items)+len(rec.Contents))
	items = append(items, rec.Items...)
	for _, c := range rec.Contents {
		items = append(items, c.Item)
	}
	keys := make([]sim.AggregateKey, 0, 1+len(items))
	key := deathCharacterKey(id)
	if err := p.saver.Track(key, rec.ExpectedRevision); err != nil {
		return sim.PlayerRecoveryBootstrap{}, err
	}
	keys = append(keys, key)
	for _, it := range items {
		key = deathItemKey(it.ID)
		if err := p.saver.Track(key, it.Revision); err != nil {
			for _, added := range keys {
				_ = p.saver.Untrack(added)
			}
			return sim.PlayerRecoveryBootstrap{}, err
		}
		keys = append(keys, key)
	}
	p.mu.Lock()
	p.roots[id] = keys
	p.mu.Unlock()
	return boot, nil
}

// Release follows removal of the sim entity. Blocked writes are never
// retried. Re-read authoritative revisions before retiring their jobs.
// A fresh admission always hydrates the complete materialized state.
func (p *Players) Release(ctx context.Context, id int64) (result error) {
	defer func() { p.observed("release", result) }()
	p.mu.Lock()
	keys := p.roots[id]
	if len(keys) > 0 {
		p.retiring[id] = true
	}
	p.mu.Unlock()
	for len(keys) > 0 {
		key := keys[len(keys)-1]
		state, err := p.saver.Inspect(key)
		if err != nil {
			return err
		}
		if state.Blocked {
			var revision int64
			switch key.Kind {
			case sim.AggregateBank:
				var b store.BankSnapshot
				b, err = p.store.LoadBankBalance(ctx, key.ID, key.Scope)
				revision = b.ExpectedRevision
			case sim.AggregateItem:
				revision, err = p.store.LoadItemRevision(ctx, key.ID)
			default:
				var snap store.PlayerBootstrapRecoverySnapshot
				snap, err = p.store.LoadPlayerBootstrapRecovery(ctx, id)
				revision = snap.ExpectedRevision
			}
			if err != nil {
				return err
			}
			if err := p.saver.ResolveReconciled(ctx, key, revision); err != nil {
				return err
			}
		}
		if err := p.saver.Untrack(key); err != nil {
			return err
		}
		keys = keys[:len(keys)-1]
		p.mu.Lock()
		if len(keys) == 0 {
			delete(p.roots, id)
			delete(p.retiring, id)
			delete(p.acknowledged, id)
		} else {
			p.roots[id] = keys
		}
		p.mu.Unlock()
	}
	return nil
}

// characterImage maps the complete, independent owner capture. No
// live entity or wire identifiers enter a Store request.
func characterImage(v sim.PlayerView) (store.CharacterSnapshot, error) {
	return checkpointImage(sim.CharacterCheckpoint{Entity: v.Entity, Vitals: v.Status.DurableVitals(), Karma: v.Durable.Karma, Flags: v.Durable.Flags, Advancement: v.Durable.Advancement, Spells: v.Durable.Spells, Skills: v.Durable.Skills})
}

func checkpointImage(v sim.CharacterCheckpoint) (store.CharacterSnapshot, error) {
	pos := v.Entity.Position
	x, y, z, err := storePosition(pos.X, pos.Y, pos.Z)
	if err != nil {
		return store.CharacterSnapshot{}, err
	}
	vitals, err := json.Marshal(v.Vitals)
	if err != nil {
		return store.CharacterSnapshot{}, err
	}
	out := store.CharacterSnapshot{ID: int64(v.Entity.CharacterID), PosX: x, PosY: y, PosZ: z, Karma: v.Karma, Flags: v.Flags, Vitals: vitals, Advancement: v.Advancement}
	for _, a := range v.Spells {
		out.Spells = append(out.Spells, store.CharacterSpellSnapshot{SpellID: a.ID, Ability: a.Ability, AtrophyFlag: a.AtrophyFlag})
	}
	for _, a := range v.Skills {
		out.Skills = append(out.Skills, store.CharacterSkillSnapshot{SkillID: a.ID, Ability: a.Ability, AtrophyFlag: a.AtrophyFlag})
	}
	return out, nil
}

// UseItem reserves bounded capacity before taking an owner hold. Once
// admitted, a client disconnect can no longer abandon the completion.
func (p *Players) UseItem(ctx context.Context, id sim.EntityID, item int64, foodOnly bool) error {
	err := p.change(ctx, func() (sim.PlayerChange, error) {
		return p.engine.EnqueueBeginItemUse(ctx, id, item, foodOnly)
	})
	if errors.Is(err, sim.ErrWandUse) {
		return p.UseWand(ctx, sim.WandAction{Actor: id, Item: item})
	}
	if errors.Is(err, sim.ErrEquipmentUse) {
		return p.MoveItem(ctx, sim.ItemAction{Kind: sim.EquipItem, Actor: id, Item: item})
	}
	return err
}

func (p *Players) Meld(ctx context.Context, actor, node sim.EntityID) error {
	return p.change(ctx, func() (sim.PlayerChange, error) { return p.engine.EnqueueBeginMeld(ctx, actor, node) })
}

// CastItem preserves the private item identity through admission.
func (p *Players) CastItem(ctx context.Context, id sim.EntityID, item int64, spell uint16) error {
	return p.change(ctx, func() (sim.PlayerChange, error) {
		plan, err := p.engine.EnqueueBeginCastItem(ctx, id, item, spell)
		return plan.Change, err
	})
}

// Cast reserves scarce capacity before the owner can freeze live state.
// A successful admission survives cancellation until its correlated
// completion has been delivered.
func (p *Players) Cast(ctx context.Context, id, target sim.EntityID, spell uint16) error {
	return p.change(ctx, func() (sim.PlayerChange, error) {
		plan, err := p.engine.EnqueueBeginCast(ctx, id, target, spell)
		return plan.Change, err
	})
}

func (p *Players) change(ctx context.Context, begin func() (sim.PlayerChange, error)) error {
	if !p.available() {
		return sim.ErrPersistenceUnavailable
	}
	select {
	case p.permits <- struct{}{}:
		defer func() { <-p.permits }()
	default:
		return sim.ErrPlayerBusy
	}
	c, err := begin()
	if err != nil {
		return err
	}
	return p.commit(ctx, c)
}

// SubmitGain implements the progression sink using the same lifecycle
// as other bounded owner-initiated debits.
func (p *Players) SubmitGain(c sim.PlayerChange) bool { return p.SubmitChange(c) }

// Reserve the same bounded capacity used by synchronous changes.
// Acquire lifetime ownership before publishing the goroutine, so a
// concurrent drain cannot observe an empty group and miss its work.
func (p *Players) admitAutomatic(group *workSet) bool {
	if !p.AllowCompletion() {
		return false
	}
	select {
	case p.permits <- struct{}{}:
	default:
		return false
	}
	if !group.begin() {
		<-p.permits
		return false
	}
	return true
}

// SubmitChange never waits on the owner. Its permit is held until the
// terminal owner reply including any necessary recovery fence.
func (p *Players) SubmitChange(c sim.PlayerChange) bool {
	if !p.admitAutomatic(&p.changes) {
		return false
	}
	go func() {
		defer p.changes.finish()
		defer func() { <-p.permits }()
		_ = p.commit(context.Background(), c)
	}()
	return true
}

// WaitChanges joins accepted gains and debits once admission has stopped.
func (p *Players) WaitChanges() { _ = p.changes.join(context.Background(), false) }

// DrainChanges seals automatic changes after upstream producers exit.
func (p *Players) DrainChanges(ctx context.Context) error { return p.changes.drain(ctx) }
func (p *Players) WaitGains()                             { p.WaitChanges() }

func (p *Players) commit(ctx context.Context, c sim.PlayerChange) error {
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err := p.consume(work, c)
	outcome := sim.ChangeCommitted
	if err != nil {
		outcome = sim.ChangeAborted
		if errors.Is(err, sim.ErrSaverReconcileRequired) || errors.Is(err, sim.ErrAggregateNotTracked) {
			outcome = sim.ChangeUncertain
		}
	}
	if outcome == sim.ChangeCommitted {
		if err = p.retireConsumed(c); err != nil {
			outcome = sim.ChangeUncertain
		}
	}
	view, finishErr := p.finish(c.Token, outcome)
	result := errors.Join(err, finishErr)
	p.observed("change", result)
	// A failed presentation cannot roll back a successful debit.
	if result == nil && p.Publish != nil {
		result = p.Publish(view, c.Debits)
	}
	if result != nil {
		if p.Failed != nil && (outcome != sim.ChangeAborted || finishErr != nil) {
			p.Failed(c.Token, result)
		}
		return fmt.Errorf("persist: player change: %w", result)
	}
	return nil
}

// A depleted stack has no location. Retire its registration before the
// owner can release the character or adopt a new inventory tree. Deferring
// this to logout loses the key on the next transfer.
func (p *Players) retireConsumed(c sim.PlayerChange) error {
	id := int64(c.After.Entity.CharacterID)
	for _, d := range c.Debits {
		if d.Before != d.Amount {
			continue
		}
		if err := p.retireKey(id, deathItemKey(d.ItemID)); err != nil {
			return err
		}
	}
	return nil
}

func (p *Players) finish(token sim.ChangeToken, outcome sim.ChangeOutcome) (sim.PlayerView, error) {
	for {
		v, err := p.engine.EnqueueFinishPlayerChange(context.Background(), token, outcome)
		if !errors.Is(err, sim.ErrSimIngressFull) {
			return v, err
		}
		// Only retry a completion that was never admitted. The occupied
		// permit bounds the number of callers waiting for owner capacity.
		time.Sleep(time.Millisecond)
	}
}

func (p *Players) consume(ctx context.Context, c sim.PlayerChange) error {
	snap, err := characterImage(c.After)
	if err != nil {
		return err
	}
	keys := []sim.AggregateKey{deathCharacterKey(snap.ID)}
	for _, d := range c.Debits {
		keys = append(keys, deathItemKey(d.ItemID))
	}
	_, err = p.saver.WriteCriticalSet(ctx, keys, func(ctx context.Context, expected []sim.AggregateRevision) ([]sim.AggregateRevision, error) {
		if len(expected) != len(keys) || expected[0].Key != keys[0] {
			return nil, sim.ErrInvalidCriticalSet
		}
		snap.ExpectedRevision = expected[0].Revision
		if body := c.Corpse; body.ID != 0 {
			if len(c.Debits) != 0 {
				return nil, sim.ErrInvalidCriticalSet
			}
			rev, err := p.store.CommitCorpseSpell(ctx, snap, store.CorpseClaim{ID: body.ID, VictimID: int64(body.Victim), RequireGood: body.RequireGood, AsOf: time.Unix(body.At, 0)})
			if err != nil {
				return nil, mapStale("commit corpse spell", err)
			}
			expected[0].Revision = rev
			return expected, nil
		}
		if len(c.Debits) == 0 {
			rev, err := p.store.SaveCharacterSnapshot(ctx, snap)
			if err != nil {
				return nil, mapStale("commit character", err)
			}
			expected[0].Revision = rev
			return expected, nil
		}
		debits := make([]store.ItemDebit, len(c.Debits))
		for i, d := range c.Debits {
			if expected[i+1].Key != keys[i+1] {
				return nil, sim.ErrInvalidCriticalSet
			}
			debits[i] = store.ItemDebit{ID: d.ItemID, ExpectedRevision: expected[i+1].Revision, ProtoID: d.ProtoID, Before: d.Before, Amount: d.Amount}
		}
		if err := p.store.CommitConsumption(ctx, snap, debits); err != nil {
			return nil, mapStale("consume", err)
		}
		for i := range expected {
			expected[i].Revision++
		}
		return expected, nil
	})
	return err
}
