package store

import (
	"testing"
	"time"
)

func TestGroundRecoveryPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	pos := GroundPosition{X: deathPosX, Y: deathPosY, Z: deathPosZ}
	now := time.Unix(deathTimeSeconds, 0)
	if g, err := f.st.LoadGround(ctx, nil, now); err != nil || len(g.Items)+len(g.Corpses) != 0 {
		t.Fatalf("inventory exposed %+v %v", g, err)
	}
	res, err := f.st.CommitDeathEntry(ctx, DeathEntryRequest{
		Character: f.deathCharSnapshot(0), DeathPosX: pos.X, DeathPosY: pos.Y, DeathPosZ: pos.Z, EffectiveDeathCost: 100, DeathTimeSeconds: deathTimeSeconds, CorpseLifetime: deathCorpseLifetime,
		Items:  []DeathEntryItem{{Snapshot: f.deathGroundItem(f.itemA, 0), PKProtectionDuration: deathPKDuration}},
		Killer: &DeathEntryKiller{Kind: DeathEntryKillerCharacter, CharacterID: f.killerCharID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, filter := range []*GroundPosition{nil, &pos} {
		g, err := f.st.LoadGround(ctx, filter, now)
		if err != nil || len(g.Items) != 1 || len(g.Corpses) != 1 {
			t.Fatalf("ground: %+v %v", g, err)
		}
		it, c := g.Items[0], g.Corpses[0]
		if it.ID != f.itemA || it.Position != pos || it.Revision != 1 || it.ProtoID != 910 || it.VictimID != f.victimID || !it.ProtectedUntil.Equal(now.Add(deathPKDuration)) {
			t.Fatalf("drop: %+v", it)
		}
		if c.ID != res.CorpseID || c.Position != pos || c.VictimID != f.victimID || !c.ExpiresAt.Equal(now.Add(deathCorpseLifetime)) {
			t.Fatalf("corpse %+v", c)
		}
	}
	pos.Y++
	if g, err := f.st.LoadGround(ctx, &pos, now); err != nil || len(g.Items)+len(g.Corpses) != 0 {
		t.Fatalf("other location %+v %v", g, err)
	}
	if g, err := f.st.LoadGround(ctx, nil, now.Add(deathCorpseLifetime)); err != nil || len(g.Items) != 1 || g.Items[0].VictimID != 0 || len(g.Corpses) != 0 {
		t.Fatalf("expired %+v %v", g, err)
	}
}
