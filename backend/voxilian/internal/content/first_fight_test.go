package content_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

// Compare the two real profiles at the same spot. A player with high
// physical attributes and Punch should usually be able to finish the
// gate fight without resting, even when attacking a little off cooldown.
func TestSaltwindUnarmedFirstFight(t *testing.T) {
	catalog, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	ground, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	for _, rat := range catalog.Mobs() {
		if rat.ID != 1071 && rat.ID != 1027 {
			continue
		}
		rat.Spawns = []sim.SpawnDisc{{Center: world.Vec3{X: 44}, Count: 1, Respawn: 15}}
		const trials = 512
		var lethal, critical int
		var hp, swings []int
		for i := 1; i <= trials; i++ {
			dead, defeated := false, false
			engine, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
				Clock: sim.NewSystemClock(), RNG: rand.New(rand.NewPCG(uint64(i), 313)), Collision: ground,
				RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }), Equipment: catalog.Equipment,
				// Stop at the first lethal blow. Neither side needs a database.
				DeathRuntime: sim.DeathRuntime{NowSeconds: func() int64 { return 10000 }, Reserve: func() (sim.ImmediateDeathWorkReservation, error) {
					dead = true
					return nil, sim.ErrPlayerBusy
				}},
				MobKills: func() (sim.MobPermit, bool) {
					return sim.MobPermit{Operation: [16]byte{1}, Submit: func(sim.MobDefeat) { defeated = true }}, true
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err = engine.InstallPopulation([]sim.MobProfile{rat}); err != nil {
				t.Fatal(err)
			}
			vitals, err := sim.NewPlayerVitals(5)
			if err != nil {
				t.Fatal(err)
			}
			player, err := engine.AddPlayerEntityWithRecovery(sim.PlayerRecoveryBootstrap{
				CharacterID: 2, Position: world.Vec3{X: 43}, Vitals: vitals,
				RuntimeInputs: sim.PlayerVitalsRuntimeInputs{EffectiveStamina: 50, EffectiveMysticism: 5, RestRecoveryMultiplier: 1},
				Combat:        sim.CombatAttributes{Might: 50, Aim: 30, Agility: 50, Intellect: 15},
				Durable: sim.PlayerDurableState{Advancement: []byte("{}"), Skills: []sim.PlayerAbilityState{
					{ID: 401, Ability: 10}, {ID: 421, Ability: 10}, {ID: 430, Ability: 10},
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for tick := 0; !dead && !defeated; tick++ {
				engine.Step()
				if dead || tick%25 != 0 {
					continue
				}
				if _, err = engine.PlayerAttack(player.ID, 1); err != nil || count >= 75 {
					t.Fatalf("%s trial %d at swing %d: %v", rat.Key, i, count+1, err)
				}
				count++
			}
			view, err := engine.PlayerView(player.ID)
			if err != nil {
				t.Fatal(err)
			}
			left := view.Status.Vitals.HP
			if dead {
				lethal++
				left = 0
			}
			if left <= 5 {
				critical++
			}
			hp = append(hp, left)
			swings = append(swings, count)
		}
		slices.Sort(hp)
		slices.Sort(swings)
		t.Logf("%s over %d fights: %d lethal, %d at 5 HP or less, median %d HP and %d attacks",
			rat.Key, trials, lethal, critical, hp[trials/2], swings[trials/2])
		if rat.ID == 1071 && (critical > trials/20 || hp[trials/2] < 10 || swings[trials/2] < 5) {
			t.Error("expected a short, survivable first encounter with several attack attempts")
		}
	}
}
