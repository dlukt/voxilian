//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

type loadActivity struct {
	Movement, Sparring, Gifts, Banking  loadtest.Timing
	Walkers, Moving, InputEchoes, Steps int
	ChatSent, ChatEchoes, ChatReceived  int
	Swings, Hits, Misses, Rested        int
	Transfers, Balances                 int
	Renewals, Renewed                   int
}

type stageSlot struct {
	before       loadtest.Stats
	timing       loadtest.Timing
	sent         uint32
	chat, rested int
	err          error
}

type stageWork struct {
	Activity   loadActivity
	slots      []stageSlot
	priorGifts int
}

func (g *loadGroup) arm(ctx context.Context) error {
	if err := g.consent(ctx); err != nil {
		return err
	}
	c := g.actors[1].client
	if err := c.Move(ctx, proto.Move{InputSeq: 1}); err != nil {
		return err
	}
	return waitLoad(ctx, "sparring target active", func() bool { return c.Stats().LastInput == 1 }, c)
}

func (a *loadActor) bank(ctx context.Context, index int) error {
	before := a.client.Stats().Balances
	verb, balance, pack := "deposit", a.amount, 0
	if a.bankOps%2 != 0 {
		verb, balance, pack = "withdraw", 0, a.amount
	}
	text := fmt.Sprintf("/bank %d %s %d", a.banker, verb, a.amount)
	if err := a.client.Say(ctx, 0, text); err != nil {
		return err
	}
	if err := waitLoad(ctx, "bank receipt", func() bool {
		v := a.client.Stats()
		return v.Balances == before+1 && v.Balance == int64(balance) && packMatches(index, a.client.View(), pack, 0)
	}, a.client); err != nil {
		return err
	}
	a.bankOps++
	return nil
}

func (g *loadGroup) spar(ctx context.Context, row *stageSlot) error {
	a, b := g.actors[0].client, g.actors[1].client
	prior := b.Stats()
	// Let normal regeneration catch up. This is a mutually configured,
	// nonlethal workload and never uses an operator heal.
	if prior.HP < 60 {
		row.rested++
		return nil
	}
	if err := a.Attack(ctx, g.target); err != nil {
		return err
	}
	return waitLoad(ctx, "sparring effect", func() bool {
		now := b.Stats()
		return now.Hits+now.Misses == prior.Hits+prior.Misses+1
	}, a, b)
}

const walkPeriod = 250 * time.Millisecond

func (g *loadGroup) runSlot(ctx context.Context, start time.Time, d time.Duration, seed uint64, i int, row *stageSlot) {
	a := &g.actors[i]
	firstWalker := 4 + g.bankers
	switch {
	case i == 0:
		row.timing, row.err = loadtest.Pace(ctx, start, d, 3*time.Second, 1500*time.Millisecond, func(int) error { return g.spar(ctx, row) })
	case i == 2:
		row.timing, row.err = loadtest.Pace(ctx, start, d, 2*time.Second, time.Second, func(int) error { return g.handoff(ctx) })
	case i < 4: // passive sparring and transfer peers
	case i < firstWalker:
		offset := time.Duration(i-4) * 4 * time.Second / time.Duration(g.bankers)
		row.timing, row.err = loadtest.Pace(ctx, start, d, 4*time.Second, offset, func(int) error { return a.bank(ctx, i) })
	default:
		walkers := len(g.actors) - firstWalker
		ordinal := i - firstWalker
		r := rand.New(rand.NewPCG(seed, uint64(i)))
		offset := time.Duration(ordinal) * walkPeriod / time.Duration(walkers)
		// Stop in the last scheduled slot. No synchronized extra flush of
		// thousands of inputs, and no movement during the measurement gap.
		row.timing, row.err = loadtest.Pace(ctx, start, d, walkPeriod, offset, func(slot int) error {
			state := a.client.Stats()
			if state.Position.X < -16000 || state.Position.X > 16000 || state.Position.Z < -16000 || state.Position.Z > 16000 {
				return errors.New("left test square")
			}
			dir := loadtest.Walk(r, state.Position)
			if offset+time.Duration(slot+1)*walkPeriod >= d {
				dir = 0
			}
			seq := row.before.LastInput + row.sent + 1
			if err := a.client.Move(ctx, proto.Move{InputSeq: seq, HeldDirs: dir}); err != nil {
				return err
			}
			row.sent++
			if (slot+60*ordinal/walkers)%60 == 0 {
				if err := a.client.Say(ctx, sim.ChatSpeech, fmt.Sprintf("Saltwind %d %d", i, seq)); err != nil {
					return err
				}
				row.chat++
			}
			return nil
		})
	}
}

