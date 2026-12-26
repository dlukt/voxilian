package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"math"
	"testing"
)

func channelCast(key string, drain, interval int) *pendingCast {
	c := areaCast(key, 42)
	c.spell.Drain, c.spell.DrainMS = drain, interval
	return c
}

func TestChannelPaymentsAndFinalInterval(t *testing.T) {
	var events []CombatEvent
	e, a, b := spellPair(t, EngineDeps{CombatEvents: func(ev CombatEvent) { events = append(events, ev) }})
	e.tick.Store(math.MaxUint32 - 10)
	p, _ := e.registry.lookup(a)
	other, _ := e.registry.lookup(b)
	c := channelCast("performance", 8, 1000)
	area, err := e.startChannel(p, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.startChannel(p, channelCast("other", 1, 1000)); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		n, mana int
		active  bool
	}{{19, 20, true}, {1, 12, true}, {19, 12, true}, {1, 4, true}, {19, 4, true}, {1, 4, false}, {21, 4, false}} {
		steps(t, e, tc.n)
		if p.vitals.Mana != tc.mana || (e.roomAt(other, "performance") == area) != tc.active {
			t.Fatal(tc, p.vitals, area)
		}
	}
	if len(events) != 2 || events[0].Effect != EffectCastResolved || events[1].Effect != EffectInterrupted {
		t.Fatal(events)
	}
}
func TestChannelSuspendsAtPaymentBarrier(t *testing.T) {
	for _, outcome := range []ChangeOutcome{ChangeCommitted, ChangeAborted, ChangeUncertain} {
		e, a, b := spellPair(t, EngineDeps{})
		p, _ := e.registry.lookup(a)
		other, _ := e.registry.lookup(b)
		area, err := e.startChannel(p, channelCast("performance", 3, 1000))
		if err != nil {
			t.Fatal(err)
		}
		after := p.view()
		after.Status.Vitals.Mana = 16
		ch, err := p.holdChange(after, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		steps(t, e, 70)
		if e.roomAt(other, "performance") != nil || p.vitals.Mana != 20 || p.change.after.Status.Vitals.Mana != 16 {
			t.Fatal(p.vitals, p.change)
		}
		_, err = e.FinishPlayerChange(ch.Token, outcome)
		e.Step()
		if outcome == ChangeUncertain {
			if !errors.Is(err, ErrPlayerRecoveryRequired) || !area.ended {
				t.Fatal(err, area)
			}
			continue
		}
		want := 17
		if outcome == ChangeCommitted {
			want = 13
		}
		if err != nil || p.vitals.Mana != want || e.roomAt(other, "performance") != area {
			t.Fatal(err, p.vitals, area)
		}
		steps(t, e, 19)
		if p.vitals.Mana != want {
			t.Fatal("catch-up charge")
		}
	}
}

func TestChannelInterruptions(t *testing.T) {
	for _, action := range []string{"damage", "move", "rest", "attack", "forbidden", "relocated", "exit", "death", "cast"} {
		t.Run(action, func(t *testing.T) {
			e, a, b := spellPair(t, EngineDeps{}, restoreProfile("deflect", 138))
			p, _ := e.registry.lookup(a)
			area, err := e.startChannel(p, channelCast("performance", 3, 5000))
			if err != nil {
				t.Fatal(err)
			}
			switch action {
			case "damage":
				_, _, err = e.PlayerLoseHealth(a, 1, false)
			case "move":
				_, err = e.SubmitMove(a, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward})
			case "rest":
				err = e.PlayerStartResting(a)
			case "attack":
				_, err = e.PlayerAttack(a, b)
			case "forbidden":
				e.collision = conditionGround(world.NoMagic)
			case "relocated":
				err = e.relocate(p, world.Vec3{X: 40})
			case "exit":
				err = e.RemoveEntity(a)
			case "death":
				err = e.PlayerQuiesceForDeath(a)
			case "cast":
				payNow(t, e, a, a, 138)
			}
			e.Step()
			if err != nil || !area.ended || len(e.areas.cells) != 0 {
				t.Fatal(err, area)
			}
		})
	}
}
