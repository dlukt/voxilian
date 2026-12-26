package sim

import (
	"errors"
	"slices"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestDistrictRejectsRemoteTargetsAndLocalSpeech(t *testing.T) {
	w := liveWorld(t)
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Collision: w})
	a := fighter(t, e, 1, world.Vec3{X: -184}, 40, PlayerDurableState{})
	b := fighter(t, e, 2, world.Vec3{X: -224}, 40, PlayerDurableState{})
	near := fighter(t, e, 3, world.Vec3{X: -183}, 40, PlayerDurableState{})
	for _, ch := range []uint8{ChatSpeech, ChatYell, ChatEmote, ChatGroup} {
		r := ChatRequest{Speaker: ChatViewer{Entity: a, Group: 3}, Channel: ch, Text: "Who is there?", Viewers: []ChatViewer{{Entity: b, Group: 3}, {Entity: near, Group: 3}}}
		audience, err := r.apply(e)
		if err != nil || !slices.Contains(audience, near) || slices.Contains(audience, b) != (ch == ChatGroup) {
			t.Fatal(ch, audience, err)
		}
	}
	if _, err := e.CheckPlayerTarget(TargetCheck{Source: a, Target: b, Reach: 96, Magic: true}); !errors.Is(err, ErrActionDenied) {
		t.Fatal("cross-district magic", err)
	}
}
