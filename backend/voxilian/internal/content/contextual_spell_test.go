package content_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestContextualLearnedSpells(t *testing.T) {
	catalog, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	var ordinary, special, disabled int
	for id := uint16(1); id <= 181; id++ {
		s, ok := catalog.SpellProfile(id)
		if !ok {
			continue
		}
		if !s.Executable() {
			disabled++
			continue
		}
		if !needsSpellSetup(id) {
			ordinary++
			continue
		}
		special++
		t.Run(fmt.Sprintf("%d_%s", id, s.Effect), func(t *testing.T) { exerciseConditional(t, catalog, s, false) })
	}
	if ordinary != 125 || special != 18 || disabled != 7 {
		t.Fatalf("ordinary %d, contextual %d, disabled %d", ordinary, special, disabled)
	}
}

type answerClock chan struct{}

func (a answerClock) NewTicker(time.Duration) sim.Ticker { close(a); return a }
func (answerClock) C() <-chan time.Time                  { return nil }
func (answerClock) Stop()                                {}

// Only the private answer needs a running owner. Freeze ticks during
// admission so no prompt can time out while the test waits to run.
func (clock answerClock) answer(t testing.TB, e *sim.Engine, id sim.EntityID, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	select {
	case <-clock:
	case err := <-done:
		t.Fatal("start owner", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	viewers, err := e.EnqueueChat(ctx, sim.ChatRequest{Speaker: sim.ChatViewer{Entity: id}, Channel: sim.ChatSpeech, Text: text, Viewers: []sim.ChatViewer{{Entity: id}}})
	cancel()
	if runErr := <-done; runErr != nil || err != nil || len(viewers) != 0 {
		t.Fatal("private answer", viewers, runErr, err)
	}
}

type trialRoll uint64

func (r *trialRoll) Uint64() uint64 { return uint64(*r) }

func exerciseConditional(t testing.TB, c *content.Catalog, s sim.SpellProfile, full bool) {
	t.Helper()
	var roll trialRoll
	var bodyID sim.EntityID
	manaDebits := map[sim.EntityID]int{}
	var portal trialPortal
	var death trialDeath
	clock := make(answerClock)
	g := learnedGame(t, c, s, func(d *sim.EngineDeps) {
		d.Clock, d.RNG = clock, &roll
		d.Vitals = sim.PlayerVitalsObserverFunc(func(ev sim.PlayerVitalsEvent) {
			if ev.Before.Mana > ev.After.Mana {
				manaDebits[ev.EntityID] += ev.Before.Mana - ev.After.Mana
			}
		})
		d.WorldEvents = func(ev sim.WorldEvent) {
			if ev.Kind == sim.KindCorpse {
				bodyID = ev.Entity
			}
		}

		d.TravelSites = []world.TravelSite{{Name: "Saltwind"}, {Name: "Bellmarsh", Position: world.Vec3{X: 110}}}
		d.DeathRuntime.Cost = 90
		d.DeathRuntime.Underworld = world.Vec3{X: 512}
		d.DeathRuntime.ReservePortal = func() (sim.PortalOfLifeWorkReservation, error) { return &portal, nil }
		d.DeathRuntime.Reserve = func() (sim.ImmediateDeathWorkReservation, error) { return &death, nil }
	})
	g.prepare = func(p *sim.PlayerRecoveryBootstrap) {
		switch s.ID {
		case 154:
			if p.CharacterID == 1 {
				p.Durable.Flags = sim.FlagSafetyOff
			} else {
				p.Durable.Flags = 0
				p.Vitals.HP = 1
				p.Durable.Items = nil
			}
		case 159:
			p.Durable.Spells = append(p.Durable.Spells, sim.PlayerAbilityState{ID: 116, Ability: 80})
			p.Durable.Items = append(p.Durable.Items, trialItem(989, 1022, 35))
		case 134, 135, 145, 146, 147:
			p.Vitals.Vigor = 200
			if p.Durable.Karma < 0 {
				p.Durable.Karma = -100
			} else {
				p.Durable.Karma = 100
			}
		}
	}
	a := g.add(t, 1, true)
	var target sim.EntityID
	switch s.ID {
	case 31:
		cursed := trialItem(990, 1, 1)
		cursed.Hits, cursed.Slot = 130, "hand"
		cursed.Enchants = []byte(`{"curse":{"until":50000,"power":3}}`)
		g.prepare = func(p *sim.PlayerRecoveryBootstrap) { p.Durable.Items = []sim.PlayerInventoryItemState{cursed} }
		target = g.add(t, 2, false)
	case 37, 40, 72:
		g.expose(t)
		target = a
	case 43, 168:
		scroll := trialItem(992, 4108, 1)
		if s.ID == 168 {
			scroll.ProtoID = 4013
		}
		b := g.add(t, 2, false, scroll)
		ch, err := g.e.BeginItemUse(b, scroll.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = g.e.FinishPlayerChange(ch.Token, sim.ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		if s.ID == 168 {
			target = b
		}
	case 49, 110, 114:
		if s.ID == 110 {
			victim := g.add(t, 2, false)
			corpse := int64(500)
			if err := g.e.PlayerInstallRecoveredPendingDeath(victim, &sim.PendingDeathRuntime{EffectiveCost: 80, DeathTimeSeconds: 950, CorpseID: &corpse}); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.e.InstallGround([]sim.GroundObject{{Kind: sim.KindCorpse, ID: 500, Victim: 2, ExpiresAt: 1550, Position: world.Vec3{X: 1}, WasGood: true}}); err != nil {
			t.Fatal(err)
		}
		target = bodyID
		if body, ok := g.e.GroundObject(target); !ok || body.ID != 500 {
			t.Fatal(body, ok)
		}
		if s.ID == 114 {
			if err := g.e.InstallPopulation(c.Mobs()); err != nil {
				t.Fatal(err)
			}
		}
	case 154:
		victim := g.add(t, 2, false)
		hit, err := g.e.PlayerAttack(a, victim)
		if err != nil || !hit.Killed || !hit.Unlawful || !death.active {
			t.Fatal(hit, err)
		}
		if _, result, err := g.e.PlayerAcceptImmediateDeathCompletion(death.complete); err != nil || result != sim.DeathCompletionApplied {
			t.Fatal(result, err)
		}
		for range 40 {
			g.e.Step()
		}
	case 156:
		g.drop(t, 3)
	case 159, 169:
		// The committed payment opens a private prompt.
	case 134, 135, 145, 146, 147:
		g.circle(t, c, a, clock, manaDebits, full)
		return
	default:
		t.Fatal("missing contextual setup", s.ID)
	}
	g.cast(t, a, target, false)
	switch s.ID {
	case 110:
		if !portal.active {
			t.Fatal("missing portal request")
		}
		p := portal.capture.PendingBefore
		p.PortalUsed, p.EffectiveCost = true, portal.capture.ExpectedEffectiveCost
		if _, err := g.e.PlayerAcceptPortalOfLifeCompletion(sim.PortalOfLifeCompletion{Token: portal.capture.Token, Pending: p}); err != nil {
			t.Fatal(err)
		}
	case 159:
		roll = 99
		clock.answer(t, g.e, a, "Haste")
		if len(g.transfers) != 1 {
			t.Fatal("missing potion")
		}
	case 169:
		clock.answer(t, g.e, a, "Bellmarsh")
	}
	g.resolve(t, a)
}

func (g *spellTrial) expose(t testing.TB) {
	t.Helper()
	x := sim.Exposure{Kind: "palsy", OneIn: 1, Amount: 15, Seconds: 30}
	if g.s.ID == 37 {
		x.Kind, x.Amount = "poison", 2500
	}
	m := sim.MobProfile{ID: 10, Level: 40, Difficulty: 4, Flags: sim.MobAggressive | sim.MobImmobile, MinDamage: 1, MaxDamage: 1, Attack: sim.DamageSignature{Weapon: uint32(sim.ResistWeaponBite)}, Spawns: []sim.SpawnDisc{{Center: world.Vec3{X: -1}, Count: 1, Respawn: 60}}, Exposures: []sim.Exposure{x}}
	if err := g.e.InstallPopulation([]sim.MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		g.e.Step()
		if len(g.events) > 0 {
			break
		}
	}
	if len(g.events) == 0 {
		t.Fatal("missing exposure")
	}
	if err := g.e.RemoveEntity(g.events[0].Source); err != nil {
		t.Fatal(err)
	}
}

func (g *spellTrial) drop(t testing.TB, proto int32) {
	t.Helper()
	it := trialItem(993, proto, 1)
	it.Slot = ""
	if err := g.e.InstallGround([]sim.GroundObject{{Kind: sim.KindGroundItem, ID: it.ID, Item: it, Position: world.Vec3{X: 1}}}); err != nil {
		t.Fatal(err)
	}
}

type trialPortal struct {
	active  bool
	capture sim.PortalOfLifeCapture
}

func (p *trialPortal) PreparePortalOfLifeWork(c sim.PortalOfLifeCapture) error {
	p.capture = c
	return nil
}
func (p *trialPortal) ActivatePortalOfLifeWork() error { p.active = true; return nil }
func (p *trialPortal) CancelPortalOfLifeWork()         { p.active = false }

type trialDeath struct {
	active   bool
	complete sim.ImmediateDeathCompletion
}

func (d *trialDeath) PrepareImmediateDeathWork(c sim.ImmediateDeathCapture, in sim.PlayerVitalsRuntimeInputs) error {
	d.complete = sim.ImmediateDeathCompletion{Token: c.Token, Placement: c.Placement, Vitals: c.Vitals, Durable: c.Durable, RuntimeInputs: in}
	return nil
}
func (d *trialDeath) ActivateImmediateDeathWork() { d.active = true }
func (d *trialDeath) CancelImmediateDeathWork()   { d.active = false }
func (g *spellTrial) circle(t testing.TB, c *content.Catalog, a sim.EntityID, clock answerClock, manaDebits map[sim.EntityID]int, full bool) {
	t.Helper()
	g.drop(t, 3103)
	if g.s.ID == 135 {
		var cows []sim.MobProfile
		for _, m := range c.Mobs() {
			if m.ID == 1009 {
				m.Spawns = nil
				cows = append(cows, m)
			}
		}
		if len(cows) != 1 {
			t.Fatal("missing cow")
		}
		if err := g.e.InstallPopulation(cows); err != nil {
			t.Fatal(err)
		}
	}
	if g.s.ID == 134 {
		g.add(t, 4, false)
	}
	g.cast(t, a, 0, g.s.Target == "equipment")
	if g.s.ID == 134 {
		clock.answer(t, g.e, a, "Witness")
	}
	members := []sim.EntityID{a, g.add(t, 2, true), g.add(t, 3, true)}
	for _, id := range members[1:] {
		g.cast(t, id, 0, false)
	}
	// Regeneration can entirely offset a channel. Count actual debits
	// through the observer so the check is independent of net mana.
	clear(manaDebits)
	for range 60 {
		g.e.Step()
	}
	for _, id := range members {
		if manaDebits[id] != 3 {
			t.Fatal("channel pulses", id, manaDebits, g.events)
		}
	}
	limit := 45000
	if g.s.ID == 135 {
		if !full {
			return
		}
		limit = 15000000
	}
	for range limit {
		g.e.Step()
		if len(g.transfers) != 0 || len(g.events) > 3 {
			break
		}
	}
	g.resolve(t, a)
	g.transfers = nil
	for _, id := range members[1:] {
		g.resolve(t, id)
	}
}

// BenchmarkFullCowChannel runs several days of game time without
// changing mana, charge, power or the threshold. Run with -benchtime=1x.
func BenchmarkFullCowChannel(b *testing.B) {
	c, err := content.Load("../../seed")
	if err != nil {
		b.Fatal(err)
	}
	s, ok := c.SpellProfile(135)
	if !ok {
		b.Fatal("no cow spell")
	}
	for b.Loop() {
		exerciseConditional(b, c, s, true)
	}
}
