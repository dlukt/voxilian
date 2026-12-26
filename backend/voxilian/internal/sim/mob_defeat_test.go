package sim

import (
	"errors"
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestMobDefeatAdmissionReceiptAndRespawn(t *testing.T) {
	var awarded []PlayerChange
	var submitted []MobDefeat
	var events []WorldEvent
	var combat []CombatEvent
	enabled := false
	rng := &scriptRNG{vals: []uint64{0}}
	now := int64(10000)
	e := mustEngine(t, 20, EngineDeps{RNG: rng, Clock: newManualClock(), WorldEvents: func(ev WorldEvent) { events = append(events, ev) }, CombatEvents: func(ev CombatEvent) { combat = append(combat, ev) }, Progression: testTraining(func(c PlayerChange) bool { awarded = append(awarded, c); return true }), DeathRuntime: DeathRuntime{NowSeconds: func() int64 { return now }}, MobKills: func() (MobPermit, bool) {
		if !enabled {
			return MobPermit{}, false
		}
		return MobPermit{Operation: [16]byte{17}, Submit: func(d MobDefeat) { submitted = append(submitted, d) }}, true
	}})
	m := creature(29, 0)
	m.LootTID = "TID_GUARD"
	m.Loot = []LootEntry{{Item: 1, Min: 2, Max: 2, Chance: 10000}}
	if err := e.InstallPopulation([]MobProfile{m}); err != nil {
		t.Fatal(err)
	}
	id := fighter(t, e, 32, world.Vec3{}, 20, PlayerDurableState{})
	partner := fighter(t, e, 33, world.Vec3{}, 20, PlayerDurableState{})
	a, _ := e.registry.lookup(id)
	b, _ := e.registry.lookup(1)
	c, _ := e.registry.lookup(partner)
	if _, err := e.damageMob(c, b, 1, 0); err != nil {
		t.Fatal(err)
	}
	before, _ := e.Mob(1)
	if before.Target != partner || before.HP != 35 {
		t.Fatal(before)
	}
	if _, err := e.damageMob(a, b, 100, 23); !errors.Is(err, ErrPlayerBusy) {
		t.Fatal(err)
	}
	if after, _ := e.Mob(1); after != before || rng.at != 1 {
		t.Fatal(after, rng.at)
	}
	enabled = true
	if hit, err := e.damageMob(a, b, 100, 23); err != nil || !hit.Killed || hit.Applied != 35 || len(submitted) != 1 {
		t.Fatal(hit, err, submitted)
	}
	if _, err := e.damageMob(a, b, 1, 0); err == nil {
		t.Fatal("double submission")
	}
	if err := e.RemoveEntity(1); err == nil {
		t.Fatal("unlocked defeated mob")
	}
	if err := e.SetPosition(1, world.Vec3{X: 1}); err == nil {
		t.Fatal("moved defeated mob")
	}
	steps(t, e, 100)
	req := submitted[0]
	if req.Killer != 32 || req.Mob != m.ID || req.At != now || req.Token.Entity != 1 || len(req.Drops) != 1 || req.Drops[0].Qty != 2 || len(awarded) != 0 || len(combat) != 1 || e.Population().Pending != 1 {
		t.Fatal(req, awarded, combat, e.Population())
	}
	corpse := GroundObject{Kind: KindMobCorpse, Mob: m.ID, ID: 4, ExpiresAt: now + 180}
	loot := GroundObject{Kind: KindGroundItem, ID: 5, Item: PlayerInventoryItemState{ID: 5, ProtoID: 1, Qty: 2, Enchants: []byte("{}")}}
	bad := req.Token
	bad.Operation[0]++
	objects := []GroundObject{corpse, loot}
	if err := e.FinishMobDefeat(bad, objects); err == nil {
		t.Fatal("bad token")
	}
	if err := e.FinishMobDefeat(req.Token, objects[:1]); err == nil {
		t.Fatal("missing loot")
	}
	for _, mutate := range []func(*GroundObject){
		func(o *GroundObject) { o.Position.X = 1 },
		func(o *GroundObject) { o.Item.Qty++ },
		func(o *GroundObject) { o.Revision++ },
		func(o *GroundObject) { o.Item.Enchants = []byte(`{"hit":9}`) },
	} {
		different := loot.clone()
		mutate(&different)
		if err := e.FinishMobDefeat(req.Token, []GroundObject{corpse, different}); err == nil {
			t.Fatal("different receipt accepted")
		}
	}
	submitted[0].Drops[0].Qty = 10
	if len(events) != 1 || len(awarded) != 0 {
		t.Fatal(events, awarded)
	}
	if err := e.FinishMobDefeat(req.Token, objects); err != nil {
		t.Fatal(err)
	}
	if err := e.FinishMobDefeat(req.Token, objects); err == nil {
		t.Fatal("duplicate completion accepted")
	}
	if len(events) != 4 || !events[3].Removed || events[1].Proto != 29 || events[1].Kind != KindMobCorpse || len(awarded) != 2 || len(combat) != 2 || combat[1].Effect != EffectLethal || combat[1].Spell != 23 || e.Population().Defeats != 1 || e.Population().Pending != 0 {
		t.Fatal(events, awarded, combat, e.Population())
	}
	steps(t, e, 59)
	if e.Population().Active != 0 {
		t.Fatal("early respawn")
	}
	e.Step()
	if e.Population().Active != 1 || events[4].Entity <= events[2].Entity {
		t.Fatal(events)
	}
	now += 180
	e.Step()
	if _, ok := e.GroundObject(events[1].Entity); ok {
		t.Fatal("expired corpse")
	}
	if _, ok := e.GroundObject(events[2].Entity); !ok {
		t.Fatal("lost loot")
	}
}
