package store

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestVerifiedDatabaseConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for _, mode := range []string{"disable", "prefer", "allow", "require", "verify-ca"} {
		db := Database{DSN: "postgres://game:DO-NOT-PRINT@" + ln.Addr().String() + "/world?sslmode=" + mode, RequireVerifiedTLS: true}
		if st, err := db.Open(ctx, nil); st != nil || !errors.Is(err, ErrDatabaseTLS) {
			t.Fatalf("pool %s: %v", mode, err)
		}
		if m, err := db.OpenMigrator(ctx); m != nil || !errors.Is(err, ErrDatabaseTLS) {
			t.Fatalf("migration %s: %v", mode, err)
		}
	}
	if err = ln.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	conn, err := ln.Accept()
	if err == nil {
		conn.Close()
		t.Fatal("dialed despite insecure configuration")
	}
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatal(err)
	}
	for _, test := range []struct {
		dsn string
		ok  bool
	}{
		{"host=db1,db2 user=game dbname=world sslmode=verify-full", true},
		{"postgres://game@127.0.0.1/world?sslmode=verify-full", true},
		{"host=/tmp,db user=game dbname=world sslmode=verify-full", false},
		{"host=db,/tmp user=game dbname=world sslmode=verify-full", false},
		{"postgres://DO-NOT-PRINT@%zz", false},
	} {
		_, err := (Database{DSN: test.dsn, RequireVerifiedTLS: true}).config()
		if (err == nil) != test.ok || err != nil && strings.Contains(err.Error(), "DO-NOT-PRINT") {
			t.Fatalf("unexpected TLS decision: %v", err)
		}
	}
}
