package admin

import (
	"context"
	"log/slog"

	"github.com/dlukt/voxilian/internal/session"
)

// Status values are the closed set carried by opcode 221.
type Status uint8

const (
	Success Status = iota
	Denied
	Invalid
	Missing
	Conflict
	Unavailable
)

func (s Status) String() string {
	names := [...]string{"success", "denied", "invalid", "missing", "conflict", "unavailable"}
	if int(s) >= len(names) {
		return "unknown"
	}
	return names[s]
}

// Actor is established by the authenticated gateway, never by command input.
type Actor struct {
	SessionID  session.ID
	AccountID  int64
	Subject    string
	Authorized bool
}

// Result retains durable target identities for the operator audit only.
type Result struct {
	Status                         Status
	TargetAccount, TargetCharacter int64
}

type ExecuteFunc func(context.Context, Actor, Command) Result

type Service struct {
	Logger                 *slog.Logger
	Ready                  func() bool
	Development, AllowGive bool
	Execute                ExecuteFunc
}

// Run keeps a narrow audit vocabulary including failures. An untrusted
// verb is never used as a log key, value or message.
func (s Service) Run(ctx context.Context, actor Actor, args []string) Status {
	log := s.Logger
	if log == nil {
		log = slog.Default()
	}
	log = log.With("actor", actor.AccountID)
	result := Result{Status: Denied}
	defer func() {
		log.InfoContext(ctx, "operator result", "status", result.Status.String(), "target_account", result.TargetAccount, "target_character", result.TargetCharacter)
	}()
	if !actor.Authorized || actor.AccountID <= 0 || actor.Subject == "" {
		return Denied
	}
	c, err := Parse(args)
	if err != nil {
		result.Status = Invalid
		return result.Status
	}
	log = log.With("action", string(c.Action), "scope", string(c.Scope), "slot", c.Slot, "proto", c.Proto, "qty", c.Quantity, "x", c.X, "z", c.Z, "seconds", c.Seconds)
	log.InfoContext(ctx, "operator request")
	if c.Subject == actor.Subject && (c.Action == Kick || c.Action == Revoke && c.Scope == Access) {
		return Denied
	}
	if c.Action == Give && (!s.Development || !s.AllowGive) {
		return Denied
	}
	result.Status = Unavailable
	if s.Execute == nil || s.Ready == nil || !s.Ready() || ctx.Err() != nil {
		return result.Status
	}
	result = s.Execute(ctx, actor, c)
	if result.Status > Unavailable {
		result.Status = Unavailable
	}
	return result.Status
}
