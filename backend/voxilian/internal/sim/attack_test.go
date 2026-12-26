package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestLiveAttackLethalDisposition(t *testing.T) {
	for _, mode := range []string{"busy", "prepare refused", "blocked", "safe", "arena", "normal", "cheap", "nonlethal", "miss"} {
		t.Run(mode, func(t *testing.T) {
			flags := world.KillZone
			roll := uint64(0)
			switch mode {
			case "arena":
				flags = world.Arena
			case "safe":
				flags |= world.SafeDeath
			case "cheap":
				flags |= world.NewbieArea
			case "miss":
				roll = 99
			}
			var events []CombatEvent
			var r *fakeDeathReservation
			var reserves int
			now := int64(1000)
			if mode == "blocked" {
				now = 1
			}
			obs := &vitalsRecorder{}
			e := mustEngine(t, 20, EngineDeps{
				RNG: &scriptRNG{vals: []uint64{roll, 3}}, Clock: newManualClock(), Vitals: obs,
				Collision:    &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return flags }},
				CombatEvents: func(ev CombatEvent) { events = append(events, ev) },
				DeathRuntime: DeathRuntime{Cost: 90, NowSeconds: func() int64 { return now }, Underworld: world.Vec3{X: 512}, Home: world.Vec3{X: 3},
					Reserve: func() (ImmediateDeathWorkReservation, error) {
						reserves++
						if mode == "busy" {
							return nil, ErrPlayerBusy
						}
						return r, nil
					}},
			})
			a := fighter(t, e, 1, world.Vec3{}, 20, PlayerDurableState{})
			b := fighter(t, e, 2, world.Vec3{X: 1}, 20, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(1, "pack")}})
			r = newFakeReservation(e, b)
			if mode == "prepare refused" {
				r.prepareErr = ErrPlayerBusy
			}
			hp := 3
			if mode == "nonlethal" {
				hp = 20
			}
			if _, _, err := e.PlayerLoseHealth(b, 20-hp, false); err != nil {
				t.Fatal(err)
			}
			obs.events = nil
			out, err := e.PlayerAttack(a, b)
			v, _, _ := e.PlayerVitalsOf(b)
			life, _, _ := e.PlayerLifeStateOf(b)
			switch mode {
			case "busy", "prepare refused", "blocked":
				if err == nil || v.HP != hp || life != PlayerLifeAlive || len(events) != 0 || r.activateCalls != 0 {
					t.Fatalf("failure: %+v %v HP %d life %v events %+v", out, err, v.HP, life, events)
				}
				if last, _, _ := e.PlayerLastDeathSecondsOf(b); last != 0 {
					t.Fatal("failed admission stamped death")
				}
				for _, ev := range obs.events {
					if ev.EntityID == b {
						t.Fatal("published speculative HP")
					}
				}
				return
			case "safe", "arena":
				if v.HP != 1 || life != PlayerLifeAlive || r.activateCalls != 0 || r.cancelCalls != 1 || out.Killed || out.Applied != 2 {
					t.Fatalf("avoided: %+v hp %d %v", out, v.HP, err)
				}
			case "miss", "nonlethal":
				if reserves != 0 || out.Killed || v.HP != hp-out.Applied || out.Applied != map[string]int{"miss": 0, "nonlethal": 4}[mode] {
					t.Fatalf("swing %+v hp=%d reserves=%d", out, v.HP, reserves)
				}
			default:
				if !out.Killed || out.Applied != 3 || life != PlayerLifeDeathPersisting || r.activateCalls != 1 || r.prepareCalls != 1 {
					t.Fatalf("lethal %+v %v hp %d life %v", out, err, v.HP, life)
				}
				c := r.gotCapture
				if c.Killer.CharacterID != 1 || c.DeathPosition.X != 1 || c.Token.EntityID != b {
					t.Fatalf("capture %+v", c)
				}
				if mode == "normal" && (len(c.AffectedItems) != 1 || len(c.Durable.Items) != 0 || c.Placement.X != 512 || c.Disposition.DeathCost != 90) {
					t.Fatalf("normal %+v", c)
				}
				if mode == "cheap" && (len(c.AffectedItems) != 0 || c.Placement.X != 3 || c.Disposition.DeathCost != 0) {
					t.Fatalf("cheap %+v", c)
				}
				done := ImmediateDeathCompletion{Token: c.Token, Placement: c.Placement, Vitals: c.Vitals, Durable: c.Durable, RuntimeInputs: r.gotInputs}
				if _, d, err := e.PlayerAcceptImmediateDeathCompletion(done); err != nil || d != DeathCompletionApplied {
					t.Fatal(d, err)
				}
				if _, d, err := e.PlayerAcceptImmediateDeathCompletion(done); err != nil || d != DeathCompletionDuplicate {
					t.Fatal(d, err)
				}
				if _, err := e.PlayerAttack(b, a); !errors.Is(err, ErrPlayerNotAlive) {
					t.Fatal(err)
				}
			}
			if err != nil || len(events) != 1 || events[0].Amount != out.Applied || events[0].Target != b {
				t.Fatalf("unexpected result %+v %v events %+v", out, err, events)
			}
		})
	}
}
