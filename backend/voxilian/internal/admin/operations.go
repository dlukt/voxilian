package admin

import (
	"context"
	"errors"
	"time"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"github.com/dlukt/voxilian/internal/world"
)

// Operations connects the audited service to the running game's owners.
// All target-account decisions below serialize with entry and retirement.
type Operations struct {
	Store      *store.PGStore
	Characters *character.Service
	Registry   *session.Registry
	Engine     *sim.Engine
	SaveNow    func(context.Context) error
	Now        func() time.Time
	Ready      func() bool
}

// A request may have waited for a lookup or another account's
// lifecycle guard. Re-read the issuer's session without acquiring a
// second account guard. Session IDs are never recycled.
func (o *Operations) admit(ctx context.Context, actor Actor) Status {
	live, ok := o.Registry.Get(actor.SessionID)
	if !actor.Authorized || !ok || !live.Authenticated || !live.Admin || live.AccountID != actor.AccountID || live.Sub != actor.Subject ||
		live.State != session.StateAuthenticated && live.State != session.StateInWorld || !o.Now().Before(live.TokenExp) || live.Conn == nil {
		return Denied
	}
	if c, ok := live.Conn.(interface{ TransportClosed() bool }); ok && c.TransportClosed() {
		return Denied
	}
	if o.Ready == nil || !o.Ready() || ctx.Err() != nil {
		return Unavailable
	}
	return Success
}

func (o *Operations) Execute(ctx context.Context, actor Actor, c Command) Result {
	r := Result{Status: Unavailable}
	if o.Store == nil || o.Characters == nil || o.Registry == nil || o.Now == nil {
		return r
	}
	if status := o.admit(ctx, actor); status != Success {
		r.Status = status
		return r
	}
	var err error
	if c.Action == CreateAccount {
		r.TargetAccount, err = o.Store.EnsureAccount(ctx, c.Subject, nil)
		if err == nil {
			r.Status = Success
		}
		return r
	}
	if c.Action == SaveNow {
		if o.SaveNow != nil && o.SaveNow(ctx) == nil {
			r.Status = Success
		}
		return r
	}
	if c.Action == Spawn {
		if o.Engine != nil {
			_, err = o.Engine.EnqueueOperatorSpawn(ctx, c.Proto, c.destination())
			r.Status = ownerStatus(err)
		}
		return r
	}
	if c.Subject == "" {
		return r
	}
	r.TargetAccount, err = o.Store.AccountID(ctx, c.Subject)
	if errors.Is(err, store.ErrAccountMissing) {
		r.Status = Missing
	}
	if err != nil {
		return r
	}
	unlock, err := o.Registry.LockAccountContext(ctx, r.TargetAccount)
	if err != nil {
		return r
	}
	defer unlock()
	if status := o.admit(ctx, actor); status != Success {
		r.Status = status
		return r
	}
	switch c.Action {
	case CreateCharacter:
		r.TargetCharacter, err = o.Characters.Create(ctx, r.TargetAccount, character.CreateRequest{
			Slot: c.Slot, Name: c.Name, Stats: [6]uint8{34, 34, 33, 33, 33, 33},
		})
		r.Status = characterStatus(err)
	case Grant, Revoke:
		r.Status = o.changeAccess(ctx, r.TargetAccount, c)
	case Kick:
		r.Status = o.kick(r.TargetAccount, c.Subject)
	case Teleport, Give:
		target, err := o.Characters.FindBySlot(ctx, r.TargetAccount, c.Slot)
		if err != nil {
			r.Status = characterStatus(err)
			break
		}
		if status := o.admit(ctx, actor); status != Success {
			r.Status = status
			return r
		}
		r.TargetCharacter = target.ID
		s, ok := o.Registry.GetByCharacter(target.ID)
		if c.Action == Give {
			if ok {
				r.Status = Conflict
				break
			}
			_, err = o.Store.GiveItem(ctx, store.OperatorGift{Actor: actor.AccountID, Account: r.TargetAccount, Character: target.ID, ExpectedRevision: target.Revision, Proto: c.Proto, Quantity: c.Quantity})
			switch {
			case err == nil:
				r.Status = Success
			case errors.Is(err, store.ErrInvalidTransfer):
				r.Status = Invalid
			case errors.Is(err, store.ErrStaleRevision):
				r.Status = Conflict
			}
			break
		}
		if !ok || s.AccountID != r.TargetAccount || s.State != session.StateInWorld {
			r.Status = Conflict
			break
		}
		if o.Engine != nil {
			r.Status = ownerStatus(o.Engine.EnqueueOperatorTeleport(ctx, sim.CharacterID(target.ID), c.destination()))
		}
	}
	return r
}

func (c Command) destination() world.Vec3 { return world.Vec3{X: float64(c.X), Z: float64(c.Z)} }

func ownerStatus(err error) Status {
	switch {
	case err == nil:
		return Success
	case errors.Is(err, sim.ErrEntityNotFound):
		return Missing
	case errors.Is(err, sim.ErrPlayerBusy), errors.Is(err, sim.ErrPlayerNotAlive), errors.Is(err, sim.ErrPlayerRecoveryRequired):
		return Conflict
	case errors.Is(err, sim.ErrActionDenied), errors.Is(err, sim.ErrInvalidPosition):
		return Invalid
	default:
		return Unavailable
	}
}

func characterStatus(err error) Status {
	switch {
	case err == nil:
		return Success
	case errors.Is(err, character.ErrInvalidName), errors.Is(err, character.ErrInvalidSlot):
		return Invalid
	case errors.Is(err, character.ErrSlotOccupied), errors.Is(err, character.ErrNameUnavailable):
		return Conflict
	case errors.Is(err, character.ErrNotFound):
		return Missing
	default:
		return Unavailable
	}
}

func (o *Operations) changeAccess(ctx context.Context, id int64, c Command) Status {
	var kind store.SanctionKind
	switch c.Scope {
	case Chat:
		kind = store.SanctionMute
	case Access:
		kind = store.SanctionBan
	default:
		return Invalid
	}
	var v *store.Sanction
	if c.Action == Revoke {
		v = &store.Sanction{Reason: c.Reason}
		if c.Seconds != 0 {
			v.Until = o.Now().Add(time.Duration(c.Seconds) * time.Second)
		}
	}
	if err := o.Store.SetSanction(ctx, id, kind, v); err != nil {
		// The connection can fail after commit. If the ban is visible,
		// retire the sessions even though its acknowledgement was lost.
		if kind == store.SanctionBan && v != nil {
			probe, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			if banned, err := o.Store.Banned(probe, id, o.Now()); err == nil && banned {
				o.kick(id, c.Subject)
			}
		}
		return Unavailable
	}
	if kind == store.SanctionBan && v != nil {
		if s := o.kick(id, c.Subject); s == Unavailable {
			return s
		}
	}
	return Success
}

// The transport close triggers the ordinary flush-first session reaper.
// Never drop the binding from the registry or wait for reaping while
// holding the account guard.
func (o *Operations) kick(account int64, subject string) Status {
	status := Missing
	for _, sid := range o.Registry.SessionsBySub(subject) {
		s, ok := o.Registry.Get(sid)
		if !ok {
			continue
		}
		if !s.Authenticated || s.AccountID != account || s.Conn == nil {
			status = Unavailable
			continue
		}
		if err := s.Conn.CloseNow(); err != nil {
			status = Unavailable
		} else if status == Missing {
			status = Success
		}
	}
	return status
}
