package persist

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestQuiescenceDrainsEarnedProgressionPG(t *testing.T) {
	pool, q := openPG(t)
	ctx := t.Context()
	st, err := store.New(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	cid := pgAccountChar(t, q, "quiet", "Calm")
	if _, err = pool.Exec(ctx, `UPDATE characters SET might=30,vitals='{"hp":20,"base_max":20,"max":20,"mana":20,"max_mana":20,"vigor":20,"threshold":80,"exertion":0,"stomach":0}';
 INSERT INTO skill_protos(id,division,level,exertion,params,version) VALUES(405,1,1,1,'{}',1);
 INSERT INTO character_skills(character_id,skill_id,ability,atrophy_flag) SELECT id,405,7,true FROM characters`); err != nil {
		t.Fatal(err)
	}
	var p *Players
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: captureTestClock{}, RNG: disarmRolls{}, Collision: liveDeathCollision{}, RunGate: captureTestRunGate{},
		Progression: sim.Progression{
			Lookup: func(ref sim.AbilityRef) (sim.AbilityProfile, bool) {
				return sim.AbilityProfile{School: 7, Level: 1, Chance: 100, Requisite: "might"}, ref.ID == 405
			},
			NowMS: func() int64 { return 1000 }, Submit: func(c sim.PlayerChange) bool { return p.SubmitGain(c) },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err = NewPlayers(st, e, mustSaverForPersist(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.LoadPlayerBootstrap(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := e.AddPlayerEntityWithRecovery(b)
	if err != nil {
		t.Fatal(err)
	}
	run := runCorpseOwner(t, e, snap.ID)
	p.permits <- struct{}{}
	if _, err = e.EnqueuePersonalAction(run, snap.ID, sim.PersonalAction{Kind: sim.UseSkill, SkillID: 405}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.EnqueuePlayerView(run, snap.ID); !errors.Is(err, sim.ErrPlayerBusy) {
		t.Fatal("proposal missing", err)
	}
	p.Ready = func() bool { return false }
	short, cancel := context.WithTimeout(run, 30*time.Millisecond)
	defer cancel()
	if err = p.Quiesce(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	<-p.permits
	if err = p.Quiesce(run); err != nil {
		t.Fatal(err)
	}
	if err = p.DrainChanges(run); err != nil {
		t.Fatal(err)
	}
	if err = p.SaveNow(run); !errors.Is(err, sim.ErrPersistenceUnavailable) {
		t.Fatal("new work admitted", err)
	}
	if err = p.RetirePlayer(run, cid, snap.ID); err != nil {
		t.Fatal(err)
	}
	if err = p.Release(run, cid); err != nil {
		t.Fatal(err)
	}
	r, err := st.LoadPlayerBootstrapRecovery(ctx, cid)
	if err != nil || len(r.Skills) != 1 || r.Skills[0].Ability != 8 || r.ExpectedRevision != 2 || e.CurrentTick() != 0 {
		t.Fatal(r, err, e.CurrentTick())
	}
}
