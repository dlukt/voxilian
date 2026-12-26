package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestHuntSpellDamageAndRefund(t *testing.T) {
	for _, effect := range []string{"attack", "drain", "illusion", "earthquake", "fire_wall", "lightning_wall", "illusion_wall"} {
		t.Run(effect, func(t *testing.T) {
			s := SpellProfile{ID: 33, School: 1, Level: 1, Range: 10, Min: 12, Max: 12, Harmful: true, Effect: effect, Damage: ResistSpellFire}
			e, a := casterFixture(t, 3, s)
			m := creature(1, 0)
			m.Flags = MobImmobile
			m.Spawns[0].Center.Z = -2
			m.Resists = []ResistanceEntry{{IsSpell: true, Tag: ResistSpellFire, Value: 50}}
			npc := creature(2, 0)
			npc.Role = "priest"
			npc.Spawns[0].Center.Z = -2
			if err := e.InstallPopulation([]MobProfile{m, npc}); err != nil {
				t.Fatal(err)
			}
			b, _ := e.Mob(2)
			target := EntityID(2)
			if s.selfCast() {
				target = 0
			}
			if effect == "illusion" {
				p, _ := e.registry.lookup(2)
				p.mob.hp = 2
				b.HP = 2
			}
			v := payNow(t, e, a, target, 33)
			e.Step()
			after, _ := e.Mob(2)
			n, _ := e.Mob(3)
			if n.HP != n.MaxHP || after.HP >= b.HP || after.HP < 1 || v.Durable.Flags&(FlagOutlaw|FlagMurderer) != 0 {
				t.Fatal(after, n, v.Durable.Flags)
			}
			switch effect {
			case "attack", "drain":
				if b.HP-after.HP != 4 || effect == "drain" && v.Status.Vitals.HP != 42 {
					t.Fatal(after, v.Status)
				}
			case "illusion":
				if after.HP != 1 {
					t.Fatal(after)
				}
				if err := e.SetPosition(a, world.Vec3{X: 10}); err != nil {
					t.Fatal(err)
				}
				steps(t, e, 1028)
				if got, _ := e.Mob(2); got.HP != 1 {
					t.Fatal("early refund")
				}
				e.Step()
				if got, _ := e.Mob(2); got.HP != 2 {
					t.Fatal("missing refund", got)
				}
			}
		})
	}
}
func TestHuntPaidSpellNeverHitsReplacement(t *testing.T) {
	s := SpellProfile{ID: 33, School: 1, Level: 1, Range: 10, Min: 12, Max: 12, Mana: 5, CastMS: 2000, Harmful: true, Effect: "attack"}
	e, a := casterFixture(t, 0, s)
	var events []CombatEvent
	e.combatEvents = func(ev CombatEvent) { events = append(events, ev) }
	m := creature(1, 1)
	m.Spawns[0].Respawn = 1
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	c, err := e.BeginCast(a, 2, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.FinishPlayerChange(c.Change.Token, ChangeCommitted); err != nil {
		t.Fatal(err)
	}
	if err = e.RemoveEntity(2); err != nil {
		t.Fatal(err)
	}
	steps(t, e, int(c.TranceTicks))
	if got, err := e.Mob(3); err != nil || got.HP != got.MaxHP || len(events) != 2 || events[1].Effect != EffectInterrupted {
		t.Fatal(got, events, err)
	}
}
