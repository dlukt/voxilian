package cmd

import (
	"bytes"
	"strings"
	"testing"
)

// TestMigrateCommandTree proves the migrate hierarchy exists with the
// release commands (behavior is covered by store migrator tests and
// the hosted binary run).
func TestMigrateCommandTree(t *testing.T) {
	root := newMigrateCmd()
	want := map[string]bool{"up": false, "down": false, "status": false, "grant-runtime": false}
	for _, sub := range root.Commands() {
		if _, ok := want[sub.Name()]; !ok {
			t.Fatalf("unexpected subcommand %q", sub.Name())
		}
		want[sub.Name()] = true
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("missing subcommand %q", name)
		}
	}
}

func TestMigrateRuntimeRedaction(t *testing.T) {
	t.Setenv("VOX_PG_DSN", "postgres://DO-NOT-PRINT@%zz")
	for _, args := range [][]string{{"grant-runtime"}, {"grant-runtime", "one", "two"}, {"grant-runtime", "DO-NOT-PRINT"}} {
		cmd := newMigrateCmd()
		var log bytes.Buffer
		cmd.SetOut(&log)
		cmd.SetErr(&log)
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || strings.Contains(log.String()+err.Error(), "DO-NOT-PRINT") {
			t.Fatal("invalid request accepted or a secret leaked")
		}
		if len(args) == 2 && !strings.Contains(err.Error(), "database configuration") {
			t.Fatal("failed before checking DSN", err)
		}
	}
}
