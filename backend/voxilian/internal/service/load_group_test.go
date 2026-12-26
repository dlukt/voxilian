//go:build unix

package service

import (
	"context"
	"syscall"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/world"
)

func TestCompiledLoadGroupPG(t *testing.T) {
	for _, mode := range []uint8{world.ModeClassic, world.ModeProcedural} {
		t.Run(modeLabel(mode), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			g := prepareLoad(t, ctx, mode, 8, 5)
			p := g.game.start(t)
			defer g.close()
			g.join(t, ctx, p, 0, len(g.actors), 8)
			g.checkEntry(t, p)
			if g.bankers != 1 || g.target == 0 || g.actors[2].banker == 0 {
				t.Fatal(g.bankers, g.target, g.actors[2].banker)
			}
			ids := map[int64]bool{}
			for i, a := range g.actors {
				if a.entry <= 0 || a.id <= 0 || a.mace <= 0 || a.coins <= 0 || a.mace == a.coins || ids[a.mace] || ids[a.coins] || a.amount != 500+i {
					t.Fatal("identity", i)
				}
				ids[a.mace], ids[a.coins] = true, true
				if packMatches(i, a.client.View(), g.actors[(i+1)%len(g.actors)].amount, g.gifts) {
					t.Fatal("neighbor's inventory accepted", i)
				}
			}
			// The victim has to act at least once after entry for health
			// regeneration to run. The stationary input must not change range.
			b := g.actors[1].client
			if err := b.Move(ctx, proto.Move{InputSeq: 1}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "stationary input consumed", func() bool { return b.Stats().LastInput == 1 })
			if b.Stats().Position.X != -46000 {
				t.Fatal("sparring position")
			}
			if err := g.consent(ctx); err != nil {
				t.Fatal(err)
			}
			for i := range 6 {
				a := g.actors[2+i%2]
				h := markedHandle(a.client.View())
				if err := g.handoff(ctx); err != nil {
					t.Fatal(i, err)
				}
				if h == 0 || a.client.View().Items[h].Item != 0 || g.gifts != i+1 {
					t.Fatal("unretired transfer", i, h)
				}
			}
			p.signal(t, syscall.SIGTERM, true)
			if result, err := g.reconcile(ctx); err != nil || result.Gifts != 6 || result.Ledger != 6 {
				t.Fatal(result, err)
			}
		})
	}
}
