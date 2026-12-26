package admin_test

import (
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/admin"
)

func TestCommandVocabulary(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want admin.Command
	}{
		{[]string{"create-account", "sub"}, admin.Command{Action: admin.CreateAccount, Subject: "sub"}},
		{[]string{"create-character", "sub", "1", "The Traveller"}, admin.Command{Action: admin.CreateCharacter, Subject: "sub", Slot: 1, Name: "The Traveller"}},
		{[]string{"grant", "access", "sub"}, admin.Command{Action: admin.Grant, Scope: admin.Access, Subject: "sub"}},
		{[]string{"grant", "chat", "sub"}, admin.Command{Action: admin.Grant, Scope: admin.Chat, Subject: "sub"}},
		{[]string{"revoke", "chat", "sub", "0", "test reason"}, admin.Command{Action: admin.Revoke, Scope: admin.Chat, Subject: "sub", Reason: "test reason"}},
		{[]string{"revoke", "access", "sub", "31536000", "test"}, admin.Command{Action: admin.Revoke, Scope: admin.Access, Subject: "sub", Seconds: 31536000, Reason: "test"}},
		{[]string{"ban", "sub", "60", "game rules"}, admin.Command{Action: admin.Revoke, Scope: admin.Access, Subject: "sub", Seconds: 60, Reason: "game rules"}},
		{[]string{"kick", "sub"}, admin.Command{Action: admin.Kick, Subject: "sub"}},
		{[]string{"save-now"}, admin.Command{Action: admin.SaveNow}},
		{[]string{"spawn", "65535", "-423", "12"}, admin.Command{Action: admin.Spawn, Proto: 65535, X: -423, Z: 12}},
		{[]string{"teleport", "sub", "0", "123", "-6"}, admin.Command{Action: admin.Teleport, Subject: "sub", X: 123, Z: -6}},
		{[]string{"give", "sub", "1", "3", "65535"}, admin.Command{Action: admin.Give, Subject: "sub", Slot: 1, Proto: 3, Quantity: 65535}},
	} {
		got, err := admin.Parse(tc.args)
		if err != nil || got != tc.want {
			t.Errorf("%q => %+v %v", tc.args, got, err)
		}
		if _, err := admin.Parse(append(tc.args, "extra")); err == nil {
			t.Errorf("%q accepted extra argument", tc.args)
		}
		if _, err := admin.Parse(tc.args[:len(tc.args)-1]); err == nil {
			t.Errorf("%q missing argument", tc.args)
		}
	}
}

func TestRejectInvalidCommands(t *testing.T) {
	for _, args := range [][]string{
		nil, {}, {"save-now ", "1"}, {"SAVE-NOW"}, {"create-account", ""}, {"create-account", "a b"}, {"kick", "é"}, {"kick", strings.Repeat("x", 256)},
		{"create-character", "s", "2", "Test"}, {"create-character", "s", "1", "\x00"},
		{"grant", "vox-admin", "s"}, {"revoke", "role", "s", "1", "a"}, {"ban", "s", "-1", "bad"}, {"ban", "s", "31536001", "bad"},
		{"ban", "s", "0", "  "}, {"ban", "s", "1", "a\nb"}, {"ban", "s", "1", strings.Repeat("x", 257)}, {"ban", "s", "1", "\xff"},
		{"spawn", "0", "0", "0"}, {"spawn", "65536", "1", "1"}, {"spawn", "1", "1.5", "2"}, {"spawn", "1", "0", "1e4"},
		{"teleport", "s", "01", "0", "1"}, {"teleport", "s", "1", "2147483648", "100"},
		{"give", "s", "0", "1", "0"}, {"give", "s", "0", "1", "65536"}, {"give", "s", "0", "0x01", "1"},
	} {
		if c, err := admin.Parse(args); err == nil || c != (admin.Command{}) {
			t.Errorf("accepted or partially parsed %q", args)
		}
	}
}
