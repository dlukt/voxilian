package gateway

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/character"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
)

// Keep the guard occupied until after the first positive admission
// check. No operation waiting behind it may use that stale decision.
func contentionCutoff(t *testing.T, r *session.Registry, h MessageHandler, ready *func() bool, sid session.ID, raw []byte, sends *sendRecorder) {
	t.Helper()
	hdr, payload, err := proto.DecodeFrame(raw)
	if err != nil {
		t.Fatal(err)
	}
	var down atomic.Bool
	checked := make(chan struct{})
	once := sync.Once{}
	*ready = func() bool {
		ok := !down.Load()
		once.Do(func() { close(checked) })
		return ok
	}
	unlock := r.LockAccount(42)
	result := make(chan error, 1)
	ctx := t.Context()
	go func() { result <- h.Handle(ctx, sid, hdr, payload, sends.send) }()
	select {
	case <-checked:
	case <-time.After(3 * time.Second):
		unlock()
		t.Fatal("missing initial check")
	}
	down.Store(true)
	unlock()
	select {
	case err = <-result:
		if clientErrorOf(t, err).Code != proto.ErrorCodeRetry || len(sends.all()) != 0 || r.GuardCount() != 0 {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("account guard retained")
	}
}

func TestLifecycleReadinessWhileContended(t *testing.T) {
	t.Run("delete", func(t *testing.T) {
		f := newHandlerFixture(t)
		sid := f.authSession(t, 42, 0, session.StateAuthenticated)
		f.chars.desc = character.Descriptor{ID: 500, Revision: 7}
		contentionCutoff(t, f.reg, f.h, &f.h.Ready, sid, encodeDelete(t, 0), f.sends)
		if reads, writes := f.chars.counts(); reads != 0 || writes != 0 {
			t.Fatal(reads, writes)
		}
	})
	t.Run("leave", func(t *testing.T) {
		f := newHandlerFixture(t)
		sid := f.authSession(t, 42, 500, session.StateInWorld)
		contentionCutoff(t, f.reg, f.h, &f.h.Ready, sid, encodeLeave(t), f.sends)
		if after, ok := f.reg.GetByCharacter(500); !ok || after.ID != sid || f.exit.callCount() != 0 {
			t.Fatal("lost resident")
		}
	})
	t.Run("enter", func(t *testing.T) {
		f := newEnterFixture(t, nil)
		old := f.inWorldSession(t, 42, 500)
		sid := f.authSession(t, 42)
		contentionCutoff(t, f.reg, f.h, &f.h.Ready, sid, encodeEnter(t, 0), f.sends)
		if after, ok := f.reg.GetByCharacter(500); !ok || after.ID != old || f.lookup.callCount() != 0 || f.exit.callCount() != 0 {
			t.Fatal("started takeover")
		}
	})
}

func TestOutageAfterCharacterLookup(t *testing.T) {
	del := newHandlerFixture(t)
	sid := del.authSession(t, 42, 0, session.StateAuthenticated)
	del.chars.desc = character.Descriptor{ID: 500, Revision: 7}
	del.h.Ready = func() bool { reads, _ := del.chars.counts(); return reads == 0 }
	_, _, err := callHandle(t, del.h, sid, proto.OpcodeCharacterDelete, encodeDelete(t, 0), del.sends.send)
	if clientErrorOf(t, err).Code != proto.ErrorCodeRetry {
		t.Fatal(err)
	}
	if reads, writes := del.chars.counts(); reads != 1 || writes != 0 || del.reg.GuardCount() != 0 {
		t.Fatal(reads, writes)
	}
	f := newEnterFixture(t, nil)
	old := f.inWorldSession(t, 42, 500)
	next := f.authSession(t, 42)
	f.h.Ready = func() bool { return f.lookup.callCount() == 0 }
	_, _, err = callHandle(t, f.h, next, proto.OpcodeEnterWorld, encodeEnter(t, 0), f.sends.send)
	if clientErrorOf(t, err).Code != proto.ErrorCodeRetry {
		t.Fatal(err)
	}
	if after, ok := f.reg.GetByCharacter(500); !ok || after.ID != old || f.exit.callCount() != 0 || f.provider.callCount() != 0 || f.reg.GuardCount() != 0 {
		t.Fatal("takeover after outage")
	}
}
