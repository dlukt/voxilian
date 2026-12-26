package sim

import "testing"

func feignProfile() SpellProfile {
	s := formProfile("feign_death", 142)
	s.Drain, s.DrainMS, s.CastMS = 5, 5000, 0
	return s
}

func TestFeignedBodyAndChannel(t *testing.T) {
	s := feignProfile()
	e, a, b := spellPair(t, EngineDeps{}, s)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	beast := creature(1, 2)
	if err := e.InstallPopulation([]MobProfile{beast}); err != nil {
		t.Fatal(err)
	}
	mob, _ := e.registry.lookup(3)
	if !e.canPursue(mob, p) {
		t.Fatal("baseline pursuit")
	}
	if err := e.applyMorph(p, &pendingCast{spell: formProfile("morph", 104), power: 40}, &beast); err != nil {
		t.Fatal(err)
	}
	if err := e.playDead(p, &pendingCast{spell: s, power: 40}); err != nil {
		t.Fatal(err)
	}
	if e.canPursue(mob, p) || p.morph(0) != nil || p.vitals.MaxHP != 40 || p.lifeState != PlayerLifeAlive {
		t.Fatal("feigned pursuit or persistent morph")
	}
	if state := q.look(0).Project(p.look(0), KindPlayer); state != (VisualState{Flags: 32, Kind: KindCorpse}) {
		t.Fatal(state)
	}
	if _, err := e.combatTarget(a); err != nil {
		t.Fatal(err)
	}
	l, err := e.defenderLoadout(q, p)
	if err != nil || len(l.defense) != 1 || l.defense[0].DefensePower != 120 {
		t.Fatal(l, err)
	}
	before := p.vitals.Mana
	steps(t, e, 99)
	if p.vitals.Mana != before {
		t.Fatal(p.vitals)
	}
	e.Step()
	if p.vitals.Mana != before-5 {
		t.Fatal(p.vitals)
	}
	if _, _, err = e.PlayerLoseHealth(a, 1, false); err != nil {
		t.Fatal(err)
	}
	if e.channel(a) != nil || p.look(100).Override != (VisualState{}) || !e.canPursue(mob, p) {
		t.Fatal("interruption left a feigned corpse")
	}
}
