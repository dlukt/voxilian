package session_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dlukt/voxilian/internal/session"
)

func TestAccountGuardContention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := session.NewRegistry()
		held := r.LockAccount(4)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		first := make(chan error, 1)
		go func() {
			release, err := r.LockAccountContext(ctx, 4)
			if release != nil {
				release()
			}
			first <- err
		}()
		second := make(chan func(), 1)
		go func() { second <- r.LockAccount(4) }()
		synctest.Wait()
		other, err := r.LockAccountContext(ctx, 5)
		if err != nil || r.GuardCount() != 2 {
			t.Fatal("unrelated account", err, r.GuardCount())
		}
		other()
		if err := <-first; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(second) != 0 || r.GuardCount() != 1 {
			t.Fatal("cancellation invalidated active lock")
		}
		held()
		release := <-second
		if r.GuardCount() != 1 {
			t.Fatal("missing successor")
		}
		release()
		if r.GuardCount() != 0 {
			t.Fatal("leaked guard")
		}
		if release, err := r.LockAccountContext(ctx, 4); release != nil || !errors.Is(err, context.DeadlineExceeded) || r.GuardCount() != 0 {
			t.Fatal("expired guard admitted", err)
		}
	})
}
