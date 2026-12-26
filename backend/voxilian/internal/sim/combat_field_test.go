package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func fieldProfile(effect string, id uint16) SpellProfile {
	s := restoreProfile(effect, id)
	s.Target, s.Range = "room", 20
	return s
}

func TestTruceRejectsAndRestoresMobCombat(t *testing.T) {
	s := fieldProfile("truce", 26)
	for _, flags := range []world.VolumeFlags{world.Arena, world.NoCombat, world.NoMobCombat, world.NoPK} {
		e, a, _ := spellPair(t, EngineDeps{Collision: openCollision{flags}}, s)
		if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
			t.Fatal(flags, err)
		}
	}
	e, a, b := spellPair(t, EngineDeps{}, s)
	if err := e.InstallPopulation([]MobProfile{creature(13, -2)}); err != nil {
		t.Fatal(err)
	}
	p, _ := e.registry.lookup(a)
	m, _ := e.registry.lookup(3)
	payNow(t, e, a, a, s.ID)
	if _, err := e.PlayerAttack(b, 3); !errors.Is(err, ErrActionDenied) || e.canPursue(m, p) {
		t.Fatal(err)
	}
	if _, err := e.PlayerAttack(a, b); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 619)
	if e.canPursue(m, p) {
		t.Fatal("expired early")
	}
	e.Step()
	if !e.canPursue(m, p) {
		t.Fatal("combat not restored")
	}
}

func TestTruceGuardedPlayerWindow(t *testing.T) {
	s := fieldProfile("truce", 26)
	e, a, b := spellPair(t, EngineDeps{}, s)
	p, _ := e.registry.lookup(a)
	if _, err := e.PlayerAttack(b, a); err != nil {
		t.Fatal(err)
	}
	p.durable.Flags = 0
	p.vitals.BaseMaxHP = 25
	if _, err := e.BeginCast(a, a, 26); !errors.Is(err, ErrActionDenied) {
		t.Fatal("shielded aggressor", err)
	}
	e.elapsedTicks += 15 * 60 * 20
	steps(t, e, 40)
	payNow(t, e, a, a, s.ID)
}

func TestCombatFieldSwingBonuses(t *testing.T) {
	for _, karma := range []int32{-1, 0, 20} {
		run := func(buff bool) AttackResult {
			f := fieldProfile("forces_of_light", 27)
			k := fieldProfile("killing_fields", 39)
			k.School = 3
			e, a, b := spellPair(t, EngineDeps{}, f, k)
			p, _ := e.registry.lookup(a)
			q, _ := e.registry.lookup(b)
			if buff {
				payNow(t, e, a, a, 27)
				payNow(t, e, b, b, 39)
				light, kill := e.roomAt(p, f.Effect), e.roomAt(q, k.Effect)
				if light == nil || kill == nil || light.duration != 90*20 || kill.duration != 101*20 {
					t.Fatal(light, kill)
				}
			}
			q.durable.Karma = karma
			out, err := e.PlayerAttack(b, a)
			if err != nil || !out.Hit.Landed {
				t.Fatal(err, out)
			}
			return out
		}
		base, got := run(false), run(true)
		want := base.Offense
		if karma > 0 {
			want += 92
		}
		if got.Offense != want || got.Raw != base.Raw+2 {
			t.Fatal(karma, base, got)
		}
	}
}
