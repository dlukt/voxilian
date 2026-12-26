package persist

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestSchoolPotionsPG(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pool, _ := openPG(t)
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Seed(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	acct, err := st.EnsureAccount(ctx, "forgetter", nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := sim.NewPlayerVitals(25)
	v.HP, v.MaxHP, v.BaseMaxHP = 40, 40, 40
	raw, _ := json.Marshal(v)
	cid, err := st.CreateCharacter(ctx, store.NewCharacter{AccountID: acct, Name: "Hyssop", Hometown: "Saltwind", Might: 25, Agility: 25, Intellect: 25, Aim: 25, Stamina: 25, Mysticism: 25, Face: []byte("{}"), Vitals: raw, Advancement: []byte(`{"other":17}`),
		Spells: []store.NewCharacterAbility{{ID: 2, Ability: 41}, {ID: 32, Ability: 20}}, Skills: []store.NewCharacterAbility{{ID: 421, Ability: 80}, {ID: 452, Ability: 9}},
		Items: []store.NewCharacterItem{{ProtoID: 7001, Qty: 1, Slot: "pack"}, {ProtoID: 7005, Qty: 1, Slot: "pack"}, {ProtoID: 7007, Qty: 1, Slot: "pack"}}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{Clock: captureTestClock{}, RNG: &captureTestRNG{}, Collision: captureTestCollision{}, RunGate: captureTestRunGate{}, Progression: sim.Progression{Lookup: c.Ability, ForgetSchool: c.ForgetSchool}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPlayers(st, e, mustSaverForPersist(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := p.LoadPlayerBootstrap(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	s, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for {
		_, err = e.EnqueuePlayerView(ctx, s.ID)
		if !errors.Is(err, sim.ErrEngineNotRunning) {
			break
		}
		runtime.Gosched()
	}
	if err != nil {
		t.Fatal(err)
	}
	use := func(n int, foodOnly bool) error { return p.UseItem(ctx, s.ID, boot.Durable.Items[n].ID, foodOnly) }
	if err = use(0, true); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatal(err)
	}
	if err = use(1, false); !errors.Is(err, sim.ErrActionDenied) {
		t.Fatalf("free Blink must survive: %v", err)
	}
	for _, n := range []int{0, 2} {
		if err := use(n, false); !errors.Is(err, sim.ErrConfirmPotion) {
			t.Fatal(err)
		}
		before, err := st.LoadPlayerBootstrapRecovery(ctx, cid)
		if err != nil || len(before.Items) != 3-n/2 {
			t.Fatalf("warning consumed potion %+v %v", before, err)
		}
		if err := use(n, false); err != nil {
			t.Fatal(err)
		}
	}
	if err = e.EnqueueRemoveEntity(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if err = p.Release(ctx, cid); err != nil {
		t.Fatal(err)
	}
	after, err := LoadPlayerBootstrap(ctx, st, cid)
	if err != nil || len(after.Durable.Skills) != 0 || len(after.Durable.Spells) != 1 || after.Durable.Spells[0].ID != 32 || len(after.Durable.Items) != 1 || after.Durable.Items[0].ProtoID != 7005 || after.Vitals.HP != 40 || after.Vitals.BaseMaxHP != 37 || after.Vitals.MaxHP != 37 {
		t.Fatalf("recovered %+v %v", after, err)
	}
}
