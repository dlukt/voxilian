package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestDiagnosticsMigrationDetails(t *testing.T) {
	for _, err := range []error{context.DeadlineExceeded, context.Canceled} {
		if !errors.Is(migrationError("step", fmt.Errorf("private: %w", err)), err) {
			t.Fatal(err)
		}
	}
	if err := migrationError("deploy", &pgconn.PgError{Code: "malformed", Detail: "secret"}); err.Error() != "deploy failed" {
		t.Fatal("untrusted SQLSTATE")
	}
	failure := migrationError("deploy", &pgconn.PgError{Code: "23505", Message: "echoed", Detail: "secret"})
	if failure.Error() != "deploy failed (SQLSTATE 23505)" {
		t.Fatal("missing or unsafe diagnostics")
	}
}

func TestDiagnosticsHideDSN(t *testing.T) {
	const marker = "DO-NOT-PRINT"
	for _, dsn := range []string{"postgres://user:DO-NOT-PRINT@localhost:%zz/db", "host=127.0.0.1 password=DO-NOT-PRINT broken-field=DO-NOT-PRINT port=DO-NOT-PRINT"} {
		if m, err := OpenMigrator(t.Context(), dsn); m != nil || err == nil || strings.Contains(err.Error(), marker) {
			t.Error("migrator exposed a DSN")
		}
		if st, err := Open(t.Context(), dsn, nil); st != nil || err == nil || strings.Contains(err.Error(), marker) {
			t.Error("game exposed a DSN")
		}
	}
}
