package sim

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestForesightOnlyDisclosesBandsPrivately(t *testing.T) {
	var dst EntityID
	var line string
	s := harmfulProfile("foresight", 112, "player")
	e, a, b := spellPair(t, EngineDeps{Notice: func(id EntityID, text string) { dst, line = id, text }}, s)
	p, _ := e.registry.lookup(b)
	p.durable.Spells = []PlayerAbilityState{{ID: 112, Ability: 1}, {ID: 8, Ability: 32}}
	p.durable.Skills = []PlayerAbilityState{{ID: 8, Ability: 90}, {ID: 5, Ability: 64}}
	payNow(t, e, a, b, s.ID)
	if dst != a || strings.Contains(line, "90") || strings.Contains(line, "64") {
		t.Fatal(dst, line)
	}
	for _, part := range []string{"spell 112 (knows of)", "spell 8 (mediocre)", "skill 8 (master)", "skill 5 (practitioner)"} {
		if strings.Count(line, part) != 1 {
			t.Fatal(part, line)
		}
	}
	steps(t, e, 40)
	e.notice = nil
	if _, err := e.BeginCast(a, b, s.ID); err == nil {
		t.Fatal("sold a reading with no private route")
	}
}

func TestEavesdropIsPrivateAndLimitedToPublicSpeech(t *testing.T) {
	s := restoreProfile("eavesdrop", 155)
	s.Target, s.Drain, s.DrainMS, s.Range = "self", 1, 500, 0
	e, a, b := spellPair(t, EngineDeps{}, s)
	speaker := fighter(t, e, 3, world.Vec3{X: 95}, 40, PlayerDurableState{})
	r := ChatRequest{Speaker: ChatViewer{Entity: speaker, Group: 2}, Viewers: []ChatViewer{{Entity: a}, {Entity: b}}, Text: "Hello"}
	check := func(ch uint8, n int) {
		t.Helper()
		r.Channel = ch
		heard, err := r.apply(e)
		if err != nil || len(heard) != n || n > 0 && heard[0] != a {
			t.Fatal(ch, heard, err)
		}
	}
	check(ChatSpeech, 0)
	payNow(t, e, a, a, s.ID)
	check(ChatSpeech, 1)
	check(ChatEmote, 0)
	check(ChatGroup, 0)
	check(ChatYell, 2)
	payNow(t, e, b, b, s.ID)
	check(ChatSpeech, 2)
	v, _, _ := e.PlayerVitalsOf(a)
	steps(t, e, 17)
	u, _, _ := e.PlayerVitalsOf(a)
	if u.Mana != v.Mana {
		t.Fatal(u, v)
	}
	steps(t, e, 1)
	u, _, _ = e.PlayerVitalsOf(a)
	if u.Mana != v.Mana-1 {
		t.Fatal(u, v)
	}
	p, _ := e.registry.lookup(b)
	e.breakTrance(p)
	check(ChatSpeech, 1)
	r.Muted = true
	if got, err := r.apply(e); err == nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
