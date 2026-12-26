package service

import (
	"errors"
	"io"
	"testing"

	"github.com/dlukt/voxilian/internal/store"
)

func TestAssembleExclusivePG(t *testing.T) {
	f := serviceFixture(t)
	a := f.boot(t)
	// Both releases can finish read-only validation. Only one can
	// install the live world, even with separate OS listener addresses.
	b, err := bootstrap(t.Context(), f.cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.close)
	if a.store.OwnershipLost() != nil || b.store.OwnershipLost() != nil {
		t.Fatal("claim during bootstrap")
	}
	r, err := assemble(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.live.Close)
	other, err := assemble(t.Context(), b)
	if other != nil {
		t.Cleanup(other.live.Close)
	}
	if !errors.Is(err, store.ErrWorldInUse) || other != nil || b.availability.Ready() {
		t.Fatal("overlapping world", err)
	}
	if a.store.OwnershipLost() == nil {
		t.Fatal("no monitor")
	}
	if _, err := a.store.EnsureAccount(t.Context(), "owner", nil); err != nil {
		t.Fatal(err)
	}
}
