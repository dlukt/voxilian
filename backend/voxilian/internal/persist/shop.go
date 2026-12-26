package persist

import (
	"context"
	"errors"

	"github.com/dlukt/voxilian/internal/sim"
)

// Buy checks the live teacher's exact listing on the owner. Lessons
// write the complete character with a live-row, revision-checked CAS.
func (p *Players) Buy(ctx context.Context, student, npc sim.EntityID, listing, qty uint16) error {
	err := p.change(ctx, func() (sim.PlayerChange, error) {
		return p.engine.EnqueueBeginLesson(ctx, sim.Lesson{Student: student, Teacher: npc, Listing: listing, Quantity: qty})
	})
	if errors.Is(err, sim.ErrNotTrainer) {
		_, err = p.cash(ctx, sim.ServiceRequest{Actor: student, NPC: npc, Kind: sim.Purchase, Listing: listing, Qty: qty})
	}
	return err
}
