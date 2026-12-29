package gateway

import (
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestPrivateAbilityReplacement(t *testing.T) {
	f := newFanoutFixture(t, 20)
	owner := f.addSession(DefaultOutboundPolicy())
	other := f.addSession(DefaultOutboundPolicy())
	f.activate(owner, 101, 1001, world.CellCoord{})
	f.activate(other, 102, 1002, world.CellCoord{})
	f.source.put(EntityPresentation{EntityID: 1001})
	f.source.put(EntityPresentation{EntityID: 1002})
	f.bootstrap(owner)
	f.bootstrap(other)
	v := sim.PlayerView{Entity: sim.EntitySnapshot{ID: 1001}}
	for i := 511; i > 0; i-- {
		v.Durable.Spells = append(v.Durable.Spells, sim.PlayerAbilityState{ID: int32(i), Ability: 38})
	}
	v.Durable.Skills = []sim.PlayerAbilityState{{ID: 1, Ability: 9}}
	v.Suppressed = []sim.AbilityRef{{ID: 1, Spell: true}}
	f.fanout.OnAbilityChange(v)
	if v.Durable.Spells[0].ID != 511 {
		t.Fatal("mutated caller")
	}
	v.Durable = sim.PlayerDurableState{}
	f.fanout.OnAbilityChange(v)
	groups := callsFor(f.prods[owner], 208)
	if len(groups) != 3 || len(callsFor(f.prods[other], 208)) > 0 {
		t.Fatal("fragmentation or leak")
	}
	for i, n := range []int{1023, 2, 1} {
		msg, err := proto.DecodeStatGroup(proto.NewDecoder(groups[i].payload))
		if err != nil || len(msg.Stats) != n || msg.Entity != 1 {
			t.Fatal(i, len(msg.Stats), err)
		}
		rows := msg.Stats
		switch i {
		case 0:
			if rows[0].StatID != 8 || rows[0].Value != 512 || rows[1].StatID != 9 || rows[1].Value != 1 || rows[2].StatID != 11 || rows[2].CurMax != 0 || rows[2].Value != 38 || rows[1021].Value != 511 {
				t.Fatal(rows[:3])
			}
		case 1:
			if rows[0].StatID != 10 || rows[0].Value != 1 || rows[1].CurMax != 99 || rows[1].Value != 9 {
				t.Fatal(rows)
			}
		case 2:
			if rows[0].StatID != 8 || rows[0].Value != 0 {
				t.Fatal(rows)
			}
		}
	}
}

func TestWeaponPracticeIsPrivateAndRestoresReadiness(t *testing.T) {
	f := newFanoutFixture(t, 20)
	owner, other := f.addSession(DefaultOutboundPolicy()), f.addSession(DefaultOutboundPolicy())
	f.activate(owner, 101, 1001, world.CellCoord{})
	f.activate(other, 102, 1002, world.CellCoord{})
	f.source.put(EntityPresentation{EntityID: 1001})
	f.source.put(EntityPresentation{EntityID: 1002})
	f.bootstrap(owner)
	f.bootstrap(other)
	v := sim.PlayerView{Entity: sim.EntitySnapshot{ID: 1001}}
	v.Status.Vitals, _ = sim.NewPlayerVitals(5)
	v.Durable.Advancement = []byte(`{"weapon_prof":450,"weapon_swings":100,"adv_points":2}`)
	if err := f.fanout.restorePractice(v); err != nil {
		t.Fatal(err)
	}
	f.fanout.OnWeaponPractice(1001, sim.WeaponPractice{Proficiency: 452, Swings: 1, Threshold: 75})
	groups := callsFor(f.prods[owner], proto.OpcodeStatGroup)
	if len(groups) != 2 || len(callsFor(f.prods[other], proto.OpcodeStatGroup)) != 0 {
		t.Fatal("missing practice or leaked to observer")
	}
	for i, want := range [][3]int32{{450, 75, 75}, {452, 1, 75}} {
		msg, err := proto.DecodeStatGroup(proto.NewDecoder(groups[i].payload))
		if err != nil || msg.Entity != 1 || len(msg.Stats) != 2 ||
			msg.Stats[0] != (proto.StatEntry{StatID: 17, Value: want[0]}) ||
			msg.Stats[1] != (proto.StatEntry{StatID: 18, Value: want[1], Max: want[2], CurMax: want[2]}) {
			t.Fatal(msg, err)
		}
	}
}
