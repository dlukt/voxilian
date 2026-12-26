//go:build unix

package service

import (
	"context"
	"encoding/json"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

// Prepare two returning players outside Saltwind's protected volume.
// The target has one HP and two ordinary, droppable items. No live
// character rows or combat results are modified during play.
func returningDuelist(t *testing.T, ctx context.Context, st *store.PGStore, sub, name string, victim bool) int64 {
	t.Helper()
	account, err := st.EnsureAccount(ctx, sub, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := sim.NewPlayerVitals(25)
	if err != nil {
		t.Fatal(err)
	}
	data := store.NewCharacter{
		AccountID: account, Name: name, Hometown: "Saltwind", PosX: -47000,
		Might: 50, Agility: 40, Aim: 50, Stamina: 25, Mysticism: 25, Intellect: 10,
		Face: []byte("{}"), Advancement: []byte("{}"), Flags: sim.FlagPKEnabled | sim.FlagSafetyOff, Karma: 20,
		Items:  []store.NewCharacterItem{{ProtoID: 1, Qty: 1, Hits: 200, Slot: "hand"}, {ProtoID: 2, Qty: 500, Slot: "pack"}},
		Skills: []store.NewCharacterAbility{{ID: 421, Ability: 99}, {ID: 452, Ability: 99}},
	}
	if victim {
		v.HP = 1
		data.PosX = -46000
		data.Skills = nil
		data.Agility = 5
		data.Items[0].Slot = "pack"
	}
	data.Vitals, err = json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateCharacter(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Follow real attack effects. A miss can be retried after one second
// of simulation. Never infer a lethal hit from elapsed wall time.
func finishDuel(t *testing.T, p *binaryProcess, c *binaryClient) {
	t.Helper()
	target := c.peer()
	for range 20 {
		c.send(proto.OpcodeAttack, proto.Attack{Target: target}.Encode)
		effect, err := proto.DecodeEffect(c.until(proto.OpcodeEffect))
		if err != nil || effect.Target != target {
			t.Fatal("duel effect", effect, err)
		}
		if effect.ID == uint16(sim.EffectLethal) {
			return
		}
		if effect.ID != uint16(sim.EffectHit) && effect.ID != uint16(sim.EffectMiss) {
			t.Fatal(effect)
		}
		ticks := func() int64 {
			return readCount(t, p.http(t, "GET", "/metrics", 200), "voxilian_tick_work_seconds_count")
		}
		first := ticks()
		waitFor(t, "swing cooldown", func() bool { return ticks()-first > 20 })
	}
	t.Fatal("no lethal strike")
}

func TestCrashDeathPG(t *testing.T) {
	ctx, f, game := crashDrill(t)
	st, err := store.Open(ctx, game.dsn, nil)
	if err != nil {
		t.Fatal("opening test store")
	}
	defer st.Close()
	killer := returningDuelist(t, ctx, st, "finch", "Finch", false)
	victim := returningDuelist(t, ctx, st, "raven", "Raven", true)
	load := func() store.PlayerBootstrapRecoverySnapshot {
		t.Helper()
		snap, err := st.LoadPlayerBootstrapRecovery(ctx, victim)
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	ground := func() store.GroundSnapshot {
		t.Helper()
		g, err := st.LoadGround(ctx, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	original := load()
	if len(original.Items) != 2 || original.Pending != nil {
		t.Fatal("invalid starting inventory")
	}
	p := game.start(t)
	compiledPlayer(t, ctx, f, p, "raven", "Raven", false)
	a, _ := compiledPlayer(t, ctx, f, p, "finch", "Finch", false)
	b := interruptAfter(t, ctx, game, "INSERT ON kills")
	audit := func(want int) {
		t.Helper()
		var kills, correct, ledger, items, locations, protected int
		err := b.observer.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE killer_character_id=$1 AND victim_character_id=$2 AND pos_x=-46000 AND pos_y=0 AND pos_z=0),
  (SELECT count(*) FROM ledger),(SELECT count(*) FROM item_instances),(SELECT count(*) FROM item_locations),
  (SELECT count(*) FROM item_pk_protections WHERE victim_character_id=$2) FROM kills`, killer, victim).Scan(&kills, &correct, &ledger, &items, &locations, &protected)
		if err != nil || kills != want || correct != want || ledger != 0 || items != 4 || locations != 4 || protected != 2*want {
			t.Fatal("death audit", kills, correct, ledger, items, locations, protected, err)
		}
	}
	finishDuel(t, p, a)
	b.crash(t, ctx, p, "INSERT INTO kills")
	g := ground()
	if !reflect.DeepEqual(original, load()) || len(g.Items) != 0 || len(g.Corpses) != 0 {
		t.Fatal("partial death survived")
	}
	audit(0)

	p = game.start(t)
	v, _ := compiledPlayer(t, ctx, f, p, "raven", "Raven", false)
	checkPurchase(t, v.items, 0)
	a, _ = compiledPlayer(t, ctx, f, p, "finch", "Finch", false)
	finishDuel(t, p, a)
	death, err := proto.DecodeDeath(v.until(proto.OpcodeDeath))
	if err != nil || death.Victim != 1 {
		t.Fatal("death event", death, err)
	}
	respawn, err := proto.DecodeRespawn(v.until(proto.OpcodeRespawn))
	if err != nil || respawn.Pos != (proto.Position{X: 512000}) {
		t.Fatal("underworld respawn", respawn, err)
	}
	// Kill before the client acknowledges the new presentation.
	killGame(t, p)
	waitForWorldRelease(t, ctx, b.observer)
	audit(1)
	saved := load()
	g = ground()
	if saved.ExpectedRevision != original.ExpectedRevision+1 || len(saved.Items) != 0 || saved.PosX != 512000 || saved.Pending == nil || saved.Pending.CorpseID == nil || len(g.Corpses) != 1 || len(g.Items) != 2 {
		t.Fatal("inconsistent committed death", saved.ExpectedRevision, saved.PosX, len(g.Corpses), len(g.Items))
	}
	at := store.GroundPosition{X: -46000}
	corpse := g.Corpses[0]
	if corpse.ID != *saved.Pending.CorpseID || corpse.VictimID != victim || corpse.Position != at {
		t.Fatal("corpse mismatch")
	}
	for _, originalItem := range original.Items {
		found := false
		for _, item := range g.Items {
			if item.ID == originalItem.ID && item.Revision == originalItem.Revision+1 && item.Qty == originalItem.Qty && item.ProtoID == originalItem.ProtoID && item.Position == at && item.VictimID == victim && item.ProtectedUntil.After(time.Now()) {
				found = true
			}
		}
		if !found {
			t.Fatal("missing protected drop", originalItem.ID)
		}
	}

	p = game.start(t)
	v = connectClient(t, ctx, "ws://"+p.address+"/ws")
	v.hello(f.token(t, "raven", false))
	v.list("Raven")
	if pos := v.enterBaseline(0); pos != respawn.Pos || len(v.items) != 0 || v.counts[proto.OpcodeDeath] != 0 || v.counts[proto.OpcodeRespawn] != 0 {
		t.Fatal("incorrect recovery baseline", pos, v.counts)
	}
	a, _ = compiledPlayer(t, ctx, f, p, "finch", "Finch", false)
	var bodies, drops int
	for _, entry := range a.entities {
		if entry.Pos.X != -46000 {
			continue
		}
		switch entry.Kind {
		case sim.KindCorpse:
			bodies++
		case sim.KindGroundItem:
			drops++
		}
	}
	if bodies != 1 || drops != 2 || !reflect.DeepEqual(saved, load()) || !reflect.DeepEqual(g, ground()) {
		t.Fatal("replayed death or duplicate ground", bodies, drops)
	}
	audit(1)
	p.signal(t, syscall.SIGTERM, true)
	audit(1)
	t.Log("verified one pending death, one corpse, two protected original stacks, one kill and no ledger writes")
}
