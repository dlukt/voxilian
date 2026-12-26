package sim

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestElusionUsesInstalledAtlas(t *testing.T) {
	w, err := world.LoadClassic("../../world.toml", "../../seed/world")
	if err != nil {
		t.Fatal(err)
	}
	var prompt string
	profile := SpellProfile{ID: 169, Level: 6, School: 5, Effect: "elusion", Target: "self", Mana: 1}
	e, a, _ := spellPair(t, EngineDeps{Collision: w, Notice: func(_ EntityID, text string) { prompt = text }}, profile)
	if err = e.InstallLandmarks(); err != nil {
		t.Fatal(err)
	}
	payNow(t, e, a, 0, 169)
	if !strings.Contains(prompt, "Bellmarsh") || strings.Contains(prompt, "Saltwind") {
		t.Fatal(prompt)
	}
	speech := ChatRequest{Speaker: ChatViewer{Entity: a}, Channel: ChatSpeech, Viewers: []ChatViewer{{Entity: a}}, Text: "Bellmarsh"}
	if _, err := speech.apply(e); err != nil {
		t.Fatal(err)
	}
	if prompt != "You arrive in Bellmarsh." {
		t.Fatal(prompt)
	}
	pos, err := e.Entity(a)
	if err != nil || pos.Position != (world.Vec3{X: 24, Z: 196}) {
		t.Fatal(pos, err)
	}
}
