package store

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
)

const (
	LedgerBankDeposit int16 = 10 + iota
	LedgerBankWithdraw
	LedgerVaultStore
	LedgerVaultRetrieve
	LedgerVaultFee
	LedgerPurchase
	LedgerCoinDebit
	ServiceBalance
	ServiceVaultList
)

var ErrInvalidService = errors.New("store: invalid or changed NPC service")

// ServiceOrder is resolved by the sim. Lock the same catalog rows at
// settlement time to disallow a stale quote across a seed transaction.
type ServiceOrder struct {
	Kind                                    int16
	CharacterID, ItemID                     int64
	ServiceID, Version                      int32
	Scope                                   string
	Coins, Proto, ProductVersion, Hits, Qty int32
	Listing, Lots                           uint16
	Cost                                    int64
}

func serviceError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidService
	}
	return err
}

func lockService(ctx context.Context, q *gen.Queries, o ServiceOrder, flags int32) error {
	return lockServiceTree(ctx, q, o, flags, nil)
}
func lockServiceTree(ctx context.Context, q *gen.Queries, o ServiceOrder, flags int32, tree *VaultTree) error {
	if o.CharacterID <= 0 || o.Version <= 0 || o.Coins <= 0 || o.Cost < 0 || o.Qty < 0 || o.Qty > math.MaxUint16 {
		return ErrInvalidService
	}
	if o.Kind != LedgerPurchase && (o.Scope != "mainland" && o.Scope != "island" || o.Listing != 0 || o.Lots != 0 || o.Hits != 0) {
		return ErrInvalidService
	}
	ids := []int32{o.Coins, o.Proto}
	if tree != nil {
		ids = append(ids, tree.Root.ProtoID)
		for _, c := range tree.Contents {
			ids = append(ids, c.Item.ProtoID)
		}
	}
	prods, err := q.LockServiceProducts(ctx, ids)
	if err != nil {
		return err
	}
	var coin, product gen.ServiceProduct
	for _, p := range prods {
		if p.ID == o.Coins {
			coin = p
		}
		if p.ID == o.Proto {
			product = p
		}
	}
	if coin.Kind != 0 || coin.Version < 1 || product.Version != o.ProductVersion {
		return ErrInvalidService
	}
	m, err := q.LockServiceNPC(ctx, o.ServiceID)
	if err != nil {
		return serviceError(err)
	}
	var npc struct {
		Role, Bank, Vault string
		Flags             []string
	}
	if m.Version != o.Version || json.Unmarshal(m.Atk, &npc) != nil || flags&2 != 0 && slices.Contains(npc.Flags, "lawful") {
		return ErrInvalidService
	}
	switch o.Kind {
	case LedgerBankDeposit, LedgerBankWithdraw, ServiceBalance:
		if npc.Role != "banker" || npc.Bank != o.Scope || o.Proto != o.Coins || o.ItemID != 0 || (o.Kind == ServiceBalance) != (o.Qty == 0) {
			return ErrInvalidService
		}
		var cost int64
		if o.Kind == LedgerBankDeposit {
			cost = int64(o.Qty)
		}
		if o.Cost != cost {
			return ErrInvalidService
		}
	case LedgerPurchase:
		if npc.Role != "vendor" || o.Scope != "" || o.ItemID != 0 || o.Lots == 0 || o.Listing == 0 || product.Kind == 0 || product.Version < 1 {
			return ErrInvalidService
		}
		var base struct{ Hits int32 }
		if json.Unmarshal(product.Base, &base) != nil || base.Hits != o.Hits || o.Hits < 0 {
			return ErrInvalidService
		}
		l, err := q.LockServiceListing(ctx, gen.LockServiceListingParams{VendorID: m.ID, Listing: int32(o.Listing)})
		if err != nil {
			return serviceError(err)
		}
		if l.ItemProto != o.Proto || l.Qty < 1 || l.Price < 1 || l.Price > math.MaxUint32 || int64(l.Qty)*int64(o.Lots) != int64(o.Qty) || l.Price*int64(o.Lots) != o.Cost {
			return ErrInvalidService
		}
	case LedgerVaultStore, LedgerVaultRetrieve, ServiceVaultList:
		if npc.Role != "banker" || npc.Vault != o.Scope || o.Qty != 0 || o.Proto != 0 || o.ProductVersion != 0 || o.ItemID < 0 || (o.Kind == ServiceVaultList) != (o.ItemID == 0) {
			return ErrInvalidService
		}
		if tree != nil && !tree.validFee(o, prods) {
			return ErrInvalidService
		}
		if o.Kind == ServiceVaultList && o.Cost != 0 {
			return ErrInvalidService
		}
	default:
		return ErrInvalidService
	}
	return nil
}

// OpenBank is called after owner admission. Concurrent first visits must
// converge on the same row without resetting any existing balance. Read
// in a new statement after ON CONFLICT so a concurrent insert is visible.
func (s *PGStore) OpenBank(ctx context.Context, o ServiceOrder) (BankSnapshot, error) {
	if o.Kind != LedgerBankDeposit && o.Kind != LedgerBankWithdraw && o.Kind != ServiceBalance {
		return BankSnapshot{}, ErrInvalidService
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BankSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	q := gen.New(tx)
	flags, err := q.LockServiceCustomer(ctx, o.CharacterID)
	if err != nil {
		return BankSnapshot{}, serviceError(err)
	}
	if err := lockService(ctx, q, o, flags); err != nil {
		return BankSnapshot{}, err
	}
	if err := q.EnsureBank(ctx, gen.EnsureBankParams{CharacterID: o.CharacterID, System: o.Scope}); err != nil {
		return BankSnapshot{}, err
	}
	b, err := q.GetBank(ctx, gen.GetBankParams{CharacterID: o.CharacterID, System: o.Scope})
	if err != nil {
		return BankSnapshot{}, err
	}
	if b.Balance < 0 || b.Revision < 0 {
		return BankSnapshot{}, ErrInvalidService
	}
	if err = tx.Commit(ctx); err != nil {
		return BankSnapshot{}, err
	}
	return BankSnapshot{CharacterID: b.CharacterID, System: b.System, ExpectedRevision: b.Revision, Balance: b.Balance}, nil
}
