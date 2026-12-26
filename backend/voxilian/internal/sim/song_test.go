package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func songProfile(effect string, id uint16, drain int) SpellProfile {
	return SpellProfile{ID: id, School: 6, Level: 1, Effect: effect, Target: "room", Range: 20, Drain: drain, DrainMS: 5000, Mana: 4}
}
func TestSongInstrumentAndVolume(t *testing.T) {
	s := songProfile("restorate", 176, 3)
	e, a, b := spellPair(t, EngineDeps{}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	if _, err := e.BeginCast(a, a, s.ID); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	steps(t, e, 40)
	p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
	q.durable.Items = []PlayerInventoryItemState{reagentStack(2, 3055, 1)}
	payNow(t, e, a, a, s.ID)
	old := e.songAt(q)
	if old == nil || old.source != a || old.power != 63 || old.amount != 37 {
		t.Fatal(old)
	}
	before := q.vitals
	if _, err := e.BeginCast(b, b, s.ID); !errors.Is(err, ErrActionDenied) || q.vitals != before || old.ended {
		t.Fatal(err, old)
	}
	steps(t, e, 40)
	q.durable.Items = append(q.durable.Items, reagentStack(3, 3052, 1))
	payNow(t, e, b, b, s.ID)
	next := e.songAt(p)
	if !old.ended || next == nil || next.source != b || next.power != 73 || next.amount != 43 {
		t.Fatal(old, next)
	}
	q.durable.Items = nil
	e.Step()
	if !next.ended {
		t.Fatal("no instrument")
	}
}
func TestRestorativeSongsUseFireTimePower(t *testing.T) {
	for _, tc := range []struct {
		effect string
		id     uint16
		drain  int
	}{{"restorate", 176, 3}, {"rejuvenate", 177, 8}, {"invigorate", 175, 1}} {
		t.Run(tc.effect, func(t *testing.T) {
			s := songProfile(tc.effect, tc.id, tc.drain)
			e, a := casterFixture(t, 0, s, reagentStack(1, 3055, 1))
			b := fighter(t, e, 2, world.Vec3{X: -20}, 40, PlayerDurableState{})
			p, _ := e.registry.lookup(b)
			if _, _, err := e.PlayerLoseHealth(b, 4, false); err != nil {
				t.Fatal(err)
			}
			if _, _, err := e.PlayerLoseMana(b, 6); err != nil {
				t.Fatal(err)
			}
			if err := e.PlayerStartResting(b); err != nil {
				t.Fatal(err)
			}
			due := [3]uint32{p.healthDue, p.manaDue, p.restDue}
			payNow(t, e, a, a, s.ID)
			if due != ([3]uint32{p.healthDue, p.manaDue, p.restDue}) {
				t.Fatal("deadline reset")
			}
			p.healthDue, p.manaDue, p.restDue = 1, 1, 1
			e.Step()
			var ms int
			var got uint32
			switch s.Effect {
			case "restorate":
				ms, _ = HealthRegenIntervalMs(p.vitals.Vigor, 25, 40, 0, 63)
				got = p.healthDue
			case "rejuvenate":
				ms, _ = ManaRegenIntervalMs(p.vitals.Mana, p.vitals.MaxMana, p.vitals.Vigor, 25, 0, 63, 0)
				got = p.manaDue
			case "invigorate":
				ms, _ = RestIntervalMs(25, 63)
				got = p.restDue
			}
			ticks, _ := CastTicks(ms, 20)
			if got != 1+uint32(ticks) {
				t.Fatal(got, ticks, p.vitals)
			}
			if err := e.relocate(p, world.Vec3{X: -20.01}); err != nil {
				t.Fatal(err)
			}
			if e.songPower(p, s.Effect, 17) != 17 {
				t.Fatal("song leaked across radius")
			}
		})
	}
}

func TestOverlappingSongsUseOneWinner(t *testing.T) {
	slow := songProfile("invigorate", 175, 1)
	fast := songProfile("rejuvenate", 177, 8)
	e, a, b := spellPair(t, EngineDeps{}, slow, fast)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3052, 1)}
	q.durable.Items = []PlayerInventoryItemState{reagentStack(2, 3055, 1)}
	if err := e.relocate(q, world.Vec3{X: 30}); err != nil {
		t.Fatal(err)
	}
	listener := fighter(t, e, 3, world.Vec3{X: 15}, 40, PlayerDurableState{})
	mid, _ := e.registry.lookup(listener)
	payNow(t, e, a, a, 175)
	payNow(t, e, b, b, 177)
	if e.songPower(mid, "invigorate", 0) != 0 || e.songPower(mid, "rejuvenate", 0) != 63 || e.songPower(p, "invigorate", 0) != 73 {
		t.Fatal("overlap stacked")
	}
	if err := e.PlayerStartResting(b); err != nil {
		t.Fatal(err)
	}
	if e.songPower(mid, "invigorate", 0) != 73 {
		t.Fatal("surviving field was removed")
	}
}

func TestSongCompetitionRevalidatedOnPaidRelease(t *testing.T) {
	slow := songProfile("invigorate", 175, 1)
	slow.CastMS = 1000
	fast := songProfile("rejuvenate", 177, 8)
	e, a, b := spellPair(t, EngineDeps{}, slow, fast)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3052, 1)}
	q.durable.Items = []PlayerInventoryItemState{reagentStack(2, 3055, 1)}
	plan, err := e.BeginCast(a, a, 175)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(plan.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, b, b, 177)
	steps(t, e, int(plan.TranceTicks))
	if e.channel(a) != nil || e.songPower(p, "rejuvenate", 0) != 63 || p.vitals.Mana != 20-plan.Payment.ManaCharge {
		t.Fatal(p.vitals, e.channel(a))
	}
}

func TestJalaNecklaceInterruptionRules(t *testing.T) {
	for _, tc := range []struct {
		slot, action string
		survives     bool
	}{
		{"neck", "move", true}, {"neck", "damage", true}, {"neck", "attack", true},
		{"pack", "move", false}, {"pack", "damage", false}, {"pack", "attack", false},
		{"neck", "rest", false}, {"neck", "hold", false}, {"neck", "exit", false},
	} {
		t.Run(tc.slot+" "+tc.action, func(t *testing.T) {
			s := songProfile("invigorate", 175, 1)
			deps := EngineDeps{Equipment: func(id int32) (Equipment, bool) {
				if id == 2522 {
					return Equipment{Slot: "neck", Kind: EquipArmor}, true
				}
				return testEquipment(id)
			}}
			e, a, b := spellPair(t, deps, s)
			p, _ := e.registry.lookup(a)
			p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3052, 1), gearItem(2522, tc.slot)}
			payNow(t, e, a, a, s.ID)
			var err error
			switch tc.action {
			case "move", "exit":
				_, err = e.SubmitMove(a, MoveIntent{InputSeq: 1, HeldDirs: MoveDirForward, RunFlag: 1})
			case "damage":
				_, _, err = e.PlayerLoseHealth(a, 1, false)
			case "attack":
				_, err = e.PlayerAttack(a, b)
			case "hold":
				e.applyHold(p, b, 40, false)
			case "rest":
				err = e.PlayerStartResting(a)
			}
			if err != nil {
				t.Fatal(err)
			}
			e.Step()
			if tc.action == "exit" {
				steps(t, e, 57)
			}
			if (e.channel(a) != nil) != tc.survives {
				t.Fatal(tc, p.position, e.channel(a))
			}
		})
	}
}
