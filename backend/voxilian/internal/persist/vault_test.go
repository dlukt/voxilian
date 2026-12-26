package persist

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
)

func (g *liveMarket) reenter(t *testing.T) sim.PlayerRecoveryBootstrap {
	t.Helper()
	g.release(t)
	boot, err := g.p.LoadPlayerBootstrap(t.Context(), g.char)
	if err != nil {
		t.Fatal(err)
	}
	s, err := g.p.engine.EnqueueAddPlayerEntityWithRecovery(t.Context(), boot)
	if err != nil {
		t.Fatal(err)
	}
	g.id = s.ID
	return boot
}

func TestVaultRegistrationAndRecoveryPG(t *testing.T) {
	g := openMarket(t)
	ctx := t.Context()
	action := func(kind sim.ServiceKind, npc sim.EntityID, item int64, claim sim.VaultClaim) (sim.VaultView, error) {
		return g.p.Vault(ctx, sim.ServiceRequest{Actor: g.id, NPC: npc, Kind: kind, Item: item}, claim)
	}
	empty := sim.VaultClaim{}
	v, err := action(sim.VaultList, 2, 0, empty)
	if err != nil || len(v.Roots) != 0 {
		t.Fatal(v, err)
	}
	v, err = action(sim.VaultStore, 2, g.bag, empty)
	if err != nil || len(v.Roots) != 1 || len(v.Contents) != 1 || g.p.saver.TrackedCount() != 2 {
		t.Fatal(v, err, g.p.saver.TrackedCount())
	}
	child := v.Contents[0].Item.ID
	for _, i := range []int64{child, g.bag} {
		if _, err = g.p.saver.Inspect(deathItemKey(i)); !errors.Is(err, sim.ErrAggregateNotTracked) {
			t.Fatal(err)
		}
	}
	claim, ok := v.Claim(g.bag)
	if !ok || claim.Entries[0].Revision != 1 {
		t.Fatal(claim)
	}
	boot := g.reenter(t)
	if len(boot.Contents) != 0 || len(boot.Durable.Items) != 1 || boot.Durable.Items[0].Qty != 474 {
		t.Fatal(boot)
	}
	if _, err = action(sim.VaultRetrieve, 1, g.bag, claim); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	if _, err = g.pool.Exec(ctx, "UPDATE item_instances SET revision=revision+1 WHERE id=$1", child); err != nil {
		t.Fatal(err)
	}
	if _, err = action(sim.VaultRetrieve, 2, g.bag, claim); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	v, err = action(sim.VaultList, 2, 0, empty)
	if err != nil {
		t.Fatal(err)
	}
	claim, _ = v.Claim(g.bag)
	v, err = action(sim.VaultRetrieve, 2, g.bag, claim)
	if err != nil || len(v.Roots) != 0 || g.p.saver.TrackedCount() != 4 {
		t.Fatal(v, err, g.p.saver.TrackedCount())
	}
	for id, rev := range map[int64]int64{g.bag: 2, child: 1, g.coins: 2} {
		if s, err := g.p.saver.Inspect(deathItemKey(id)); err != nil || s.KnownRevision != rev {
			t.Fatal(id, s, err)
		}
	}
	if _, err = action(sim.VaultRetrieve, 2, g.bag, claim); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	boot = g.reenter(t)
	if len(boot.Contents) != 1 || boot.Contents[0].Item.ID != child || boot.Durable.Items[0].Slot != "pack" || boot.Durable.Items[1].Qty != 473 {
		t.Fatal(boot)
	}
	g.release(t)
}

func TestVaultProtectedRetrievalAndFailurePG(t *testing.T) {
	g := openMarket(t)
	ctx := t.Context()
	r := sim.ServiceRequest{Actor: g.id, NPC: 1, Kind: sim.VaultStore, Item: g.bag}
	v, err := g.p.Vault(ctx, r, sim.VaultClaim{})
	if err != nil {
		t.Fatal(err)
	}
	claim, _ := v.Claim(g.bag)
	r.Kind = sim.VaultRetrieve
	if _, err = g.pool.Exec(ctx, "INSERT INTO item_pk_protections(item_id,victim_character_id,expires_at) VALUES ($1,$2,to_timestamp(110))", g.bag, g.char); err != nil {
		t.Fatal(err)
	}
	if _, err = g.p.Vault(ctx, r, claim); !errors.Is(err, sim.ErrActionDenied) || g.p.saver.TrackedCount() != 2 {
		t.Fatal(err, g.p.saver.TrackedCount())
	}
	if _, err = g.pool.Exec(ctx, "DELETE FROM item_pk_protections; ALTER TABLE ledger ADD CONSTRAINT refuse_vault CHECK(kind<>13)"); err != nil {
		t.Fatal(err)
	}
	if _, err = g.p.Vault(ctx, r, claim); !errors.Is(err, sim.ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	g.reenter(t)
	r.Actor = g.id
	if _, err = g.pool.Exec(ctx, "ALTER TABLE ledger DROP CONSTRAINT refuse_vault"); err != nil {
		t.Fatal(err)
	}
	if _, err = g.p.Vault(ctx, r, claim); err != nil {
		t.Fatal(err)
	}
	g.release(t)
}
