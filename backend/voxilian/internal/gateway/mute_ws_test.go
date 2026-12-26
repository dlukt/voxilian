package gateway

import (
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
	"testing"
)

func TestLiveChatSanction(t *testing.T) {
	g := newPairGame(t)
	ctx := t.Context()
	if err := g.st.SetSanction(ctx, g.account, store.SanctionMute, &store.Sanction{Reason: "silence"}); err != nil {
		t.Fatal(err)
	}
	sendIntent(t, g.left, 117, 1, proto.Say{Channel: sim.ChatSpeech, Text: "blocked"}.Encode)
	expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
	if err := g.st.SetSanction(ctx, g.account, store.SanctionMute, nil); err != nil {
		t.Fatal(err)
	}
	sendIntent(t, g.left, 117, 2, proto.Say{Channel: sim.ChatSpeech, Text: "allowed"}.Encode)
	eventually(t, "speech after revoke", func() bool { return g.victim.count(209) >= 1 })
	for _, f := range g.victim.of(209) {
		_, d, err := proto.DecodeFrame(f.raw)
		if err != nil {
			t.Fatal(err)
		}
		m, err := proto.DecodeSaid(d)
		if err != nil || m.Text != "allowed" {
			t.Fatal(m, err)
		}
	}
}
