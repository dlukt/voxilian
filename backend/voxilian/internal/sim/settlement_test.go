package sim

import (
	"errors"
	"math"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestSettlementConservationAndIsolation(t *testing.T) {
	e, id := market(t)
	bank := BankAccount{Owner: 7, System: "mainland", Balance: 5}
	q, err := e.Quote(ServiceRequest{Kind: BankDeposit, Actor: id, NPC: 1, Qty: 501})
	if err != nil {
		t.Fatal(err)
	}
	var updates []PlayerView
	e.refresh = func(v PlayerView) { updates = append(updates, v) }
	s, err := e.BeginSettlement(q, bank)
	if err != nil || s.Balance != 506 || len(s.Change.Debits) != 2 || s.Change.After.direct(8).Qty != 49 || s.Change.After.direct(7) != nil {
		t.Fatal(s, err)
	}
	if _, err = e.PlayerView(id); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(s.Change.Token, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatal(err)
	}
	if _, err = e.FinishSettlement(s.Change.Token, 0, ChangeAborted); err != nil || len(updates) != 0 {
		t.Fatal(err, updates)
	}
	v, _ := e.PlayerView(id)
	if v.direct(8).Qty != 500 || v.direct(7).Qty != 50 {
		t.Fatal(v)
	}
	other, err := e.BeginSettlement(q, bank)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishSettlement(s.Change.Token, 0, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatal(err)
	}
	other.Change.After.direct(8).Qty = 9000
	v, err = e.FinishSettlement(other.Change.Token, 0, ChangeCommitted)
	if err != nil || v.direct(8).Qty != 49 || v.direct(7) != nil || len(updates) != 1 {
		t.Fatal(v, err)
	}
	bank.Balance = other.Balance
	q, err = e.Quote(ServiceRequest{Kind: BankWithdraw, Actor: id, NPC: 1, Qty: 506})
	if err != nil {
		t.Fatal(err)
	}
	s, err = e.BeginSettlement(q, bank)
	if err != nil || s.Balance != 0 || len(s.Change.Debits) != 0 {
		t.Fatal(s, err)
	}
	v, err = e.FinishSettlement(s.Change.Token, 77, ChangeCommitted)
	if err != nil || len(updates) != 2 || v.direct(77).Qty != 506 || v.direct(77).ProtoID != 2 || v.direct(77).Slot != "pack" || v.direct(8).Qty != 49 {
		t.Fatal(v, err)
	}
	if _, err = e.FinishSettlement(s.Change.Token, 78, ChangeCommitted); !errors.Is(err, ErrStaleChange) {
		t.Fatal(err)
	}
}

func TestSettlementAdmission(t *testing.T) {
	e, id := market(t)
	q, _ := e.Quote(ServiceRequest{Kind: BankDeposit, Actor: id, NPC: 1, Qty: 550})
	for _, b := range []BankAccount{{7, "island", 1}, {8, "mainland", 1}, {7, "mainland", -1}, {7, "mainland", math.MaxInt64 - 549}} {
		if _, err := e.BeginSettlement(q, b); err == nil {
			t.Fatal(b)
		}
	}
	b := BankAccount{7, "mainland", 0}
	bad := q
	bad.Cost = 0
	if _, err := e.BeginSettlement(bad, b); err == nil {
		t.Fatal("altered cost")
	}
	for _, req := range []ServiceRequest{
		{Kind: BankWithdraw, NPC: 1, Actor: id, Qty: 1},
		{Kind: BankBalance, NPC: 1, Actor: id},
		{Kind: BankDeposit, NPC: 1, Actor: id, Qty: 551},
		{Kind: VaultList, NPC: 1, Actor: id},
	} {
		r, err := e.Quote(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.BeginSettlement(r, b); err == nil {
			t.Fatal(req)
		}
	}
	if err := e.SetPosition(1, world.Vec3{X: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.BeginSettlement(q, b); err == nil {
		t.Fatal("moved out of range")
	}
}

func TestSettlementPackAndReceipt(t *testing.T) {
	e, id := market(t)
	p, _ := e.registry.lookup(id)
	for i := len(p.durable.Items); i < InventoryLimit; i++ {
		p.durable.Items = append(p.durable.Items, reagentStack(int64(i)+100, 9, 1))
	}
	w, _ := e.Quote(ServiceRequest{Kind: BankWithdraw, NPC: 1, Actor: id, Qty: 5})
	if _, err := e.BeginSettlement(w, BankAccount{7, "mainland", 5}); err == nil {
		t.Fatal("overfilled")
	}
	q, _ := e.Quote(ServiceRequest{Kind: Purchase, Actor: id, NPC: 2, Listing: 7, Qty: 2})
	s, err := e.BeginSettlement(q, BankAccount{})
	if err != nil || inventorySpace(s.Change.After) != 1 {
		t.Fatal(s, err)
	}
	s.Quote.Qty = 20000
	v, err := e.FinishSettlement(s.Change.Token, 10000, ChangeCommitted)
	if err != nil || v.direct(10000).Qty != 10 || v.direct(10000).Hits != 15 || string(v.direct(10000).Enchants) != "{}" || v.direct(8).Qty != 350 || inventorySpace(v) != 0 {
		t.Fatal(v, err)
	}
	if _, err = e.BeginSettlement(q, BankAccount{}); err == nil {
		t.Fatal("second purchase without space")
	}
	for _, bad := range []int64{0, -1, 7, 8} {
		e, id := market(t)
		r, _ := e.Quote(ServiceRequest{Kind: Purchase, Actor: id, NPC: 2, Listing: 7, Qty: 2})
		s, err := e.BeginSettlement(r, BankAccount{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.FinishSettlement(s.Change.Token, bad, ChangeCommitted); !errors.Is(err, ErrPlayerRecoveryRequired) {
			t.Fatal(bad, err)
		}
		if _, err = e.PlayerView(id); !errors.Is(err, ErrPlayerRecoveryRequired) {
			t.Fatal(err)
		}
	}
}
