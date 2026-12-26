package sim

import (
	"fmt"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// InstallLandmarks installs the complete release map on the owner
// before Run. Use the same immutable source for collision and travel.
// A failed startup must discard the engine.
func (e *Engine) InstallLandmarks() error {
	w, ok := e.collision.(world.WorldSource)
	if !ok || len(e.manaNodes) != 0 {
		return fmt.Errorf("%w: landmarks require a fresh world", world.ErrInvalidWorld)
	}
	if err := w.ValidateRelease(); err != nil {
		return err
	}
	l := w.Landmarks()
	e.deathRuntime.Home, e.deathRuntime.Underworld = l.Home, l.Underworld
	for _, n := range l.Nodes {
		if _, err := e.AddManaNode(ManaNode(n)); err != nil {
			return fmt.Errorf("install node %d: %w", n.ID, err)
		}
	}
	e.travelSites = slices.Clone(l.Sites)
	return nil
}
