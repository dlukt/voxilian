//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
)

type measuredLoad struct {
	loadStage
	outsideGame
	Usage loadtest.Usage
}

func (g *loadGroup) measureLimited(t *testing.T, ctx context.Context, p *binaryProcess, cpus loadtest.CPUs, d time.Duration, seed uint64) (measuredLoad, error) {
	t.Helper()
	finish := g.startMeter(t, ctx)
	pid := p.cmd.Process.Pid
	before, err := cpus.Read(pid)
	if err != nil {
		return measuredLoad{}, err
	}
	phase, playErr := g.measure(t, ctx, p, d, seed)
	m := measuredLoad{loadStage: phase}
	after, err := cpus.Read(pid)
	if err != nil {
		return m, errors.Join(playErr, err)
	}
	m.Usage, err = loadtest.BudgetUsed(before, after)
	m.outsideGame = finish()
	return m, errors.Join(playErr, err)
}

func (m measuredLoad) failures(n int, saves bool) []string {
	bad := m.Server.Failures(n, saves)
	reject := func(s string) { bad = append(bad, s) }
	if m.Usage.Seconds < m.Server.Seconds || m.Usage.CPUSeconds <= 0 || m.Usage.MemoryPeak == 0 {
		reject("missing resource interval")
	}
	if m.Usage.MaxEvents+m.Usage.OOM+m.Usage.Killed != 0 {
		reject("memory pressure or process kill")
	}
	return append(bad, m.activityFailures(n)...)
}

func (m loadStage) activityFailures(n int) []string {
	var bad []string
	reject := func(s string) { bad = append(bad, s) }
	if m.Server.Seconds < m.ScheduledSeconds || m.ScheduledSeconds < 6 {
		reject("incomplete play duration")
	}
	if err := m.delivery(); err != nil {
		reject(err.Error())
	}
	a := m.Activity
	for _, timing := range []loadtest.Timing{a.Movement, a.Gifts, a.Banking, a.Sparring} {
		if timing.Planned == 0 || timing.Attempted != timing.Planned || timing.Skipped != 0 {
			reject("driver missed input slots")
		}
	}
	if a.Walkers != n-4-(n+15)/16 || a.Moving != a.Walkers || a.InputEchoes < a.Walkers || a.Steps < a.Walkers {
		reject("incomplete movement responses")
	}
	if a.ChatSent == 0 || a.ChatSent != a.ChatEchoes || a.ChatReceived <= a.ChatSent {
		reject("speech missing from sender or peers")
	}
	if a.Swings == 0 || a.Swings != a.Hits+a.Misses || a.Swings+a.Rested != a.Sparring.Attempted {
		reject("missing combat feedback")
	}
	if a.Transfers != a.Gifts.Attempted {
		reject("unconfirmed gift")
	}
	if a.Balances != a.Banking.Attempted {
		reject("unconfirmed bank balance")
	}
	if a.Renewals != a.Renewed {
		reject("unconfirmed renewal")
	}
	return bad
}

// Require a complete audit across all phases, including warm-up.
func (r auditTotals) check(n int, activities ...loadActivity) error {
	var gifts, bankOps int
	for _, a := range activities {
		gifts += a.Transfers
		bankOps += a.Balances
	}
	if r.Characters != n || r.Gifts != gifts || r.Deposits+r.Withdrawals != bankOps || r.Ledger != gifts+2*r.Deposits+r.Withdrawals {
		return fmt.Errorf("incomplete reconciliation (%d characters, %d operation rows)", r.Characters, r.Ledger)
	}
	if r.Instances != n*2+r.Withdrawals || r.Retired != r.Deposits || r.Live+r.Retired != r.Instances {
		return errors.New("unreconciled item count")
	}
	if r.InitialCoins != int64(500*n+n*(n-1)/2) || r.InitialCoins != r.Packed+r.Banked {
		return errors.New("unreconciled coins")
	}
	return nil
}
