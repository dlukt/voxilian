package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrAccountMissing = errors.New("account missing")

// AccountID resolves an existing subject without automatic provisioning.
func (s *PGStore) AccountID(ctx context.Context, sub string) (int64, error) {
	a, err := gen.New(s.pool).GetAccountByKeycloakSub(ctx, sub)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrAccountMissing
	}
	return a.ID, err
}

type SanctionKind uint8

const (
	SanctionBan SanctionKind = iota + 1
	SanctionMute
)

type Sanction struct {
	Reason string
	Until  time.Time // zero means permanent
}

// SetSanction replaces the account's current restriction. A nil
// sanction revokes it. Callers hold the account's lifecycle guard.
func (s *PGStore) SetSanction(ctx context.Context, id int64, kind SanctionKind, v *Sanction) error {
	q := gen.New(s.pool)
	if v != nil && strings.TrimSpace(v.Reason) == "" {
		return errors.New("empty sanction reason")
	}
	var end pgtype.Timestamptz
	if v != nil && !v.Until.IsZero() {
		end = pgtype.Timestamptz{Time: v.Until, Valid: true}
	}
	switch kind {
	case SanctionBan:
		if v == nil {
			return q.DeleteBan(ctx, id)
		}
		_, err := q.UpsertBan(ctx, gen.UpsertBanParams{AccountID: id, Reason: v.Reason, ExpiresAt: end})
		return err
	case SanctionMute:
		if v == nil {
			return q.DeleteMute(ctx, id)
		}
		_, err := q.UpsertMute(ctx, gen.UpsertMuteParams{AccountID: id, Reason: v.Reason, ExpiresAt: end})
		return err
	default:
		return errors.New("invalid sanction kind")
	}
}

func (s *PGStore) Banned(ctx context.Context, accountID int64, now time.Time) (bool, error) {
	return gen.New(s.pool).AccountBanned(ctx, gen.AccountBannedParams{AccountID: accountID, AtTime: pgtype.Timestamptz{Time: now, Valid: true}})
}

// Muted checks the account behind the live speaking character.
func (s *PGStore) Muted(ctx context.Context, characterID int64, now time.Time) (bool, error) {
	return gen.New(s.pool).CharacterMuted(ctx, gen.CharacterMutedParams{CharacterID: characterID, AtTime: pgtype.Timestamptz{Time: now, Valid: true}})
}
