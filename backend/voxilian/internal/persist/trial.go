package persist

import (
	"context"
	"github.com/dlukt/voxilian/internal/sim"
)

// Trial returns a successful objective update only after the character
// save and its owner receipt. A status query needs no write.
func (p *Players) Trial(ctx context.Context, in sim.TrialVisit) (string, error) {
	if !p.available() {
		return "", sim.ErrPersistenceUnavailable
	}
	select {
	case p.permits <- struct{}{}:
		defer func() { <-p.permits }()
	default:
		return "", sim.ErrPlayerBusy
	}
	reply, err := p.engine.EnqueueBeginTrial(ctx, in)
	if err != nil {
		return "", err
	}
	if reply.Change != nil {
		if err = p.commit(ctx, *reply.Change); err != nil {
			return "", err
		}
	}
	return reply.Text, nil
}