// drive has one writing goroutine per active role. All share absolute
// deadlines. Only that role can mutate its row, balance or handoff
// count. Readers, including the two passive roles, run continuously.
func (g *loadGroup) drive(ctx context.Context, start time.Time, d time.Duration, seed uint64) (stageWork, error) {
	w := stageWork{slots: make([]stageSlot, len(g.actors)), priorGifts: g.gifts}
	if err := ctx.Err(); err != nil {
		return w, err
	}
	if d < 6*time.Second {
		return w, errors.New("stage too short")
	}
	for i := range w.slots {
		w.slots[i].before = g.actors[i].client.Stats()
	}
	run, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var workers sync.WaitGroup
	workers.Go(func() {
		n, err := g.renew(run, start.Add(d))
		w.Activity.Renewals = n
		if err != nil {
			stop(err)
		}
	})
	for i := range w.slots {
		workers.Go(func() {
			row := &w.slots[i]
			g.runSlot(run, start, d, seed, i, row)
			if row.err != nil {
				stop(fmt.Errorf("load slot %d: %w", i, row.err))
			}
		})
	}
	timer := time.NewTimer(time.Until(start.Add(d)))
	select {
	case <-run.Done():
	case <-timer.C:
	}
	timer.Stop()
	workers.Wait()
	out := &w.Activity
	for i, row := range w.slots {
		switch {
		case i == 0:
			out.Sparring = row.timing
			out.Rested = row.rested
			out.Swings = row.timing.Attempted - row.rested
		case i == 2:
			out.Gifts = row.timing
		case i < 4:
		case i < 4+g.bankers:
			out.Banking.Add(row.timing)
		default:
			out.Walkers++
			out.Movement.Add(row.timing)
			out.ChatSent += row.chat
		}
	}
	return w, context.Cause(run)
}

// Check the final movement frontier per client. Coalescible state is not
// one frame per input. Count distinct echoes and position changes, and
// require every peer to see the last input and every sender's own chat.
func (g *loadGroup) confirm(ctx context.Context, w *stageWork) error {
	clients := make([]*loadtest.Client, len(g.actors))
	for i := range clients {
		clients[i] = g.actors[i].client
	}
	err := waitLoad(ctx, "input frontiers and chat", func() bool {
		for i, row := range w.slots {
			s := clients[i].Stats()
			if s.LastInput != row.before.LastInput+row.sent || s.OwnSpeech != row.before.OwnSpeech+uint64(row.chat) {
				return false
			}
		}
		return true
	}, clients...)
	out := &w.Activity
	out.Transfers = g.gifts - w.priorGifts
	for i, row := range w.slots {
		v := clients[i].Stats()
		out.Hits += int(v.Hits - row.before.Hits)
		out.Misses += int(v.Misses - row.before.Misses)
		out.Balances += int(v.Balances - row.before.Balances)
		out.Renewed += int(v.Reauths - row.before.Reauths)
		out.ChatEchoes += int(v.OwnSpeech - row.before.OwnSpeech)
		out.ChatReceived += int(v.Speech - row.before.Speech)
		out.InputEchoes += int(v.InputEchoes - row.before.InputEchoes)
		out.Steps += int(v.Steps - row.before.Steps)
		if i >= 4+g.bankers && v.Steps > row.before.Steps {
			out.Moving++
		}
	}
	if out.Renewals != out.Renewed || out.Swings != out.Hits+out.Misses || out.Transfers != out.Gifts.Attempted || out.Balances != out.Banking.Attempted {
		return errors.Join(err, errors.New("unconfirmed operation"))
	}
	return err
}
