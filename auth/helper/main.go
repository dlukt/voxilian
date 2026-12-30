package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Standard input accepts verbs only. Never print provider responses,
// callback URLs, keyring values or errors containing request details.
type event struct {
	Kind    string `json:"kind"`
	URL     string `json:"url,omitempty"`
	Access  string `json:"access,omitempty"`
	Seconds int64  `json:"seconds,omitempty"`
	Saved   bool   `json:"saved,omitempty"`
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--socket" {
		streamWorld(context.Background(), os.Args[2], os.Stdin, os.Stdout)
		return
	}
	browser := len(os.Args) == 3 && os.Args[2] == "--browser"
	lan := len(os.Args) == 3 && os.Args[2] == "--lan"
	if len(os.Args) != 2 && !lan && !browser {
		return
	}
	b, err := newBroker(os.Args[1])
	if err != nil {
		return
	}
	if lan {
		srv, err := startLAN(b)
		if err != nil {
			_ = json.NewEncoder(os.Stdout).Encode(event{Kind: "lan_unavailable"})
			return
		}
		defer srv.Close()
	}
	serve(b, os.Stdin, os.Stdout, browser)
}

func serve(b *broker, commands io.Reader, out io.Writer, browser bool) {
	enc := json.NewEncoder(out)
	life, stop := context.WithCancel(context.Background())
	defer stop()
	requests := make(chan string)
	go func() {
		defer stop()
		s := bufio.NewScanner(commands)
		s.Buffer(make([]byte, 64), 64)
		for s.Scan() {
			select {
			case requests <- s.Text():
			case <-life.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-life.Done():
			return
		case cmd := <-requests:
			timeout := 20 * time.Second
			if cmd == "login" || cmd == "remember" {
				timeout = 3 * time.Minute
			}
			ctx, cancel := context.WithTimeout(life, timeout)
			var err error
			switch cmd {
			case "login", "remember":
				err = b.login(ctx, cmd == "remember", func(target string) error {
					if !browser {
						return enc.Encode(event{Kind: "browser", URL: target})
					}
					// Keep the authorization URL out of engine logs. A launcher may
					// outlive the callback so cancelling must not kill the browser.
					cmd := exec.Command("xdg-open", target)
					if err := cmd.Start(); err != nil {
						return err
					}
					go func() {
						if cmd.Wait() != nil {
							cancel()
						}
					}()
					return enc.Encode(event{Kind: "browser"})
				})
			case "restore":
				err = b.restore(ctx)
			case "refresh":
				err = b.refresh(ctx)
			case "logout":
				err = b.signOut(ctx)
				cancel()
				if err != nil {
					_ = enc.Encode(event{Kind: "revocation_failed"})
				} else {
					_ = enc.Encode(event{Kind: "signed_out"})
				}
				return
			default:
				cancel()
				return
			}
			cancel()
			e := event{Kind: "unavailable"}
			switch {
			case err == nil:
				e = event{Kind: "token", Access: b.access, Seconds: int64(time.Until(b.expiry).Seconds()), Saved: b.saved}
				b.access = ""
			case errors.Is(err, errIdentity):
				e.Kind = "rejected"
			case errors.Is(err, errStorage):
				e.Kind = "no_session"
			case errors.Is(err, context.DeadlineExceeded):
				e.Kind = "timeout"
			}
			if enc.Encode(e) != nil {
				return
			}
		}
	}
}
