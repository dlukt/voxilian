package loadtest

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

func TestStaggerAndSkip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var got []int
		v, err := Pace(t.Context(), start, 2*time.Second, 250*time.Millisecond, 100*time.Millisecond, func(slot int) error {
			got = append(got, slot)
			if time.Since(start) != 100*time.Millisecond+time.Duration(slot)*250*time.Millisecond {
				t.Fatal("drift", slot, time.Since(start))
			}
			if slot == 0 {
				time.Sleep(750 * time.Millisecond)
			}
			// Wake too late for slot 5. Skipping it protects the next slot.
			if slot == 4 {
				time.Sleep(400 * time.Millisecond)
			}
			return nil
		})
		if err != nil || !slices.Equal(got, []int{0, 3, 4, 6, 7}) || v.Planned != 8 || v.Skipped != 3 || v.Attempted != 5 || v.MaxDelay != 500*time.Millisecond {
			t.Fatal(v, got, err)
		}
	})
}

func TestPacingStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fail := errors.New("stop")
		v, err := Pace(t.Context(), time.Now(), time.Second, 250*time.Millisecond, 0, func(i int) error { return fail })
		if !errors.Is(err, fail) || v.Planned != 4 || v.Attempted != 1 || v.Skipped != 0 {
			t.Fatal(v, err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
		defer cancel()
		v, err = Pace(ctx, time.Now(), time.Second, 250*time.Millisecond, 200*time.Millisecond, func(i int) error { return nil })
		if !errors.Is(err, context.DeadlineExceeded) || v.Attempted != 1 || v.Skipped != 0 {
			t.Fatal(v, err)
		}
		if _, err = Pace(t.Context(), time.Now(), time.Second, 0, 0, nil); err == nil {
			t.Fatal("invalid pace")
		}
	})
}

func TestPlazaWalk(t *testing.T) {
	a, b := rand.New(rand.NewPCG(21, 3)), rand.New(rand.NewPCG(21, 3))
	seen := map[uint8]bool{}
	for range 500 {
		dir := Walk(a, proto.Position{})
		if dir != Walk(b, proto.Position{}) {
			t.Fatal("different walks")
		}
		seen[dir] = true
	}
	if len(seen) != 4 {
		t.Fatal(seen)
	}
	for pos, dir := range map[proto.Position]uint8{
		{X: -8000}: sim.MoveDirRight, {X: 8000}: sim.MoveDirLeft, {Z: -8000}: sim.MoveDirBackward, {Z: 8000}: sim.MoveDirForward,
	} {
		if got := Walk(a, pos); got != dir || !seen[dir] {
			t.Fatal(pos, got, dir)
		}
	}
}
