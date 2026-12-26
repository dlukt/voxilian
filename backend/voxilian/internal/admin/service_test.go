package admin_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/admin"
)

func TestOperatorPolicyAndAudit(t *testing.T) {
	var buf bytes.Buffer
	enabled := true
	var calls []admin.Command
	actor := admin.Actor{AccountID: 9, Subject: "private-actor", Authorized: true}
	svc := admin.Service{
		Logger: slog.New(slog.NewJSONHandler(&buf, nil)),
		Ready:  func() bool { return enabled },
		Execute: func(ctx context.Context, a admin.Actor, c admin.Command) admin.Result {
			if a != actor {
				t.Error("wrong actor")
			}
			calls = append(calls, c)
			return admin.Result{Status: admin.Success, TargetAccount: 42, TargetCharacter: 77}
		},
	}
	check := func(a admin.Actor, args []string, want admin.Status, allowed bool) {
		t.Helper()
		n := len(calls)
		if got := svc.Run(t.Context(), a, args); got != want {
			t.Errorf("%q => %v, want %v", args, got, want)
		}
		if allowed {
			n++
		}
		if len(calls) != n {
			t.Errorf("%q ran unexpectedly or missed execution", args)
		}
	}
	check(admin.Actor{AccountID: 9, Subject: "private-actor"}, []string{"private-garbage"}, admin.Denied, false)
	check(admin.Actor{Authorized: true}, []string{"save-now"}, admin.Denied, false)
	check(actor, []string{"private-garbage"}, admin.Invalid, false)
	check(actor, []string{"ban", "private-actor", "1", "private-self"}, admin.Denied, false)
	check(actor, []string{"kick", "private-actor"}, admin.Denied, false)
	check(actor, []string{"ban", "private-target", "600", "private-reason"}, admin.Success, true)
	check(actor, []string{"create-character", "private-target", "1", "private-name"}, admin.Success, true)
	enabled = false
	check(actor, []string{"save-now"}, admin.Unavailable, false)
	enabled = true
	for _, dev := range []bool{false, true} {
		for _, flag := range []bool{false, true} {
			svc.Development, svc.AllowGive = dev, flag
			want := admin.Denied
			if dev && flag {
				want = admin.Success
			}
			check(actor, []string{"give", "private-target", "1", "2", "100"}, want, dev && flag)
		}
	}
	svc.Execute = nil
	check(actor, []string{"save-now"}, admin.Unavailable, false)
	if len(calls) != 3 || calls[0].Reason != "private-reason" {
		t.Fatal("command delivery")
	}
	log := buf.String()
	if strings.Contains(log, "private-") {
		t.Fatal("sensitive argument leaked")
	}
	for _, key := range []string{`"action":"revoke"`, `"actor":9`, `"target_account":42`, `"target_character":77`, `"status":"denied"`, `"status":"unavailable"`, `"qty":100`, `"proto":2`, `"seconds":600`} {
		if !strings.Contains(log, key) {
			t.Error("audit missing", key)
		}
	}
}

func TestOperatorStatusRegistry(t *testing.T) {
	for i, s := range []admin.Status{admin.Success, admin.Denied, admin.Invalid, admin.Missing, admin.Conflict, admin.Unavailable} {
		if int(s) != i || s.String() == "" {
			t.Error(i, s)
		}
	}
}
