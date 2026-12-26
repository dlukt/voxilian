package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func mobCaster(t *testing.T, events *[]CombatEvent, rng RNG, chance, castMS int) (*Engine, EntityID) {
	t.Helper()
	lookup := func(id uint16) (SpellProfile, bool) {
		s := SpellProfile{ID: id, School: 4, Range: 10, Effect: "attack", Harmful: true, Damage: ResistSpellFire, Min: 9, Max: 9, Mana: 7, Exertion: 100000, Reagents: []ReagentCost{{ProtoID: 1, Qty: 5}}, CastMS: castMS}
		switch id {
		case 1:
			s.Mana = 14
		case 2:
			s.Range = 0
		case 3:
			s.Effect = "absent"
		}
		return s, true
	}
	e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), Spells: lookup, CombatEvents: func(ev CombatEvent) { *events = append(*events, ev) }})
	m := creature(2, 0)
	m.Flags = MobAggressive | MobImmobile
	m.Spells = []MobSpell{{1, 100}, {2, 100}, {3, 100}, {4, 10}, {5, chance}, {6, chance}}
	m.MinDamage = 2
	m.MaxDamage = 2
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	id := fighter(t, e, 3, world.Vec3{X: 1}, 40, PlayerDurableState{})
	return e, id
}
func TestMobCastEligibilityReleaseAndRegen(t *testing.T) {
	var events []CombatEvent
	rng := &scriptRNG{vals: []uint64{0, 10, 39, 0}}
	e, id := mobCaster(t, &events, rng, 40, 2000)
	e.Step()
	m, _ := e.Mob(1)
	if len(events) != 1 || events[0].Effect != EffectCastStarted || events[0].Spell != 5 || m.Activity != MobCasting || m.Mana != 6 || rng.at != 3 {
		t.Fatalf("start %+v, %+v, %d", events, m, rng.at)
	}
	steps(t, e, 29)
	m, _ = e.Mob(1)
	if len(events) != 1 || m.Mana != 7 {
		t.Fatalf("overlap %+v %+v", events, m)
	}
	e.Step()
	if len(events) != 2 || events[1].Effect != EffectHit || events[1].Spell != 5 || events[1].Amount != 9 || events[1].Target != id || events[1].Tick != 31 {
		t.Fatal(events)
	}
	if err := e.SetPosition(id, world.Vec3{X: 24}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 200)
	if m, _ = e.Mob(1); m.Mana != 12 || len(events) != 2 {
		t.Fatal(m, events)
	}
}
func TestMobCastLostTargetInterruptsOnAttackDeadline(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 2666)
	e.Step()
	if err := e.SetPosition(id, world.Vec3{X: 11}); err != nil {
		t.Fatal(err)
	}
	steps(t, e, 40)
	m, _ := e.Mob(1)
	if len(events) != 2 || events[1].Effect != EffectInterrupted || events[1].Tick != 41 || m.Mana != 8 {
		t.Fatal(events, m)
	}
}
func TestMobCastInstantOrMelee(t *testing.T) {
	for _, chance := range []int{1, 100} {
		var events []CombatEvent
		e, _ := mobCaster(t, &events, &scriptRNG{vals: []uint64{0, 99, 99, 99, 0}}, chance, 0)
		e.Step()
		if chance == 100 && (len(events) != 2 || events[1].Spell != 5 || events[1].Amount != 9) {
			t.Fatal(events)
		}
		if chance == 1 && (len(events) != 1 || events[0].Spell != 0 || events[0].Amount != 2) {
			t.Fatal(events)
		}
	}
}

func TestMobCastEffectsAndNoMagic(t *testing.T) {
	for _, effect := range []string{"heal", "drain", "purge", "illusion", "no_magic"} {
		t.Run(effect, func(t *testing.T) {
			var events []CombatEvent
			e, id := mobCaster(t, &events, &scriptRNG{}, 100, 0)
			a, _ := e.registry.lookup(1)
			b, _ := e.registry.lookup(id)
			b.touch = &timedSpell{duration: 100}
			a.mob.hp -= 15
			before := a.mob.hp
			e.spells = func(id uint16) (SpellProfile, bool) {
				return SpellProfile{ID: id, Effect: effect, Harmful: effect != "heal", Range: 4, Min: 6, Max: 6, Mana: 5}, true
			}
			if effect == "no_magic" {
				e.collision = castWard{}
				e.spells = func(id uint16) (SpellProfile, bool) {
					return SpellProfile{ID: id, Effect: "attack", Harmful: true, Range: 10, Min: 8, Max: 8, Mana: 5}, true
				}
			}
			e.Step()
			v, _ := e.PlayerView(id)
			if effect == "no_magic" {
				if len(events) != 1 || events[0].Amount != 2 || a.mob.mana != 12 {
					t.Fatal(events)
				}
				return
			}
			if len(events) < 2 || events[0].Spell != 1 || a.mob.mana != 8 {
				t.Fatal(events)
			}
			switch effect {
			case "purge":
				if b.touch != nil || events[1].Effect != EffectCastResolved {
					t.Fatal(events)
				}
			case "heal":
				if a.mob.hp != before+6 || events[1].Effect != EffectHeal {
					t.Fatal(events)
				}
			case "drain":
				if a.mob.hp <= before || v.Status.Vitals.HP != 34 {
					t.Fatal(events)
				}
			case "illusion":
				if v.Status.Vitals.HP < 1 || v.Status.Vitals.HP == 40 {
					t.Fatal(events)
				}
			}
		})
	}
}

type castWard struct{}

func (castWard) SolidAt(world.Vec3) bool                    { return false }
func (castWard) VolumeFlagsAt(world.Vec3) world.VolumeFlags { return world.NoMagic }

func TestMonsterMagicRestrictions(t *testing.T) {
	for _, s := range []SpellProfile{silenceProfile(), spellbaneProfile()} {
		t.Run(s.Effect, func(t *testing.T) {
			var events []CombatEvent
			e, id := mobCaster(t, &events, &scriptRNG{}, 100, 2000)
			e.Step()
			m, _ := e.registry.lookup(1)
			p, _ := e.registry.lookup(id)
			p.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
			if m.trance == nil {
				t.Fatal("cast did not start")
			}
			c := &pendingCast{spell: s, power: 1}
			field, err := e.startChannel(p, c)
			if err != nil {
				t.Fatal(err)
			}
			spell := m.trance.spell
			if e.mobSpellAllowed(m, p, spell) {
				t.Fatal("weak field failed to stop silenciable creature")
			}
			events = nil
			steps(t, e, 30)
			if len(events) != 1 || events[0].Effect != EffectInterrupted || m.trance != nil || m.mob.mana != 7 {
				t.Fatal(events, m.mob.mana)
			}
			m.mob.slot.profile.Flags |= MobUnsilenceable
			if !e.mobSpellAllowed(m, p, spell) {
				t.Fatal("immune")
			}
			field.power = 76
			if e.mobSpellAllowed(m, p, spell) != (s.ID == 163) {
				t.Fatal("strict power rule")
			}
			m.mob.slot.profile.Flags &^= MobUnsilenceable
			m.mob.slot.profile.Flags |= MobLich
			if e.bossCounter(p, m, 2) || e.tryBossControl(m, p) {
				t.Fatal("silenced boss")
			}
			e.endArea(field)
			if !e.mobSpellAllowed(m, p, spell) {
				t.Fatal("expired field")
			}
		})
	}
}
