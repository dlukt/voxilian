package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestWebOnlyRestrictsMovingTargets(t *testing.T) {
	s := harmfulProfile("spider_web", 136, "wall")
	e, a, b := spellPair(t, EngineDeps{}, s, restoreProfile("deflect", 138))
	p, _ := e.registry.lookup(b)
	if err := e.relocate(p, world.Vec3{Z: -2}); err != nil {
		t.Fatal(err)
	}
	if err := e.PlayerMarkActedSinceEntry(b); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, 0, s.ID)
	steps(t, e, 3)
	if p.condition("spider_web", e.CurrentTick()) != nil {
		t.Fatal("stationary occupant")
	}
	move := func(seq uint32) {
		t.Helper()
		if _, err := e.SubmitMove(b, MoveIntent{InputSeq: seq, SampleTick: e.CurrentTick(), HeldDirs: MoveDirForward}); err != nil {
			t.Fatal(err)
		}
		e.Step()
	}
	move(1)
	web := p.condition("spider_web", e.CurrentTick())
	if web == nil || web.duration != 40 || p.speed != 0 || p.position.Z >= -2 || p.cannotAttack(e.CurrentTick()) {
		t.Fatal(web, p.speed, p.position)
	}
	payNow(t, e, b, b, 138)
	pos := p.position
	move(2)
	steps(t, e, 39)
	if p.position != pos || p.lastProcessedSeq != 2 || p.condition("spider_web", e.CurrentTick()) != nil {
		t.Fatal(p.position, p.lastProcessedSeq)
	}
	move(3)
	if p.position == pos {
		t.Fatal("movement still blocked")
	}
}

func TestPoisonFogRefreshResistAndPulse(t *testing.T) {
	s := harmfulProfile("poison_fog", 144, "wall")
	for _, ward := range []bool{false, true} {
		e, a, b := spellPair(t, EngineDeps{}, s, restoreProfile("resist_poison", 142))
		p, _ := e.registry.lookup(b)
		if err := e.relocate(p, world.Vec3{Z: -2}); err != nil {
			t.Fatal(err)
		}
		if err := e.PlayerMarkActedSinceEntry(b); err != nil {
			t.Fatal(err)
		}
		if ward {
			payNow(t, e, b, b, 142)
		}
		payNow(t, e, a, 0, s.ID)
		steps(t, e, 60)
		x := p.condition("poison", e.CurrentTick())
		if ward {
			if x != nil || p.vitals.Vigor != 100 {
				t.Fatal(x, p.vitals)
			}
			continue
		}
		if x == nil || x.start != 54 || x.duration != 3600 || x.amount != 5000 || x.next != 201 || p.vitals.Vigor != 80 {
			t.Fatal(x, p.vitals)
		}
		steps(t, e, 141)
		if p.vitals.HP != 35 || x.next != 401 {
			t.Fatal(x, p.vitals)
		}
	}
}

func TestFogIsPassiveAndExpires(t *testing.T) {
	s := restoreProfile("fog", 150)
	s.Target = "wall"
	var seen int
	e, a, b := spellPair(t, EngineDeps{Collision: openCollision{world.NoCombat}, WorldEvents: func(ev WorldEvent) {
		if ev.Removed {
			seen--
		} else {
			seen++
		}
	}}, s)
	p, _ := e.registry.lookup(b)
	if err := e.relocate(p, world.Vec3{Z: -2}); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, 0, s.ID)
	if seen != 9 {
		t.Fatal(seen)
	}
	for _, w := range e.walls[a] {
		if w.active || w.period != 0 || w.affected != nil || w.lifetime != 705 {
			t.Fatal(w)
		}
	}
	steps(t, e, 704)
	if seen != 9 || p.vitals.HP != 40 || p.cannotAttack(e.CurrentTick()) {
		t.Fatal(seen, p.vitals)
	}
	e.Step()
	if seen != 0 || len(e.walls) > 0 {
		t.Fatal(seen)
	}
}

func TestWebImmuneAndNormalCreatures(t *testing.T) {
	s := harmfulProfile("spider_web", 136, "wall")
	for _, flag := range []MobTraits{0, MobWebImmune} {
		e, a, _ := spellPair(t, EngineDeps{}, s)
		m := creature(1001, 0)
		m.Flags = flag | MobImmobile
		m.Spawns[0].Center = world.Vec3{Z: -2}
		if err := e.InstallPopulation([]MobProfile{m}); err != nil {
			t.Fatal(err)
		}
		p, _ := e.registry.lookup(e.population.slots[0].occupant)
		payNow(t, e, a, 0, s.ID)
		e.Step()
		p.position.Z -= 0.2
		e.Step()
		x := p.condition("spider_web", e.CurrentTick())
		if flag == 0 && (x == nil || x.duration != 60) || flag != 0 && x != nil {
			t.Fatal(flag, x)
		}
	}
}
