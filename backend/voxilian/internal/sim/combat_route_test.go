package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestCombatRouteThroughHandoff(t *testing.T) {
	generator, _ := NewOpIDGenerator(31, func() int64 { return OpIDEpochUnixMillis + 4 })
	var effects []CombatEvent
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), OperationIDs: generator, CombatEvents: func(ev CombatEvent) { effects = append(effects, ev) }})
	a := fighter(t, e, 1, world.Vec3{X: 31.75}, 40, PlayerDurableState{})
	b := fighter(t, e, 2, world.Vec3{X: 32.25}, 40, PlayerDurableState{Flags: FlagOutlaw})
	target, _ := e.registry.lookup(b)
	if hit, err := e.PlayerAttack(a, b); err != nil || hit.Applied != 1 || target.recentOps.length() != 1 {
		t.Fatal(hit, err)
	}
	op := target.recentOps.ring[0]
	if ts, worker, index := op.Split(); ts != 4 || worker != 31 || index != 0 {
		t.Fatal(op)
	}
	old := CrossCellOp{ID: op, Target: b, TargetOwner: OwnerRef{Cell: target.cell, Generation: target.generation}}
	if err := e.relocate(target, world.Vec3{X: 31.9}); err != nil {
		t.Fatal(err)
	}
	intent := damageIntent{source: a, amount: 1}
	if _, err := e.deliverDamage(old, intent); !errors.Is(err, ErrCrossCellStaleRoute) {
		t.Fatal(err)
	}
	old.TargetOwner = OwnerRef{Cell: target.cell, Generation: target.generation}
	if result, err := e.deliverDamage(old, intent); err != nil || result.Applied != 0 {
		t.Fatal(result, err)
	}
	if len(effects) != 1 || target.vitals.HP != 39 {
		t.Fatal(effects, target.vitals)
	}
	steps(t, e, 20)
	if _, err := e.PlayerAttack(a, b); err != nil || target.recentOps.length() != 1 || len(effects) != 2 {
		t.Fatal(err, effects)
	}
}
func TestCombatRouteMonsterAndTimedLoss(t *testing.T) {
	e, id := casterFixture(t, 0, SpellProfile{ID: 33, School: 1, Level: 1, Range: 10, Effect: "illusion", Harmful: true})
	m := creature(2, -1)
	m.Flags = MobAggressive
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, id, 2, 33)
	b, _ := e.registry.lookup(2)
	if b.recentOps.length() != 1 || len(b.illusions) != 1 {
		t.Fatal("remote timed loss not routed")
	}
	e.Step()
	e.Step()
	a, _ := e.registry.lookup(id)
	if a.recentOps.length() != 1 || a.vitals.HP >= 40 {
		t.Fatal(a.vitals, a.recentOps.length())
	}
}
