package gateway

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func (g *pairGame) reconnectStudent(t *testing.T, services int) {
	t.Helper()
	_ = g.left.CloseNow()
	eventually(t, "old player released", func() bool { _, ok := g.env.reg.Get(g.leftSID); return !ok })
	g.leftSID, g.left, g.attacker = g.env.connect(t, g.account, "Rook")
	eventually(t, "new presence", func() bool {
		return g.attacker.count(211) == 1 && g.attacker.count(220) == services && g.attacker.count(204) == services+2
	})
}

func (g pairGame) trialWalk(t *testing.T, dir uint8, seq uint32) {
	t.Helper()
	snap, err := g.presence.Snapshot(g.leftSID)
	if err != nil {
		t.Fatal(err)
	}
	for i, held := range []uint8{dir, 0} {
		if _, err := g.eng.EnqueueMove(t.Context(), snap.EntityID, sim.MoveIntent{InputSeq: seq + uint32(i), HeldDirs: held, SampleTick: g.eng.CurrentTick()}); err != nil {
			t.Fatal(err)
		}
		g.advance()
		if held != 0 {
			for range 3 {
				g.advance()
			}
		}
	}
}

func TestTempleTrialsWebSocketPG(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		giver, recipient, lesson uint16
		z                        int64
		dir, back                uint8
		karma                    int32
		prior                    []int32
		task                     string
	}{
		{"shalille", 2001, 2002, 40, -8000, sim.MoveDirBackward, sim.MoveDirForward, 40, []int32{21, 31, 37}, "Deliver Shalille's message to the Qor tutor. You have 3h 0m 0s left."},
		{"qor", 2002, 2001, 49, 8000, sim.MoveDirForward, sim.MoveDirBackward, -40, []int32{45, 59, 65}, "Deliver Qor's message to the Shalille tutor. You have 2h 0m 0s left."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newPairGameWithEquipment(t, false, func(ch *store.NewCharacter) {
				ch.PosX, ch.PosZ, ch.Karma = -12000, tc.z, tc.karma
				ch.Spells = nil
				for _, id := range tc.prior {
					ch.Spells = append(ch.Spells, store.NewCharacterAbility{ID: id, Ability: 80})
				}
			}, tc.giver, tc.recipient)
			var seq uint32
			visit := func(ch uint8, text string) {
				seq++
				sendIntent(t, g.left, 117, seq, proto.Say{Channel: ch, Text: text}.Encode)
			}
			command := func(id uint16) string { return fmt.Sprintf("/trial %d %s", entityHandle(t, g.attacker, id), tc.name) }
			purchase := func() {
				seq++
				sendIntent(t, g.left, 114, seq, proto.Buy{Vendor: entityHandle(t, g.attacker, tc.giver), Listing: tc.lesson, Qty: 1}.Encode)
			}
			get := func() store.PlayerBootstrapRecoverySnapshot {
				data, err := g.st.LoadPlayerBootstrapRecovery(t.Context(), g.a)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			start := get()
			purchase()
			expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
			visit(sim.ChatSpeech, command(tc.giver))
			expectDenial(t, g.attacker, 2, proto.ErrorCodeProtocol)
			visit(0, "/trial 4294967295 "+tc.name)
			expectDenial(t, g.attacker, 3, proto.ErrorCodeInvalidHandle)
			visit(0, command(tc.recipient))
			expectDenial(t, g.attacker, 4, proto.ErrorCodeActionDenied)
			if get().ExpectedRevision != start.ExpectedRevision {
				t.Fatal("ineligible visit saved")
			}
			visit(0, command(tc.giver))
			g.serviceReply(t, g.attacker, 1, tc.task)
			running := get()
			if running.ExpectedRevision != start.ExpectedRevision+1 {
				t.Fatal(running)
			}
			visit(0, command(tc.giver))
			eventually(t, "read back objective", func() bool { return g.attacker.count(209) == 2 })
			if get().ExpectedRevision != running.ExpectedRevision {
				t.Fatal("status rewrote timer")
			}
			g.trialWalk(t, tc.dir, 1)
			visit(0, command(tc.recipient))
			g.serviceReply(t, g.attacker, 3, "Message delivered. Return to your tutor within three hours.")
			g.reconnectStudent(t, 2)
			seq = 0
			g.trialWalk(t, tc.back, 1)
			purchase()
			expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
			visit(0, command(tc.giver))
			g.serviceReply(t, g.attacker, 1, "Trial complete. You can now request the advanced lessons.")
			grant := get()
			var progress struct {
				Unlocks []string
				Trials  map[string]any `json:"lesson_trials"`
			}
			if err := json.Unmarshal(grant.Advancement, &progress); err != nil || len(progress.Trials) != 0 || !slices.Equal(progress.Unlocks, []string{tc.name + "_disciple"}) {
				t.Fatal(err, progress)
			}
			before := g.attacker.count(208)
			purchase()
			eventually(t, "ability update", func() bool { return g.attacker.count(208) > before })
			g.reconnectStudent(t, 2)
			end := get()
			if end.ExpectedRevision != grant.ExpectedRevision+1 || !slices.ContainsFunc(end.Spells, func(s store.CharacterSpellSnapshot) bool { return s.SpellID == int32(tc.lesson) && s.Ability > 0 }) || g.victim.count(209) != 0 {
				t.Fatal("lesson", end, g.victim.trace())
			}
		})
	}
}

