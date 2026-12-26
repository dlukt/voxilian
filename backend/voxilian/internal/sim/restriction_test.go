package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func silenceProfile() SpellProfile {
	return SpellProfile{ID: 163, School: 2, Level: 3, Target: "room", Range: 20, Mana: 4, Effect: "silence", Harmful: true, Outlaw: true, Drain: 10, DrainMS: 1000}
}
func spellbaneProfile() SpellProfile {
	s := songProfile("spellbane", 120, 8)
	s.Harmful = true
	return s
}

func TestSilenceOrSpellbaneInterruptsPaidCast(t *testing.T) {
	for _, s := range []SpellProfile{silenceProfile(), spellbaneProfile()} {
		t.Run(s.Effect, func(t *testing.T) {
			focus := restoreProfile("mana_focus", 7)
			focus.CastMS = 500
			var events []CombatEvent
			e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }}, s, focus)
			p, _ := e.registry.lookup(a)
			q, _ := e.registry.lookup(b)
			p.durable.Karma = -30
			p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
			plan, err := e.BeginCast(b, b, 7)
			if err != nil || !plan.Roll.Success || plan.TranceTicks == 0 {
				t.Fatal(plan, err)
			}
			if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
				t.Fatal(err)
			}
			paid := q.vitals.Mana
			payNow(t, e, a, a, s.ID)
			if e.channel(a) == nil {
				t.Fatal("no channel")
			}
			events = nil
			steps(t, e, int(plan.TranceTicks))
			if len(events) != 1 || events[0].Effect != EffectInterrupted || events[0].Target != b || q.trance != nil || q.vitals.Mana != paid || q.condition("mana_focus", e.CurrentTick()) != nil {
				t.Fatal(events, q.vitals, paid)
			}
		})
	}
}

func TestSilenceCoverageAndPhysicalAttack(t *testing.T) {
	s := silenceProfile()
	focus := restoreProfile("mana_focus", 7)
	e, a, b := spellPair(t, EngineDeps{}, s, focus)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Karma = -30
	payNow(t, e, a, a, 163)
	if _, err := e.PlayerAttack(a, b); err != nil || e.channel(a) == nil {
		t.Fatal(err)
	}
	before := q.vitals
	if _, err := e.BeginCast(b, b, 7); !errors.Is(err, ErrActionDenied) || q.vitals != before || q.change != nil {
		t.Fatal(err)
	}
	if _, err := e.spellTarget(p, p, focus, 99); !errors.Is(err, ErrActionDenied) {
		t.Fatal("caster", err)
	}
	e.collision = &fakeCollision{flags: func(x world.Vec3) world.VolumeFlags {
		if x.X < 0 {
			return world.NoPK
		}
		return 0
	}}
	if _, err := e.spellTarget(q, q, focus, 1); err != nil {
		t.Fatal("protected", err)
	}
	before = p.vitals
	steps(t, e, 20)
	if p.vitals.Mana != before.Mana-10 {
		t.Fatal(before, p.vitals)
	}
	if _, _, err := e.PlayerLoseHealth(a, 1, false); err != nil || e.channel(a) != nil {
		t.Fatal("damage", err)
	}
}

func TestSilenceRestrictionsAndOutlawCommit(t *testing.T) {
	for _, tc := range []struct {
		flags  world.VolumeFlags
		player int32
		reject bool
	}{
		{world.NoPK, FlagSafetyOff, true}, {world.NoCombat, FlagSafetyOff, true}, {world.Arena, FlagSafetyOff, true},
		{0, 0, true}, {0, FlagSafetyOff, false}, {world.KillZone, 0, false},
	} {
		e, a, _ := spellPair(t, EngineDeps{Collision: openCollision{tc.flags}}, silenceProfile())
		p, _ := e.registry.lookup(a)
		p.durable.Karma = -30
		p.durable.Flags = tc.player
		plan, err := e.BeginCast(a, a, 163)
		if tc.reject {
			if !errors.Is(err, ErrActionDenied) || p.change != nil {
				t.Fatal(tc, err)
			}
			continue
		}
		if err != nil || p.durable.Flags != tc.player {
			t.Fatal(tc, err)
		}
		if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil || (p.durable.Flags&FlagOutlaw != 0) != (tc.flags == 0) {
			t.Fatal(tc, err, p.durable.Flags)
		}
	}
}

func TestSilenceMayBreakSongAndSpellbaneUsesPower(t *testing.T) {
	for _, s := range []SpellProfile{spellbaneProfile(), songProfile("invigorate", 175, 1)} {
		e, a, b := spellPair(t, EngineDeps{}, s, silenceProfile())
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
		q.durable.Karma = -30
		payNow(t, e, a, a, s.ID)
		old := e.songAt(q)
		if old == nil || old.power != 63 {
			t.Fatal(old)
		}
		if s.ID == 120 {
			if _, err := e.BeginCast(b, b, 163); !errors.Is(err, ErrActionDenied) {
				t.Fatal(err)
			}
			if _, err := e.spellTarget(q, q, silenceProfile(), 63); err != nil {
				t.Fatal("tie", err)
			}
			continue
		}
		payNow(t, e, b, b, 163)
		if !old.ended || e.songAt(p) != nil || e.channel(b) == nil {
			t.Fatal(old)
		}
	}
}
