package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func fighter(t *testing.T, e *Engine, id CharacterID, p world.Vec3, hp int, d PlayerDurableState) EntityID {
	t.Helper()
	v := testVitals()
	v.HP = hp
	v.BaseMaxHP = hp
	v.MaxHP = hp
	if d.Advancement == nil {
		d.Advancement = []byte("{}")
	}
	boot := PlayerRecoveryBootstrap{CharacterID: id, Position: p, Vitals: v, RuntimeInputs: testRuntimeInputs(), Combat: CombatAttributes{Might: 30, Aim: 25, Agility: 20, Intellect: 10}, Durable: d}
	snap, err := e.AddPlayerEntityWithRecovery(boot)
	if err != nil {
		t.Fatal(err)
	}
	return snap.ID
}

func TestTargetEligibilityAndSpatialBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name               string
		flags, targetFlags int32
		src, dst           world.VolumeFlags
		hp                 int
		legal, unlawful    bool
	}{
		{"safety", 0, 0, 0, 0, 30, false, false},
		{"unlawful", 1, 0, 0, 0, 30, true, true},
		{"retaliation", 0, 8, 0, 0, 30, true, false},
		{"protected", 1, 0, 0, 0, 29, false, false},
		{"killer", 0, 2, 0, 0, 30, true, false},
		{"opted in", 0x401, 0x400, 0, 0, 20, true, true},
		{"protected origin", 1, 0, world.NoPK, 0, 40, false, false},
		{"protected target", 1, 2, 0, world.NoCombat, 40, false, false},
		{"boundary", 0, 0, world.KillZone, 0, 20, false, false},
		{"arena", 0, 0, world.Arena, world.Arena, 20, true, false},
		{"arena prohibition", 1, 0, world.Arena, world.Arena | world.NoPK, 40, false, false},
		{"safe death", 0, 0, world.SafeDeath, world.SafeDeath, 40, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collision := &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
				if p.Y < 1 {
					return tc.src
				}
				return tc.dst
			}}
			e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: newTestRNG(1), Collision: collision})
			a := fighter(t, e, 1, world.Vec3{}, tc.hp, PlayerDurableState{Flags: tc.flags})
			b := fighter(t, e, 2, world.Vec3{Y: 2}, tc.hp, PlayerDurableState{Flags: tc.targetFlags})
			req := TargetCheck{Source: a, Target: b, Reach: 2, Hostile: true}
			got, err := e.CheckPlayerTarget(req)
			if (err == nil) != tc.legal || got.Unlawful != tc.unlawful {
				t.Fatalf("target=%+v err=%v", got, err)
			}
			if !tc.legal {
				return
			}
			if got.DistanceSquared != 4 || !got.ClearSight {
				t.Fatalf("distance %+v", got)
			}
			req.Reach = 1
			if _, err := e.CheckPlayerTarget(req); !errors.Is(err, ErrActionDenied) {
				t.Fatalf("short reach: %v", err)
			}
			req.Reach = 2
			collision.solid = func(p world.Vec3) bool { return p.Y >= 0.9 && p.Y <= 1.1 }
			if _, err := e.CheckPlayerTarget(req); !errors.Is(err, ErrActionDenied) {
				t.Fatalf("blocked swing: %v", err)
			}
			req.Magic = true
			if got, err := e.CheckPlayerTarget(req); err != nil || got.ClearSight {
				t.Fatalf("no LOS penalty: %+v %v", got, err)
			}
			collision.flags = func(world.Vec3) world.VolumeFlags { return world.NoMagic }
			if _, err := e.CheckPlayerTarget(req); !errors.Is(err, ErrActionDenied) {
				t.Fatalf("magic prohibition: %v", err)
			}
			req.Magic = false
			req.Target = a
			if _, err := e.CheckPlayerTarget(req); !errors.Is(err, ErrActionDenied) {
				t.Fatalf("self: %v", err)
			}
		})
	}
}
