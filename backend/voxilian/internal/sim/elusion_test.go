package sim

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestElusionConsumesOnePrivateSpokenAnswer(t *testing.T) {
	for _, answer := range []string{" Bellmarsh ", "not offered", "", "hurt"} {
		var got []string
		var recipient EntityID
		sites := []world.TravelSite{{Name: "Saltwind"}, {Name: "Bellmarsh", Position: world.Vec3{X: 110}}, {Name: "High Haven", Position: world.Vec3{X: -410}}}
		profile := SpellProfile{ID: 169, Level: 6, School: 5, Effect: "elusion", Target: "self", Mana: 1}
		e, a, b := spellPair(t, EngineDeps{TravelSites: sites, Notice: func(id EntityID, text string) { recipient = id; got = append(got, text) }}, profile)
		sites[1].Name = "forged"
		payNow(t, e, a, 0, 169)
		p, _ := e.registry.lookup(a)
		if p.vitals.Mana != 19 || len(got) != 1 || !strings.Contains(got[0], "Bellmarsh") || !strings.Contains(got[0], "High Haven") || strings.Contains(got[0], "Saltwind") || recipient != a || p.trance == nil {
			t.Fatal(got, recipient)
		}
		speech := ChatRequest{Speaker: ChatViewer{Entity: a}, Channel: ChatSpeech, Viewers: []ChatViewer{{Entity: a}, {Entity: b}}, Text: answer}
		switch answer {
		case "":
			steps(t, e, 599)
			if p.trance == nil {
				t.Fatal("early timeout")
			}
			e.Step()
		case "hurt":
			if _, _, err := e.PlayerLoseHealth(a, 1, false); err != nil {
				t.Fatal(err)
			}
		default:
			speech.Muted = true
			if _, err := speech.apply(e); err == nil || p.trance == nil {
				t.Fatal("muted answer consumed")
			}
			speech.Muted = false
			if audience, err := speech.apply(e); err != nil || len(audience) != 0 {
				t.Fatal(audience, err)
			}
		}
		if p.trance != nil || (p.position.X == 110) != (answer == " Bellmarsh ") || len(got) != 2 || recipient != a {
			t.Fatal(answer, p.position, p.vitals, got)
		}
		speech.Text = "High Haven"
		if audience, err := speech.apply(e); err != nil || len(audience) == 0 || p.position.X == -410 {
			t.Fatal("stale prompt", audience, err)
		}
	}
}
func TestTravelSiteValidation(t *testing.T) {
	for _, name := range []string{"home", "Bad\nname", "  Pier", "", strings.Repeat("x", 50)} {
		_, err := NewEngine(EngineConfig{TickHz: 20}, EngineDeps{Clock: newManualClock(), RunGate: staticGate{true}, RNG: &scriptRNG{}, Collision: openCollision{}, TravelSites: []world.TravelSite{{Name: "Home"}, {Name: name, Position: world.Vec3{X: 33}}}})
		if err == nil {
			t.Fatal(name)
		}
	}
}
