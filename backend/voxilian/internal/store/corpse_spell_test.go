package store

import (
	"context"
	"errors"
	"github.com/dlukt/voxilian/internal/store/gen"
	"testing"
	"time"
)

func TestCorpseSpellCommitOneWinner(t *testing.T) {
	f := newDeathFixture(t)
	ctx := context.Background()
	res, err := f.st.CommitDeathEntry(ctx, DeathEntryRequest{Character: f.deathCharSnapshot(0), EffectiveDeathCost: 100, DeathTimeSeconds: deathTimeSeconds, CorpseLifetime: deathCorpseLifetime, DeathPosX: deathPosX, DeathPosY: deathPosY, DeathPosZ: deathPosZ, Items: []DeathEntryItem{{Snapshot: f.deathGroundItem(f.itemA, 0)}}})
	if err != nil {
		t.Fatal(err)
	}
	caster := f.deathCharSnapshot(0)
	caster.ID = f.killerCharID
	caster.Karma = -35
	claim := CorpseClaim{ID: res.CorpseID, VictimID: f.victimID, AsOf: time.Unix(deathTimeSeconds+1, 0), RequireGood: true}
	stale := caster
	stale.ExpectedRevision = 7
	if _, err = f.st.CommitCorpseSpell(ctx, stale, claim); !errors.Is(err, ErrStaleRevision) {
		t.Fatal("stale", err)
	}
	check := func(rev int64, live int) {
		t.Helper()
		g, err := f.st.LoadGround(ctx, nil, claim.AsOf)
		if err != nil || len(g.Items) != 1 || g.Items[0].ID != f.itemA || len(g.Corpses) != live {
			t.Fatal(g, err)
		}
		pending, err := f.q.GetPendingDeathByCharacter(ctx, f.victimID)
		if err != nil || !pending.CorpseID.Valid || pending.CorpseID.Int64 != res.CorpseID || pending.EffectiveCost != 100 {
			t.Fatal(pending, err)
		}
		if got := readRoot(t, f.q, caster.ID); got.Revision != rev || rev == 1 && got.Karma != -35 {
			t.Fatal(got)
		}
	}
	check(0, 1)
	late := claim
	late.AsOf = time.Unix(deathTimeSeconds, 0).Add(deathCorpseLifetime)
	if _, err = f.st.CommitCorpseSpell(ctx, caster, late); !errors.Is(err, ErrCorpseUnavailable) {
		t.Fatal("expired", err)
	}
	check(0, 1)
	if rev, err := f.st.CommitCorpseSpell(ctx, caster, claim); err != nil || rev != 1 {
		t.Fatal(rev, err)
	}
	check(1, 0)
	caster.ExpectedRevision, caster.Karma = 1, -50
	if _, err = f.st.CommitCorpseSpell(ctx, caster, claim); !errors.Is(err, ErrCorpseUnavailable) {
		t.Fatal("duplicate", err)
	}
	check(1, 0)
}

func TestCorpseSpellConcurrentCasters(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	res, err := f.st.CommitDeathEntry(ctx, DeathEntryRequest{Character: f.deathCharSnapshot(0), EffectiveDeathCost: 100, DeathTimeSeconds: deathTimeSeconds, CorpseLifetime: deathCorpseLifetime})
	if err != nil {
		t.Fatal(err)
	}
	claim := CorpseClaim{ID: res.CorpseID, VictimID: f.victimID, AsOf: time.Unix(deathTimeSeconds, 0)}
	acct, err := f.q.CreateAccount(ctx, gen.CreateAccountParams{KeycloakSub: "rival"})
	if err != nil {
		t.Fatal(err)
	}
	rival, err := createCharacter(ctx, f.q, validCharParams(acct.ID, 0, "Rival"))
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []int64{rival.ID, f.killerCharID} {
		caster := f.deathCharSnapshot(0)
		caster.ID = id
		go func() { <-ready; _, err := f.st.CommitCorpseSpell(ctx, caster, claim); results <- err }()
	}
	close(ready)
	one, two := <-results, <-results
	if (one == nil) == (two == nil) || !errors.Is(errors.Join(one, two), ErrCorpseUnavailable) {
		t.Fatal(one, two)
	}
	if readRoot(t, f.q, rival.ID).Revision+readRoot(t, f.q, f.killerCharID).Revision != 1 {
		t.Fatal("expected exactly one revision")
	}
}
