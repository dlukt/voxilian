package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAccountSanctions(t *testing.T) {
	pool, q := openQueries(t)
	st := newTestStore(t, pool)
	a, b, c1, c2, _, _, _ := auditFixtures(t, pool, q)
	ctx := t.Context()
	other, err := createCharacter(ctx, q, validCharParams(a, 1, "Audited"))
	if err != nil {
		t.Fatal(err)
	}
	if id, err := st.AccountID(ctx, "sub-au1"); err != nil || id != a {
		t.Fatal(id, err)
	}
	if _, err := st.AccountID(ctx, "unknown"); !errors.Is(err, ErrAccountMissing) {
		t.Fatal(err)
	}
	now := time.Date(2030, 7, 8, 7, 6, 5, 0, time.UTC)
	end := now.Add(time.Hour)
	check := func(at time.Time, ban, mute bool) {
		t.Helper()
		for _, tc := range []struct {
			id    int64
			want  bool
			query func(context.Context, int64, time.Time) (bool, error)
		}{
			{a, ban, st.Banned},
			{b, false, st.Banned},
			{c1, mute, st.Muted},
			{other.ID, mute, st.Muted},
			{c2, false, st.Muted},
		} {
			if got, err := tc.query(ctx, tc.id, at); err != nil || got != tc.want {
				t.Fatal(at, tc.id, got, tc.want, err)
			}
		}
	}
	set := func(kind SanctionKind, s *Sanction) {
		t.Helper()
		if err := st.SetSanction(ctx, a, kind, s); err != nil {
			t.Fatal(err)
		}
	}
	check(now, false, false)
	set(SanctionBan, &Sanction{Reason: "permanent"})
	set(SanctionMute, &Sanction{Reason: "temporary", Until: end})
	check(end.Add(-time.Microsecond), true, true)
	check(end, true, false)
	set(SanctionBan, &Sanction{Reason: "short", Until: end})
	set(SanctionMute, &Sanction{Reason: "permanent"})
	check(now, true, true)
	check(end, false, true)
	set(SanctionBan, nil)
	set(SanctionMute, nil)
	check(now, false, false)
	if err := st.SetSanction(ctx, a, SanctionKind(255), nil); err == nil {
		t.Error("accepted unknown kind")
	}
	if err := st.SetSanction(ctx, a, SanctionBan, &Sanction{}); err == nil {
		t.Error("accepted empty reason")
	}
	if _, err := st.Muted(ctx, 999999, now); err == nil {
		t.Error("absent character unmuted")
	}
	if _, err := st.Banned(ctx, 999999, now); err == nil {
		t.Error("absent account allowed")
	}
	if _, err := pool.Exec(ctx, "UPDATE characters SET deleted_at=now() WHERE id=$1", c1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Muted(ctx, c1, now); err == nil {
		t.Error("deleted character unmuted")
	}
}
