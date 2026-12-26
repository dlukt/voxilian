package store

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/dlukt/voxilian/internal/store/gen"
)

var ErrRuntimeRole = errors.New("store: incompatible runtime database permissions")

// One allowlist drives both the owner grants and effective permission
// checks. Identity columns allocate their own keys without sequence grants.
var runtimeGrants = []gen.RuntimeGrantsOKParams{
	{Relations: []string{
		"goose_db_version", "spell_protos", "skill_protos", "item_protos", "mob_protos",
		"shop_listings", "service_products", "service_npcs", "service_listings",
	}},
	{Relations: []string{"accounts", "ledger", "kills", "mob_corpses"}, CanInsert: true},
	{Relations: []string{"characters", "item_instances", "banks", "world_owner"}, CanInsert: true, CanUpdate: true},
	{Relations: []string{"character_spells", "character_skills"}, CanInsert: true, CanDelete: true},
	{Relations: []string{"bans", "mutes", "corpses", "item_locations", "item_pk_protections", "pending_deaths"},
		CanInsert: true, CanUpdate: true, CanDelete: true},
}

func runtimeRelations() []string {
	var names []string
	for _, g := range runtimeGrants {
		names = append(names, g.Relations...)
	}
	return names
}

func validRuntimeLogin(role string) bool {
	// Reject identifiers that PostgreSQL could silently truncate.
	return role != "" && len(role) <= 63 && utf8.ValidString(role) && !strings.ContainsRune(role, 0) && !strings.EqualFold(role, "public")
}

func roleError(err error) error {
	if err == nil || errors.Is(err, pgx.ErrNoRows) {
		return ErrRuntimeRole
	}
	return errors.Join(ErrRuntimeRole, migrationError("store: runtime permissions", err))
}

func verifyRuntime(ctx context.Context, q *gen.Queries, role string, connected bool) error {
	ok, err := q.RuntimeLoginOK(ctx, gen.RuntimeLoginOKParams{Login: role, Connected: connected, Relations: runtimeRelations()})
	if err != nil || !ok {
		return roleError(err)
	}
	for _, g := range runtimeGrants {
		g.Login = role
		ok, err = q.RuntimeGrantsOK(ctx, g)
		if err != nil || !ok {
			return roleError(err)
		}
	}
	return nil
}

// VerifyRuntimeRole checks both login identity and effective permissions
// on a single connection before claiming world ownership.
func (s *PGStore) VerifyRuntimeRole(ctx context.Context, role string) error {
	if !validRuntimeLogin(role) {
		return ErrRuntimeRole
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return roleError(err)
	}
	defer conn.Release()
	return verifyRuntime(ctx, gen.New(conn), role, true)
}

// GrantRuntimeRole runs offline as the database and game object owner.
// It never creates logins, revokes unrelated privileges or sets passwords.
// GRANT takes SQL identifiers, so quote every name independently.
func (s *PGStore) GrantRuntimeRole(ctx context.Context, role string) error {
	if !validRuntimeLogin(role) {
		return ErrRuntimeRole
	}
	if err := s.VerifySchema(ctx); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := gen.New(tx)
		ok, err := q.TryClaimWorld(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return ErrWorldInUse
		}
		db, err := q.RuntimeDatabaseOwner(ctx, runtimeRelations())
		if err != nil {
			return err
		}
		to := " TO " + pgx.Identifier{role}.Sanitize()
		if _, err = tx.Exec(ctx, "GRANT CONNECT ON DATABASE "+pgx.Identifier{db}.Sanitize()+to); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "GRANT USAGE ON SCHEMA public"+to); err != nil {
			return err
		}
		for _, g := range runtimeGrants {
			rights := "SELECT"
			if g.CanInsert {
				rights += ", INSERT"
			}
			if g.CanUpdate {
				rights += ", UPDATE"
			}
			if g.CanDelete {
				rights += ", DELETE"
			}
			tables := make([]string, len(g.Relations))
			for i, table := range g.Relations {
				tables[i] = pgx.Identifier{"public", table}.Sanitize()
			}
			if _, err = tx.Exec(ctx, "GRANT "+rights+" ON TABLE "+strings.Join(tables, ", ")+to); err != nil {
				return err
			}
		}
		return verifyRuntime(ctx, q, role, false)
	})
	if err == nil || errors.Is(err, ErrWorldInUse) || errors.Is(err, ErrRuntimeRole) {
		return err
	}
	return roleError(err)
}