func TestArmsmasterReturnWebSocketPG(t *testing.T) {
	// Restore a credited third hunt. Owner tests exercise all three
	// killing blows, including delayed receipts and failed writes.
	g := newPairGameWithEquipment(t, false, func(ch *store.NewCharacter) {
		ch.PosX = -10000
		ch.Advancement = []byte(`{"lesson_trials":{"scimitar":{"step":3,"credited":true,"deadline_ms":4102444800000}}}`)
		ch.Skills = []store.NewCharacterAbility{{ID: 451, Ability: 80}, {ID: 454, Ability: 80}, {ID: 455, Ability: 80}}
	}, 2007)
	mentor := entityHandle(t, g.attacker, 2007)
	buy := proto.Buy{Vendor: mentor, Listing: 32768 + 453, Qty: 1}
	sendIntent(t, g.left, 114, 1, buy.Encode)
	expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
	sendIntent(t, g.left, 117, 2, proto.Say{Text: fmt.Sprintf("/trial %d scimitar", mentor)}.Encode)
	g.serviceReply(t, g.attacker, 1, "Trial complete. You can now request the advanced lessons.")
	before := g.attacker.count(208)
	sendIntent(t, g.left, 114, 3, buy.Encode)
	eventually(t, "learned scimitar", func() bool { return g.attacker.count(208) > before })
	g.reconnectStudent(t, 1)
	end, err := g.st.LoadPlayerBootstrapRecovery(t.Context(), g.a)
	if err != nil || !slices.ContainsFunc(end.Skills, func(s store.CharacterSkillSnapshot) bool { return s.SkillID == 453 && s.Ability > 0 }) {
		t.Fatal(end, err)
	}
}

func TestTrialCommands(t *testing.T) {
	for _, bad := range []string{"", "1", "1 ", "0 qor", "-1 shalille", "01 qor", "4294967296 scimitar", "1  qor", "1 Qor", "1 qor ", "1 qor\n", "1 shalille_disciple", "1\tqor", "1 unknown"} {
		if _, _, ok := parseTrial(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, name := range []string{"shalille", "qor", "scimitar"} {
		id, trial, ok := parseTrial("4294967295 " + name)
		if !ok || id != ^uint32(0) || trial != name {
			t.Fatal(id, trial, ok)
		}
	}
	if !reservedService(" /TRIAL 1 qor") {
		t.Fatal("unreserved trial")
	}
}
