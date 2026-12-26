package content_test

import (
	"testing"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestClassicNodes(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	checkNodes(t, w)
}

func checkNodes(t *testing.T, w world.WorldSource) {
	t.Helper()
	l := w.Landmarks()
	fromHome := walkMap(t, w, l.Home)
	fromVault := walkMap(t, w, world.Vec3{X: -224})
	var events []sim.WorldEvent
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: sim.NewSystemClock(), RNG: lootRoll(0), Collision: w, RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }),
		WorldEvents: func(ev sim.WorldEvent) { events = append(events, ev) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	if err = e.InstallLandmarks(); err == nil || len(events) != 12 {
		t.Fatal("duplicate or incomplete node set", len(events), err)
	}
	var mask uint16
	vaults := 0
	for i, ev := range events {
		n := l.Nodes[i]
		if ev.Kind != sim.KindManaNode || ev.Removed || ev.Position != n.Position || ev.Proto != n.ID {
			t.Fatal(i, ev, n)
		}
		mask |= n.ID
		start := n.Position
		start.X--
		walk := fromHome
		if n.Position.X < -192 {
			walk = fromVault
			vaults++
		}
		if !walk(start) || !walk(n.Position) {
			t.Fatal("unreachable node or approach", n)
		}
		v, _ := sim.NewPlayerVitals(25)
		in := sim.PlayerVitalsRuntimeInputs{EffectiveMysticism: 25, EffectiveStamina: 25, RestRecoveryMultiplier: 1}
		player, err := e.AddPlayerEntityWithRecovery(sim.PlayerRecoveryBootstrap{
			CharacterID: sim.CharacterID(i + 1), Name: "Pilgrim", Position: start, Vitals: v, RuntimeInputs: in,
			Combat: sim.CombatAttributes{Might: 20, Aim: 20, Agility: 20, Intellect: 20}, Durable: sim.PlayerDurableState{Karma: 30, Advancement: []byte("{}")},
		})
		if err != nil {
			t.Fatal(err)
		}
		change, err := e.BeginMeld(player.ID, ev.Entity)
		if err != nil {
			t.Fatal(n, err)
		}
		post, err := e.FinishPlayerChange(change.Token, sim.ChangeCommitted)
		if err != nil {
			t.Fatal(err)
		}
		a, err := sim.DecodeAdvancement(post.Durable.Advancement)
		if err != nil || a.ManaNodes[n.ID] == 0 || post.Status.Vitals.MaxMana != v.MaxMana+a.ManaNodes[n.ID] {
			t.Fatal(n, a, err)
		}
	}
	if mask != 8191-1024 || vaults < 2 {
		t.Fatal(mask, vaults)
	}
}
