package admin

import (
	"context"
	"errors"
	"time"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/store"
)

// Operations connects the audited service to the running game's owners.
// All target-account decisions below serialize with entry and retirement.
type Operations struct {
	Store      *store.PGStore
	Characters *character.Service
	Registry   *session.Registry
	Now        func() time.Time
}

func (o *Operations) Execute(ctx context.Context, actor Actor, c Command) Result {
	r := Result{Status: Unavailable}
	if o.Store == nil || o.Characters == nil || o.Registry == nil || o.Now == nil || ctx.Err() != nil {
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
	unlock := o.Registry.LockAccount(r.TargetAccount)
	defer unlock()
	if ctx.Err() != nil {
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
	}
	return r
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
