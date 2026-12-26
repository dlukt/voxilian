package service

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/dlukt/voxilian/internal/config"
)

// Run serves one authoritative world until cancellation, a worker
// failure, or a listener failure. Only an orderly operator shutdown
// after successful startup returns nil.
func Run(ctx context.Context, c config.Config, output io.Writer) error {
	if err := c.ValidateServe(); err != nil {
		return err
	}
	startup, end := context.WithTimeout(ctx, time.Duration(c.StartupTimeoutSeconds)*time.Second)
	defer end()
	b, err := bootstrap(startup, c, output)
	if err != nil {
		return err
	}
	r, err := assemble(startup, b)
	if err != nil {
		b.close()
		return err
	}
	g, err := newGame(r)
	if err != nil {
		r.live.Close()
		b.close()
		return err
	}
	fail := func(err error) error {
		end()
		cleanup, stop := g.cleanupBudget()
		defer stop()
		return errors.Join(err, g.shutdown(cleanup))
	}
	if err = g.start(startup); err != nil {
		return fail(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(startup, "tcp", c.WSBind)
	if err != nil {
		return fail(errors.Join(startup.Err(), errors.New("service: cannot listen on configured address")))
	}
	if err = startup.Err(); err != nil {
		_ = listener.Close()
		return fail(err)
	}
	end()
	return g.serve(ctx, listener)
}

func (g *game) cleanupBudget() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), time.Duration(g.cfg.ShutdownTimeoutSeconds)*time.Second)
}

// The private listener exposes four exact paths. Never redirect a
// malformed upgrade or delegate to the process-wide default mux.
func (g *game) routes() http.Handler {
	diagnostics := g.metrics.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/ws":
			if r.Method == http.MethodGet {
				g.edge.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Allow", "GET")
		case "/healthz", "/readyz", "/metrics":
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				diagnostics.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Allow", "GET, HEAD")
		default:
			http.NotFound(w, r)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})
}

func (g *game) serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Handler: g.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		// Errors from net/http can contain untrusted request contents.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	g.log.Info("world listening", "address", listener.Addr().String(), "mode", g.cfg.World.Mode, "tick_hz", g.cfg.TickHz)
	var cause error
	select {
	case <-ctx.Done():
	case cause = <-g.fatal:
	case <-served:
		cause = errors.New("service: HTTP listener failed")
		served = nil
	}
	cleanup, stop := g.cleanupBudget()
	defer stop()
	// net/http knows nothing about hijacked connections. Seal the game
	// before closing the listener and join both under the same deadline.
	g.stopBackground()
	g.edge.StopAdmission()
	httpDone := make(chan error, 1)
	go func() { httpDone <- server.Shutdown(cleanup) }()
	result := errors.Join(cause, g.shutdown(cleanup))
	if err := <-httpDone; err != nil {
		_ = server.Close()
		result = errors.Join(result, cleanup.Err(), errors.New("service: HTTP shutdown failed"))
	}
	if served != nil {
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			result = errors.Join(result, errors.New("service: HTTP listener failed"))
		}
	}
	if result == nil {
		g.log.Info("world stopped", "tick", g.engine.CurrentTick())
	} else {
		g.log.Error("world service failed", "tick", g.engine.CurrentTick())
	}
	return result
}
