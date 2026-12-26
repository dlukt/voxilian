package content_test

import (
	"fmt"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Construct each preceding level exclusively from lessons proved
// purchasable at a lower level. Assume enough practice to reach 99.
// Trial completion and the purchase with each grant are covered over WS.
func TestLessonPrerequisites(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	type course struct {
		trainer  sim.EntityID
		position world.Vec3
		ref      sim.AbilityRef
		skill    sim.AbilityProfile
	}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: sim.NewSystemClock(), RNG: lootRoll(0), Collision: openGround{}, RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }),
		Progression: sim.Progression{Lookup: c.Ability, Available: c.Available, NowMS: func() int64 { return 10000 }},
	})
	if err != nil {
		t.Fatal(err)
	}
	var all []course
	targets := map[uint16]string{1007: "cave_orc", 1069: "yeti"}
	for _, m := range c.Mobs() {
		if key, ok := targets[m.ID]; ok {
			if !m.Hostile() || m.Key != key || m.Flags&(sim.MobNoAdvancement|sim.MobIllusion) != 0 || len(m.Spawns) == 0 || m.Spawns[0].Count < 1 {
				t.Fatal(m.Key, m.Flags)
			}
			delete(targets, m.ID)
		}
		if m.Role != "trainer" {
			continue
		}
		if len(m.Spawns) == 0 || m.Spawns[0].Count < 1 {
			t.Fatal(m.Key)
		}
		npc, err := e.AddTrainer(m.ID, m.Spawns[0].Center, m.Lessons)
		if err != nil {
			t.Fatal(m.Key, err)
		}
		for _, ref := range m.Lessons {
			info, ok := c.Ability(ref)
			if !ok || info.Excluded {
				t.Fatal(ref)
			}
			all = append(all, course{npc.ID, npc.Position, ref, info})
		}
	}
	if len(targets) != 0 {
		t.Fatal("missing hunt spawns", targets)
	}
	known := make(map[sim.AbilityRef]sim.AbilityProfile)
	for level := 1; level <= 6; level++ {
		for _, s := range all {
			if s.skill.Level != level {
				continue
			}
			t.Run(fmt.Sprintf("%d_%d", level, s.ref.Listing()), func(t *testing.T) {
				d := sim.PlayerDurableState{Advancement: []byte("{}")}
				switch s.skill.School {
				case 1:
					d.Karma = 100
					d.Advancement = []byte(`{"unlocks":["shalille_disciple"]}`)
				case 2:
					d.Karma = -100
					d.Advancement = []byte(`{"unlocks":["qor_disciple"]}`)
				case 7:
					d.Advancement = []byte(`{"unlocks":["scimitar"]}`)
				}
				for _, prev := range all {
					a, ok := known[prev.ref]
					if !ok || a.Level >= level || a.School != s.skill.School && !(s.ref.Spell && s.ref.ID == 55 && a.School == 5 && a.Level <= 4) {
						continue
					}
					list := &d.Skills
					if prev.ref.Spell {
						list = &d.Spells
					}
					*list = append(*list, sim.PlayerAbilityState{ID: int32(prev.ref.ID), Ability: 99})
				}
				v, _ := sim.NewPlayerVitals(25)
				v.HP, v.MaxHP, v.BaseMaxHP = 100, 100, 100
				p, err := e.AddPlayerEntityWithRecovery(sim.PlayerRecoveryBootstrap{CharacterID: sim.CharacterID(s.ref.Listing()), Position: s.position, Durable: d, Vitals: v, Combat: sim.CombatAttributes{Might: 25, Aim: 25, Agility: 25, Intellect: 35}, RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveMysticism: 25, EffectiveStamina: 25, RestRecoveryMultiplier: 1}})
				if err != nil {
					t.Fatal(err)
				}
				l, err := e.BeginLesson(sim.Lesson{Student: p.ID, Teacher: s.trainer, Listing: s.ref.Listing(), Quantity: 1})
				if err != nil {
					t.Fatal(s.ref, s.skill, err)
				}
				if _, err = e.FinishPlayerChange(l.Token, sim.ChangeCommitted); err != nil {
					t.Fatal(err)
				}
				if err = e.RemoveEntity(p.ID); err != nil {
					t.Fatal(err)
				}
				known[s.ref] = s.skill
			})
		}
	}
	if len(known) != 158 {
		t.Fatalf("%d lessons reachable", len(known))
	}
}
