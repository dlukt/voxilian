package store

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

func (f *deathFixture) mobKill() MobKill {
	return MobKill{Operation: [16]byte{1, 2, 3, 4}, KillerID: f.killerCharID, MobID: f.killerMobID, Position: GroundPosition{X: 12000, Y: 2500, Z: -8000}, At: deathTimeSeconds, Drops: []MobLoot{{910, 3, 60, 8}, {910, 65535, 0, 0}}}
}

func TestMobKillConcurrentReplayAndRecoveryPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	req := f.mobKill()
	var wg sync.WaitGroup
	const count = 10
	got := make([]GroundSnapshot, count)
	for n := range count {
		wg.Go(func() {
			g, err := f.st.CommitMobKill(ctx, req)
			if err != nil {
				t.Errorf("commit %d: %v", n, err)
				return
			}
			got[n] = g
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	for _, g := range got {
		if len(g.Items) != 2 || len(g.Mobs) != 1 || len(g.Corpses) != 0 || g.Mobs[0].ID != got[0].Mobs[0].ID || g.Items[0].ID != got[0].Items[0].ID || g.Items[1].ID != got[0].Items[1].ID {
			t.Fatalf("inconsistent results %+v", g)
		}
	}
	g := got[0]
	var mods map[string]int
	if c := g.Mobs[0]; c.MobID != 7100 || c.Position != req.Position || c.ExpiresAt.Unix() != req.At+180 {
		t.Fatal(c)
	}
	if i := g.Items[0]; i.Qty != 3 || i.Hits != 60 || i.Position != req.Position || i.Revision != 0 || i.VictimID != 0 || json.Unmarshal(i.Enchants, &mods) != nil || mods["hit"] != 8 || mods["damage"] != 8 {
		t.Fatal(i)
	}
	if g.Items[1].Qty != 65535 || string(g.Items[1].Enchants) != "{}" {
		t.Fatal(g.Items[1])
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM ledger WHERE kind=2 AND qty>0 AND actor_character_id IS NOT NULL":   2,
		"SELECT count(*) FROM kills WHERE killer_kind=0 AND victim_kind=1 AND victim_mob_id=7100": 1,
		"SELECT count(*) FROM pending_deaths":                                                     0,
		"SELECT count(*) FROM mob_corpses":                                                        1,
		"SELECT count(*) FROM item_pk_protections":                                                0,
	} {
		var n int
		if err := f.pool.QueryRow(ctx, query).Scan(&n); err != nil || n != want {
			t.Fatal(query, n, err)
		}
	}
	for _, pos := range []*GroundPosition{nil, &req.Position} {
		loaded, err := f.st.LoadGround(ctx, pos, time.Unix(req.At+179, 0))
		if err != nil || len(loaded.Mobs) != 1 || len(loaded.Items) != 2 {
			t.Fatal(loaded, err)
		}
	}
	loaded, err := f.st.LoadGround(ctx, nil, time.Unix(req.At+180, 0))
	if err != nil || len(loaded.Mobs) != 0 || len(loaded.Items) != 2 {
		t.Fatal(loaded, err)
	}
	req.Drops[0].Qty++
	if _, err = f.st.CommitMobKill(ctx, req); !errors.Is(err, ErrMobConflict) {
		t.Fatal(err)
	}
	req.Drops[0].Qty--
	item := g.Items[0]
	slot := "pack"
	if _, err = f.st.SaveItemSnapshot(ctx, ItemSnapshot{ID: item.ID, Qty: item.Qty, Hits: item.Hits, Enchants: item.Enchants, Location: ItemLocationSnapshot{Kind: 0, CharacterID: &req.KillerID, Slot: &slot}}); err != nil {
		t.Fatal(err)
	}
	again, err := f.st.CommitMobKill(ctx, req)
	if err != nil || len(again.Items) != 1 || again.Items[0].ID != g.Items[1].ID {
		t.Fatal(again, err)
	}
}

func TestMobKillRollbackAndNoLootPG(t *testing.T) {
	f := newDeathFixture(t)
	ctx := t.Context()
	req := f.mobKill()
	req.Drops[1].ProtoID = 55555
	if _, err := f.st.CommitMobKill(ctx, req); err == nil {
		t.Fatal("missing FK accepted")
	}
	if itemCount(t, f.pool) != 2 {
		t.Fatal("partial drop")
	}
	for _, q := range []string{"SELECT count(*) FROM ledger", "SELECT count(*) FROM kills", "SELECT count(*) FROM mob_corpses"} {
		var n int
		if err := f.pool.QueryRow(ctx, q).Scan(&n); err != nil || n != 0 {
			t.Fatal(q, n, err)
		}
	}
	req.Drops = nil
	for range 2 {
		g, err := f.st.CommitMobKill(ctx, req)
		if err != nil || len(g.Items) != 0 || len(g.Mobs) != 1 {
			t.Fatal(g, err)
		}
	}
	req.Operation = [16]byte{}
	if _, err := f.st.CommitMobKill(ctx, req); !errors.Is(err, ErrInvalidMobKill) {
		t.Fatal(err)
	}
}
