package gateway

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func reapWorld(t *testing.T, n int, commit func(context.Context, int64) error) *SessionReaper {
	t.Helper()
	r := session.NewRegistry()
	p, err := NewPresenceRegistry(testPolicy())
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		account := int64(i)
		sid := r.Create(nil)
		char := 100 + account
		if err = r.Authenticate(sid, fmt.Sprint(i), account, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err = r.BeginEnterWorld(sid, char); err != nil {
			t.Fatal(err)
		}
		if err = r.CompleteEnterWorld(sid, char); err != nil {
			t.Fatal(err)
		}
		if _, err = p.Activate(sid, char, sim.EntityID(i), world.CellCoord{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	re, err := NewSessionReaper(r, p, WorldExitFunc(func(ctx context.Context, sid session.ID, account, char int64) error {
		snap, ok := r.Get(sid)
		if !ok || !snap.HasCharacter || snap.CharacterID != char || snap.AccountID != account {
			t.Error("early registry removal")
		}
		if err := commit(ctx, account); err != nil {
			return err
		}
		_, err := p.Deactivate(sid)
		return err
	}))
	if err != nil {
		t.Fatal(err)
	}
	return re
}

func TestReapAllRetained(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls [13]atomic.Int32
		var active, peak atomic.Int32
		retry := errors.New("flush")
		re := reapWorld(t, 12, func(ctx context.Context, account int64) error {
			n := active.Add(1)
			defer active.Add(-1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			time.Sleep(time.Millisecond)
			if calls[account].Add(1) < 3 && account == 2 {
				return retry
			}
			return nil
		})
		re.registry.Create(nil)
		if err := re.Reap(2, "disconnect"); !errors.Is(err, retry) {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		for range 2 {
			if err := re.ReapAll(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if peak.Load() < 2 || peak.Load() > 4 || active.Load() != 0 || re.registry.GuardCount() != 0 || re.registry.Len() != 0 || re.presence.Len() != 0 {
			t.Fatal("unbounded or incomplete", peak.Load(), active.Load())
		}
		for i := 1; i <= 12; i++ {
			if calls[i].Load() != 1 && i != 2 || calls[2].Load() != 3 {
				t.Fatal("repeated or lost", i, calls[i].Load())
			}
		}
	})
}

func TestReapAllDeadline(t *testing.T) {
	for _, stage := range []string{"guard", "store", "retry"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				stuck := true
				refusal := errors.New("storage unavailable")
				re := reapWorld(t, 2, func(attempt context.Context, id int64) error {
					if id == 2 || !stuck {
						return nil
					}
					if stage == "retry" {
						return refusal
					}
					if stage == "guard" {
						t.Error("entered critical section")
					}
					<-attempt.Done()
					return attempt.Err()
				})
				release := func() {}
				if stage == "guard" {
					release = re.registry.LockAccount(1)
				}
				err := re.ReapAll(ctx)
				if !errors.Is(err, context.DeadlineExceeded) || stage == "retry" && !errors.Is(err, refusal) || time.Since(start) != time.Second {
					t.Fatal(err, time.Since(start))
				}
				if v, ok := re.registry.Get(1); !ok || !v.HasCharacter || re.registry.Len() != 1 || re.presence.Len() != 1 {
					t.Fatal("lost pending cleanup")
				}
				release()
				stuck = false
				if err := re.ReapAll(t.Context()); err != nil || re.registry.Len() != 0 || re.presence.Len() != 0 || re.registry.GuardCount() != 0 {
					t.Fatal("recovery", err)
				}
			})
		})
	}
}

func TestReapAllRejectsOrphan(t *testing.T) {
	re := reapWorld(t, 1, func(context.Context, int64) error { return nil })
	re.registry.Remove(1)
	if err := re.ReapAll(t.Context()); err == nil || re.presence.Len() != 1 {
		t.Fatal("reported success despite orphaned player", err)
	}
}

func TestReapAllRetiresWriterBeforeRegistry(t *testing.T) {
	for _, stage := range []string{"connected", "in_world"} {
		t.Run(stage, func(t *testing.T) {
			f := newOutboundFixture(t, tinyPolicy(4, 262144, 5*time.Second, 5*time.Second))
			p, err := NewPresenceRegistry(testPolicy())
			if err != nil {
				t.Fatal(err)
			}
			if stage == "in_world" {
				if err = f.reg.Authenticate(f.sid, "test", 1, time.Now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
				if err = f.reg.BeginEnterWorld(f.sid, 2); err != nil {
					t.Fatal(err)
				}
				if err = f.reg.CompleteEnterWorld(f.sid, 2); err != nil {
					t.Fatal(err)
				}
				if _, err = p.Activate(f.sid, 2, 3, world.CellCoord{}, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			re, err := NewSessionReaper(f.reg, p, WorldExitFunc(func(_ context.Context, sid session.ID, _, _ int64) error {
				if n, _ := f.resident(); n != 2 {
					t.Error("writer retired before durable exit")
				}
				_, err := p.Deactivate(sid)
				return err
			}))
			if err != nil {
				t.Fatal(err)
			}
			f.hold()
			if result, err := f.oc.TryState(f.sid, StateKey{ID: 1}, proto.OpcodeEntityMove, proto.MessageVersion1, payloadOf(1, 64)); err != nil || result != StateQueued {
				t.Fatal("state admission", result, err)
			}
			f.waitParked(t, 1)
			waiter := f.sendAsync(t, 2, 64)
			waitUntil(t, "reliable waiter admitted", func() bool { n, _ := f.resident(); return n == 2 })
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if err = re.ReapAll(ctx); err != nil || f.reg.Len() != 0 {
				t.Fatal("retirement", err)
			}
			f.releaseAll()
			waitUntil(t, "writer stopped", f.pumpExited)
			if f.tr.closeNowCount() != 0 || f.tr.recordedCount() != 0 {
				t.Fatal("writer touched the retired transport")
			}
			if err = <-waiter; !errors.Is(err, ErrOutboundClosed) {
				t.Fatalf("queued waiter after retirement: %v", err)
			}
			if _, _, dropped := f.obs.snapshot(); len(dropped) != 0 {
				t.Fatal("shutdown classified as slow client", dropped)
			}
		})
	}
}
