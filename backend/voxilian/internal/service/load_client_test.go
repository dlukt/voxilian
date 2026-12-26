//go:build unix

package service

import (
	"context"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dlukt/voxilian/internal/loadtest"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func TestCompiledLoadClientPG(t *testing.T) {
	f := serviceFixture(t)
	f.cfg.World.Mode = "classic"
	f.cfg.World.Seed = 0
	f.boot(t).newCharacterForTest(t, "wren", "Wren")
	p := compileGame(t, f.cfg).start(t)
	profile := loadtest.Profile{Name: "Wren", World: proto.WorldInfo{Mode: world.ModeClassic, Version: world.Version}}
	life, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	token := f.token(t, "wren", false)
	c, err := loadtest.Connect(life, p.address, profile, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	v := c.View()
	if v.Cells != 49 || v.Chunks != 196 || len(v.Items) != 2 || v.HP <= 0 || len(v.Shops) == 0 || v.Entities[1].Kind != sim.KindPlayer {
		t.Fatal("incomplete player", v.Stats)
	}
	var writers sync.WaitGroup
	writers.Go(func() {
		if err := c.Say(life, sim.ChatSpeech, "Good morning"); err != nil {
			t.Error(err)
		}
	})
	writers.Go(func() {
		if err := c.Move(life, proto.Move{InputSeq: 1, HeldDirs: sim.MoveDirRight}); err != nil {
			t.Error(err)
		}
	})
	fresh := f.token(t, "wren", false)
	writers.Go(func() {
		if err := c.Reauth(life, fresh); err != nil {
			t.Error(err)
		}
	})
	writers.Wait()
	waitFor(t, "load client progress", func() bool {
		if err := c.Err(); err != nil {
			t.Fatal(err)
		}
		s := c.Stats()
		return s.Reauths == 1 && s.OwnSpeech == 1 && s.LastInput == 1 && s.Position.X > 0
	})
	waitFor(t, "server counted ACKs", func() bool {
		snapshot, err := loadtest.Parse(strings.NewReader(p.http(t, "GET", "/metrics", 200)))
		if err != nil {
			t.Fatal(err)
		}
		n, ok := snapshot.Counter("voxilian_ws_frames_total/in/125")
		return ok && n >= 4
	})
	stop()
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("reader not canceled")
	}
	if c.Err() == nil || c.Say(t.Context(), sim.ChatSpeech, "late") == nil {
		t.Fatal("canceled client still active")
	}
	c.Close()
	waitFor(t, "socket released", func() bool { return strings.Contains(p.http(t, "GET", "/metrics", 200), "voxilian_ws_sessions 0\n") })
	p.signal(t, syscall.SIGTERM, true)
	if strings.Contains(p.log.String(), token) || strings.Contains(p.log.String(), fresh) {
		t.Fatal("credentials in logs")
	}
}
