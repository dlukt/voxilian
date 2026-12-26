package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestHuntWeaponsAndProtection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		flags    world.VolumeFlags
		role     string
		distance float64
		ok       bool
	}{
		{"newbie", world.NoPK, "hostile", 2, true},
		{"npc", 0, "vendor", 1, false},
		{"mob protection", world.NoMobCombat, "hostile", 1, false},
		{"safe", world.NoCombat, "hostile", 1, false},
		{"far", 0, "hostile", 2.01, false},
		{"ranged", 0, "hostile", 10, true},
		{"touch", 0, "hostile", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gear := func(id int32) (Equipment, bool) {
				x, ok := testEquipment(id)
				if tc.name == "ranged" {
					x.Ranged = true
					x.Range = 10
				}
				return x, ok
			}
			e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{vals: []uint64{0, 0, 4}}, Clock: newManualClock(), Equipment: gear, Collision: &fakeCollision{flags: func(p world.Vec3) world.VolumeFlags {
				if p.X == 0 {
					return tc.flags
				}
				return 0
			}}})
			m := creature(1, tc.distance)
			m.Role = tc.role
			m.Flags = MobUndead
			m.Resists = []ResistanceEntry{{Tag: ResistWeaponBludgeon, Value: 50}}
			if err := e.InstallPopulation([]MobProfile{m}); err != nil {
				t.Fatal(err)
			}
			id := fighter(t, e, 5, world.Vec3{}, 20, PlayerDurableState{Items: []PlayerInventoryItemState{gearItem(1, "hand")}, Skills: []PlayerAbilityState{{ID: 421, Ability: 50}, {ID: 452, Ability: 79}}, Spells: []PlayerAbilityState{{ID: 23, Ability: 95}}})
			if tc.name == "touch" {
				a, _ := e.registry.lookup(id)
				a.touch = &timedSpell{spell: SpellProfile{ID: 23, Effect: "touch", Min: 9, Max: 9, Damage: ResistSpellHoly}, duration: 100, power: 99}
			}
			r, err := e.PlayerAttack(id, 1)
			if (err == nil) != tc.ok {
				t.Fatal(r, err)
			}
			v, _ := e.PlayerView(id)
			b, _ := e.Mob(1)
			if v.Durable.Flags&(FlagOutlaw|FlagMurderer) != 0 || !v.Status.Safety {
				t.Fatal("pvp flags", v)
			}
			if !tc.ok {
				if b.HP != 36 || v.Status.Vitals.Exertion != 0 {
					t.Fatal(b, v)
				}
				return
			}
			if r.Applied <= 0 || r.Defense != 360 || r.Unlawful || b.Target != id || b.HP != 36-r.Applied {
				t.Fatal(r, b)
			}
			switch tc.name {
			case "newbie":
				if r.Raw != 10 || r.Applied != 5 {
					t.Fatal(r)
				}
			case "ranged":
				if r.Stroke != 425 {
					t.Fatal(r)
				}
			case "touch":
				if r.Raw < 18 || r.Applied != r.Raw {
					t.Fatal(r)
				}
			}
		})
	}
}
func TestHuntFatalRetargetAndStale(t *testing.T) {
	var req MobDefeat
	e := mustEngine(t, 20, EngineDeps{Clock: newManualClock(), RNG: &scriptRNG{}, MobKills: func() (MobPermit, bool) {
		return MobPermit{Operation: [16]byte{1}, Submit: func(d MobDefeat) { req = d }}, true
	}, DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return 100 }}})
	m := creature(2, 1)
	m.Level = 2
	m.Flags = MobSwitch
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	a := fighter(t, e, 1, world.Vec3{}, 20, PlayerDurableState{})
	b := fighter(t, e, 2, world.Vec3{}, 20, PlayerDurableState{})
	if r, err := e.PlayerAttack(a, 1); err != nil || r.Killed {
		t.Fatal(r, err)
	}
	if r, err := e.PlayerAttack(b, 1); err != nil || !r.Killed || req.Killer != 2 {
		t.Fatal(r, err, req)
	}
	steps(t, e, 20)
	if _, err := e.PlayerAttack(a, 1); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	if err := e.FinishMobDefeat(req.Token, []GroundObject{{Kind: KindMobCorpse, ID: 9, ExpiresAt: 280, Position: req.Position, Mob: 2}}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 60)
	if _, err := e.PlayerAttack(b, 1); err == nil {
		t.Fatal("hit stale mob")
	}
	if v, err := e.Mob(5); err != nil || v.HP != 2 {
		t.Fatal(v, err)
	}
}

func TestHuntInterruptsAndSwitches(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 2000)
	other := fighter(t, e, 5, world.Vec3{X: 1}, 20, PlayerDurableState{})
	m, _ := e.registry.lookup(1)
	m.mob.slot.profile.Flags |= MobSwitch
	e.Step()
	before, _ := e.Mob(1)
	if before.Activity != MobCasting || before.Target != id {
		t.Fatal(before)
	}
	if hit, err := e.PlayerAttack(other, 1); err != nil || hit.Applied != 1 {
		t.Fatal(hit, err)
	}
	after, _ := e.Mob(1)
	if after.Mana != before.Mana || after.Target != other || len(events) != 3 || events[1].Effect != EffectInterrupted {
		t.Fatal(after, events)
	}
}
