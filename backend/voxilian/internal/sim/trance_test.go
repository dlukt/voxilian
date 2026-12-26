package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestCommittedTranceLifetime(t *testing.T) {
	for _, mode := range []string{"complete", "instant", "rest", "moved", "damage", "target gone", "out of range", "disconnect", "aborted", "failed"} {
		t.Run(mode, func(t *testing.T) {
			s := healingSpell()
			s.Reagents = nil
			if mode == "instant" {
				s.CastMS = 0
			}
			var roll uint64
			if mode == "failed" {
				roll = 99
			}
			e, id := casterFixture(t, roll, s)
			var events []CombatEvent
			e.combatEvents = func(ev CombatEvent) { events = append(events, ev) }
			target := fighter(t, e, 2, world.Vec3{X: 1}, 40, PlayerDurableState{})
			if _, _, err := e.PlayerLoseHealth(target, 10, false); err != nil {
				t.Fatal(err)
			}
			plan, err := e.BeginCast(id, target, s.ID)
			if err != nil {
				t.Fatal(err)
			}
			steps(t, e, 20)
			if len(events) > 0 {
				t.Fatal("uncommitted spell event")
			}
			outcome := ChangeCommitted
			if mode == "aborted" {
				outcome = ChangeAborted
			}
			view, err := e.FinishPlayerChange(plan.Change.Token, outcome)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.FinishPlayerChange(plan.Change.Token, outcome); !errors.Is(err, ErrStaleChange) {
				t.Fatalf("double completion: %v", err)
			}
			if mode == "aborted" {
				if len(events) != 0 || view.Status.Vitals.Mana != 20 {
					t.Fatalf("aborted: %+v %+v", events, view)
				}
				return
			}
			if mode == "failed" {
				if len(events) != 1 || events[0].Effect != EffectCastFailed || view.Status.Vitals.Mana != 18 {
					t.Fatalf("failed: %+v %+v", events, view)
				}
				return
			}
			if view.Status.Vitals.Mana != 15 || len(events) == 0 || events[0].Effect != EffectCastStarted {
				t.Fatalf("start: %+v %+v", events, view)
			}
			switch mode {
			case "rest":
				err = e.PlayerStartResting(id)
			case "moved":
				submitMove(t, e, id, 1, MoveDirForward, 0, 0)
			case "damage":
				_, _, err = e.PlayerLoseHealth(id, 1, false)
			case "target gone":
				err = e.RemoveEntity(target)
			case "disconnect":
				err = e.RemoveEntity(id)
			case "out of range":
				err = e.SetPosition(target, world.Vec3{X: 12})
			case "complete":
				steps(t, e, 12)
				if len(events) != 1 {
					t.Fatalf("early resolution %+v", events)
				}
				e.Step()
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "complete" || mode == "instant" {
				v, _, _ := e.PlayerVitalsOf(target)
				// A neutral recipient gains 1 + (42+1)/20.
				if v.HP != 33 || len(events) != 2 || events[1].Effect != EffectHeal || events[1].Target != target {
					t.Fatalf("healing %+v events %+v", v, events)
				}
			}
			steps(t, e, 14)
			if len(events) != 2 {
				t.Fatalf("events %+v", events)
			}
			if mode != "complete" && mode != "instant" && events[1].Effect != EffectInterrupted {
				t.Fatalf("missing interrupt %+v", events)
			}
			if mode != "disconnect" {
				v, _, _ := e.PlayerVitalsOf(id)
				if v.Mana != 15 {
					t.Fatalf("refund or double pay: %+v", v)
				}
			}
		})
	}
}
