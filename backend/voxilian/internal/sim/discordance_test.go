package sim

import (
	"errors"
	"testing"
)

func discordProfile() SpellProfile {
	s := fieldProfile("discordance", 43)
	s.School = 3
	return s
}

func TestDiscordanceFieldOrderAndSongChance(t *testing.T) {
	for _, draw := range []uint64{23, 24} {
		d := discordProfile()
		song := songProfile("invigorate", 175, 1)
		e, a, b := spellPair(t, EngineDeps{}, song, d)
		p, _ := e.registry.lookup(a)
		q, _ := e.registry.lookup(b)
		if _, err := e.BeginCast(a, a, d.ID); !errors.Is(err, ErrActionDenied) || p.change != nil {
			t.Fatal(err)
		}
		steps(t, e, 40)
		q.durable.Items = []PlayerInventoryItemState{reagentStack(1, 3055, 1)}
		light, err := e.startArea(q, areaCast("light", 50), 10000)
		if err != nil {
			t.Fatal(err)
		}
		payNow(t, e, b, b, song.ID)
		old := e.channel(b)
		// 51 power. A 51 roll preserves the first field. Jala's
		// threshold is 25 with a strict comparison.
		rng := &scriptRNG{vals: []uint64{0, 50, draw}}
		e.rng = rng
		payNow(t, e, a, a, d.ID)
		if rng.at != 3 || light.ended || old.ended != (draw == 23) || (e.channel(b) == nil) != old.ended {
			t.Fatal(draw, rng.at, light.ended, old.ended)
		}
	}
}
func TestYetiDiscordanceChecksAndAutomaticRemoval(t *testing.T) {
	var events []CombatEvent
	e, id := mobCaster(t, &events, &scriptRNG{}, 100, 0)
	s := discordProfile()
	s.Mana, s.CastMS = 8, 1000
	e.spells = func(id uint16) (SpellProfile, bool) { return s, id == 43 }
	m, _ := e.registry.lookup(1)
	p, _ := e.registry.lookup(id)
	m.mob.slot.profile.Spells = []MobSpell{{ID: 43, Chance: 50}}
	if e.tryMobCast(m, p, 0) {
		t.Fatal("empty area")
	}
	f, err := e.startArea(p, areaCast("light", 50), 10000)
	if err != nil {
		t.Fatal(err)
	}
	e.rng = &scriptRNG{vals: []uint64{50}}
	if e.tryMobCast(m, p, 0) {
		t.Fatal("51 should fail")
	}
	e.rng = &scriptRNG{vals: []uint64{49, 99}}
	if !e.tryMobCast(m, p, 0) || f.ended || m.trance == nil {
		t.Fatal("cast did not start")
	}
	m.mob.ai.attackDue = 100
	steps(t, e, 15)
	if !f.ended || m.trance != nil || len(events) != 2 || events[1].Effect != EffectCastResolved || events[1].Amount != 1 {
		t.Fatal(events, m.trance, f)
	}
}
