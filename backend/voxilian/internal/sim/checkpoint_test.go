package sim

import (
	"context"
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func TestCharacterCheckpointOwnership(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock()})
	d := PlayerDurableState{Karma: 22, Flags: 3, Advancement: []byte(`{"a":1}`), Spells: []PlayerAbilityState{{ID: 1, Ability: 6}}, Skills: []PlayerAbilityState{{ID: 2, Ability: 8, AtrophyFlag: true}}}
	id := fighter(t, e, 19, world.Vec3{X: -1.25}, 40, d)
	var image CharacterCheckpoint
	var calls int
	sink := func(v CharacterCheckpoint) error { image = v; calls++; return nil }
	if got, err := e.CheckpointPlayer(19, sink); err != nil || got != id || calls != 1 {
		t.Fatal(got, err, calls)
	}
	p, _ := e.registry.lookup(id)
	p.vitals.HP--
	p.durable.Spells[0].Ability++
	p.durable.Skills[0].AtrophyFlag = false
	p.durable.Advancement[5] = '2'
	if image.Entity.ID != id || image.Entity.CharacterID != 19 || image.Vitals.HP != 40 || image.Entity.Position.X != -1.25 || image.Spells[0].Ability != 6 || !image.Skills[0].AtrophyFlag || string(image.Advancement) != `{"a":1}` || image.Karma != 22 || image.Flags != 3 {
		t.Fatal(image)
	}
	if _, err := e.CheckpointPlayer(19, nil); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatal(err)
	}
	if got, err := e.CheckpointPlayer(20, sink); err != nil || got != 0 {
		t.Fatal(got, err)
	}
	c, err := p.holdChange(p.view(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.CheckpointPlayer(19, sink); !errors.Is(err, ErrPlayerBusy) || got != id {
		t.Fatal(got, err)
	}
	if _, err = e.FinishPlayerChange(c.Token, ChangeUncertain); !errors.Is(err, ErrPlayerRecoveryRequired) {
		t.Fatal(err)
	}
	if got, err := e.CheckpointPlayer(19, sink); !errors.Is(err, ErrPlayerRecoveryRequired) || got != id || calls != 1 {
		t.Fatal(got, err, calls)
	}
}

func TestCheckpointSaveOrder(t *testing.T) {
	ctx := t.Context()
	s := mustSaver(t, newManualClock())
	key := charSaverKey(1)
	mustTrack(t, s, key, 7)
	e, _, _ := spellPair(t, EngineDeps{})
	var hp []int
	sink := func(v CharacterCheckpoint) error {
		return s.MarkDirty(key, func(_ context.Context, rev int64) (int64, error) {
			hp = append(hp, v.Vitals.HP)
			return rev + 1, nil
		})
	}
	if _, err := e.CheckpointPlayer(1, sink); err != nil {
		t.Fatal(err)
	}
	// An intervening complete critical write supersedes the older capture.
	if _, err := s.WriteCriticalSet(ctx, []AggregateKey{key}, func(_ context.Context, expected []AggregateRevision) ([]AggregateRevision, error) {
		if expected[0].Revision != 7 {
			t.Fatal(expected)
		}
		expected[0].Revision++
		return expected, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.FlushKey(ctx, key); err != nil || len(hp) != 0 {
		t.Fatal(hp, err)
	}
	if _, err := e.CheckpointPlayer(1, sink); err != nil {
		t.Fatal(err)
	}
	if err := s.FlushKey(ctx, key); err != nil || len(hp) != 1 || hp[0] != 40 {
		t.Fatal(hp, err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	failure := errors.New("temporary failure")
	tries := 0
	if err := s.MarkDirty(key, func(_ context.Context, rev int64) (int64, error) {
		tries++
		if tries == 1 {
			close(started)
			<-release
			return 0, failure
		}
		return rev + 1, nil
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.FlushDirty(ctx) }()
	<-started
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.FlushKey(canceled, key); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	close(release)
	if err := <-done; !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := s.FlushKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Inspect(key); err != nil || got.KnownRevision != 10 || got.Dirty || got.InFlight || got.Blocked || tries != 2 {
		t.Fatal(got, tries, err)
	}
}
