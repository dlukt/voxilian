//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/sim"
)

func waitLoad(ctx context.Context, what string, ready func() bool, clients ...*loadtest.Client) error {
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for {
		for _, c := range clients {
			if err := c.Err(); err != nil {
				return fmt.Errorf("%s: %w", what, err)
			}
		}
		if ready() {
			return nil
		}
		select {
		case <-wait.Done():
			return fmt.Errorf("%s: %w", what, wait.Err())
		case <-poll.C:
		}
	}
}

func (g *loadGroup) consent(ctx context.Context) error {
	for i := 2; i <= 3; i++ {
		c := g.actors[i].client
		if err := c.Say(ctx, sim.ChatSpeech, "/gifts on"); err != nil {
			return err
		}
		if err := waitLoad(ctx, "gift consent", func() bool { return c.Stats().GiftsEnabled }, c); err != nil {
			return err
		}
	}
	return nil
}

func markedHandle(v loadtest.View) uint32 {
	for h, item := range v.Items {
		if item.Proto == 1 && item.Hits == 199 && item.Qty == 1 {
			return h
		}
	}
	return 0
}

func (g *loadGroup) handoff(ctx context.Context) error {
	i := 2 + g.gifts%2
	src, dst := g.actors[i], g.actors[5-i]
	a, b := src.client.View(), dst.client.View()
	h := markedHandle(a)
	if h == 0 || !b.GiftsEnabled || !packMatches(i, a, src.amount, g.gifts) || !packMatches(5-i, b, dst.amount, g.gifts) {
		return errors.New("invalid initial gift binding")
	}
	if err := src.client.Give(ctx, src.peer, h); err != nil {
		return err
	}
	// Delivery to each socket is independent. A successful write or a
	// one-sided notification alone is insufficient to confirm transfer.
	if err := waitLoad(ctx, "both gift images", func() bool {
		if src.client.Stats().Removes <= a.Removes || dst.client.Stats().Inventory <= b.Inventory {
			return false
		}
		after := src.client.View()
		return after.Items[h].Item == 0 && packMatches(i, after, src.amount, g.gifts+1) && packMatches(5-i, dst.client.View(), dst.amount, g.gifts+1)
	}, src.client, dst.client); err != nil {
		return err
	}
	g.gifts++
	return nil
}
