package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const LedgerLoot int16 = 2

var (
	ErrMobConflict    = errors.New("store: mob kill operation reused with different intent")
	ErrInvalidMobKill = errors.New("store: invalid mob kill")
)

type MobLoot struct {
	ProtoID  int32 `json:"proto"`
	Qty      int32 `json:"qty"`
	Hits     int32 `json:"hits"`
	Strength int32 `json:"strength"`
}
type MobKill struct {
	Operation [16]byte
	KillerID  int64
	MobID     int32
	Position  GroundPosition
	At        int64
	Drops     []MobLoot
}

func (r MobKill) valid() bool {
	if r.Operation == ([16]byte{}) || r.KillerID <= 0 || r.MobID <= 0 || r.MobID > math.MaxUint16 || r.At < 0 || len(r.Drops) > 256 {
		return false
	}
	for _, d := range r.Drops {
		if d.ProtoID < 1 || d.ProtoID > math.MaxUint16 || d.Qty < 1 || d.Qty > math.MaxUint16 || d.Hits < 0 || d.Strength < 0 || d.Strength > 100 {
			return false
		}
	}
	return true
}
func (r MobKill) matches(row gen.MobCorpse) bool {
	var drops []MobLoot
	return r.MobID == row.MobID && r.KillerID == row.KillerID && r.At == row.CreatedAt.Time.Unix() &&
		r.Position == (GroundPosition{row.PosX, row.PosY, row.PosZ}) && json.Unmarshal(row.Drops, &drops) == nil && slices.Equal(drops, r.Drops)
}

// CommitMobKill serializes on the operation, including the first
// attempt. READ COMMITTED gives the query after the lock a fresh view
// of any preceding commit whose result did not reach its caller.
func (s *PGStore) CommitMobKill(ctx context.Context, r MobKill) (GroundSnapshot, error) {
	if !r.valid() {
		return GroundSnapshot{}, ErrInvalidMobKill
	}
	expires, err := deathExpiryTime(r.At, 180*time.Second)
	if err != nil {
		return GroundSnapshot{}, ErrInvalidMobKill
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return GroundSnapshot{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := gen.New(tx)
	op := pgtype.UUID{Bytes: r.Operation, Valid: true}
	if err = q.LockMobOperation(ctx, op); err != nil {
		return GroundSnapshot{}, err
	}
	row, err := q.GetMobOperation(ctx, op)
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = insertMobKill(ctx, q, r, op, expires)
	} else if err == nil && !r.matches(row) {
		return GroundSnapshot{}, ErrMobConflict
	}
	if err != nil {
		return GroundSnapshot{}, fmt.Errorf("store: mob kill: %w", err)
	}
	items, err := q.ListOriginalLoot(ctx, gen.ListOriginalLootParams{ItemIds: row.ItemIds, X: row.PosX, Y: row.PosY, Z: row.PosZ})
	if err != nil {
		return GroundSnapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return GroundSnapshot{}, err
	}
	out := GroundSnapshot{Mobs: []GroundMobCorpse{{ID: row.ID, MobID: row.MobID, Position: r.Position, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time}}}
	for _, i := range items {
		out.Items = append(out.Items, GroundItem{ID: i.ID, Revision: i.Revision, ProtoID: i.Proto, Qty: i.Qty, Hits: i.Hits, Enchants: i.Enchants, Position: r.Position})
	}
	return out, nil
}

func insertMobKill(ctx context.Context, q *gen.Queries, r MobKill, op pgtype.UUID, expires time.Time) (gen.MobCorpse, error) {
	pos := r.Position
	actor := int8Null(&r.KillerID)
	kill, err := q.InsertKill(ctx, gen.InsertKillParams{KillerKind: 0, KillerCharacterID: actor, VictimKind: 1, VictimMobID: pgtype.Int4{Int32: r.MobID, Valid: true}, PosX: pos.X, PosY: pos.Y, PosZ: pos.Z})
	if err != nil {
		return gen.MobCorpse{}, err
	}
	ids := make([]int64, 0, len(r.Drops))
	for _, d := range r.Drops {
		mods := []byte("{}")
		if d.Strength > 0 {
			mods, _ = json.Marshal(map[string]int32{"hit": d.Strength, "damage": d.Strength})
		}
		root, err := q.InsertItemInstance(ctx, gen.InsertItemInstanceParams{Proto: d.ProtoID, Qty: d.Qty, Hits: d.Hits, Enchants: mods})
		if err != nil {
			return gen.MobCorpse{}, err
		}
		if _, err = q.UpsertItemLocation(ctx, gen.UpsertItemLocationParams{ItemID: root.ID, Kind: 1, PosX: int8Null(&pos.X), PosY: int8Null(&pos.Y), PosZ: int8Null(&pos.Z)}); err != nil {
			return gen.MobCorpse{}, err
		}
		if _, err = q.InsertLedger(ctx, gen.InsertLedgerParams{Kind: LedgerLoot, ActorCharacterID: actor, ItemID: int8Null(&root.ID), Qty: pgtype.Int4{Int32: d.Qty, Valid: true}}); err != nil {
			return gen.MobCorpse{}, err
		}
		ids = append(ids, root.ID)
	}
	intent := []byte("[]")
	if len(r.Drops) > 0 {
		intent, _ = json.Marshal(r.Drops)
	}
	return q.CreateMobCorpse(ctx, gen.CreateMobCorpseParams{
		Operation: op, KillID: kill.ID, KillerID: r.KillerID, MobID: r.MobID, PosX: pos.X, PosY: pos.Y, PosZ: pos.Z,
		CreatedAt: pgtype.Timestamptz{Time: time.Unix(r.At, 0), Valid: true}, ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
		Drops: intent, ItemIds: ids})
}
