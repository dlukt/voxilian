package sim

import "testing"

func auraProfile() SpellProfile {
	return SpellProfile{ID: 52, School: 3, Level: 1, Target: "room", Effect: "antimagic_aura", Mana: 4, Range: 20}
}

func TestAntimagicAuraGearAndConvergence(t *testing.T) {
	aura := auraProfile()
	song := songProfile("mana_convergence", 131, 3)
	focus := restoreProfile("mana_focus", 7)
	e, a, b := spellPair(t, EngineDeps{}, aura, song, focus)
	p, _ := e.registry.lookup(a)
	q, _ := e.registry.lookup(b)
	q.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
	payNow(t, e, a, a, 52)
	f := e.roomAt(q, aura.Effect)
	if f == nil || f.power != 51 || f.duration != 55*20 {
		t.Fatal(f)
	}
	if got := e.spellPower(q, focus, 80, 10); got != 10 {
		t.Fatal("gear before zero floor", got)
	}
	if got := e.spellPower(q, focus, 80, -1); got != 1 {
		t.Fatal("minimum", got)
	}
	if got := e.spellPower(q, song, 80, 0); got != 63 {
		t.Fatal("song exception", got)
	}
	payNow(t, e, b, b, song.ID)
	if got := e.spellPower(p, focus, 80, 10); got != 58 {
		t.Fatal("area net effect", got)
	}
	if got := e.spellPower(p, aura, 80, 0); got != 1 {
		t.Fatal("aura exception", got)
	}
	e.stopChannel(b)
	steps(t, e, 40)
	if _, err := e.BeginCast(a, a, aura.ID); err == nil {
		t.Fatal("duplicate aura")
	}
	steps(t, e, 1060)
	if e.roomAt(p, aura.Effect) != nil || e.spellPower(p, focus, 80, 0) != 42 {
		t.Fatal("expired")
	}
}

func TestAntimagicCreatureActions(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 40, 2000)
	p, _ := e.registry.lookup(id)
	m, _ := e.registry.lookup(1)
	f, err := e.startArea(p, &pendingCast{spell: auraProfile(), power: 20}, 10000)
	if err != nil {
		t.Fatal(err)
	}
	e.rng = &scriptRNG{vals: []uint64{100}}
	if e.tryMobCast(m, p, 0) || m.mob.mana != 12 {
		t.Fatal("aura failed to reduce spell probability")
	}
	m.mob.slot.profile.Flags |= MobIceSpear
	e.rng = &scriptRNG{vals: []uint64{5}}
	if e.tryMobMissile(m, p, 0) {
		t.Fatal("aura failed to reduce missile probability")
	}
	e.endArea(f)
	if !e.tryMobMissile(m, p, 0) {
		t.Fatal("ordinary missile chance")
	}
	e.rng = &scriptRNG{vals: []uint64{100}}
	if !e.tryMobCast(m, p, 0) {
		t.Fatal("ordinary spell chance")
	}
}
