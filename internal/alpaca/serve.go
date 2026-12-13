package alpaca

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// serveOnce ensures Serve initializes the server exactly once; a second call
// blocks until the first lifecycle completes rather than overwriting it.
var serveOnce sync.Once

// ready is closed once startup has completed or failed, so Shutdown (and tests)
// can observe the lifecycle. done is closed once the whole serve lifecycle has
// completed (HTTP server stopped and Discovery terminated).
var (
	readyOnce sync.Once
	ready     = make(chan struct{})

	doneOnce sync.Once
	done     = make(chan struct{})
)

// activeMu guards activeServer, which holds the running HTTP server for Shutdown.
var (
	activeMu     sync.Mutex
	activeServer *http.Server
)

// serveErr holds the result of the single serve execution, so every Serve call —
// including later ones, once serveOnce has run — reports the same startup/serve
// outcome rather than concealing the original failure (ALP06 residual).
var serveErr error

// Ready returns a channel that is closed once the HTTP server has started (or
// startup has failed). It is used by Shutdown and by lifecycle tests.
func Ready() <-chan struct{} {
	return ready
}

// Serve binds the HTTP listener, starts the UDP discovery listener only once the
// HTTP endpoint is actually available, and serves until Shutdown closes the
// server. It returns the startup/serve error, or nil after a clean shutdown. The
// composition point (main) builds the engine and registers every logical adapter
// before calling Serve.
func Serve(engine *gin.Engine) error {
	serveOnce.Do(func() {
		serveErr = serve(engine)
	})
	return serveErr
}

func serve(engine *gin.Engine) error {
	defer doneOnce.Do(func() { close(done) })

	addr := fmt.Sprintf("%s:%d", Host, Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		readyOnce.Do(func() { close(ready) })
		return fmt.Errorf("Alpaca HTTP listen %s: %w", addr, err)
	}
	defer ln.Close()

	// Discovery is only advertised once the HTTP listener is bound (ALP06).
	discReady, stopDiscovery := startDiscovery()
	defer stopDiscovery()

	server := &http.Server{
		Handler: engine,
		// Conservative, justified timeouts. Alpaca device operations are
		// admitted asynchronously and never hold an HTTP request open for the
		// physical operation, so these only bound request reading and keep-alive
		// idle time, not device operation duration (ALP06).
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second, // bounds a slow/trickling request body
		IdleTimeout:       120 * time.Second,
	}

	activeMu.Lock()
	activeServer = server
	activeMu.Unlock()
	readyOnce.Do(func() { close(ready) })

	// Wait for Discovery to be ready (or fail) before serving. The Discovery bind
	// is fast and either succeeds or fails immediately.
	<-discReady

	err = server.Serve(ln)

	// Clear the active reference once the lifecycle ends.
	activeMu.Lock()
	activeServer = nil
	activeMu.Unlock()

	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown waits for startup to complete (or fail), then gracefully stops the
// HTTP server and waits for the whole serve lifecycle — HTTP server and Discovery
// listener — to terminate. It is a no-op when startup failed or never started.
func Shutdown(ctx context.Context) error {
	select {
	case <-ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	activeMu.Lock()
	s := activeServer
	activeMu.Unlock()
	if s == nil {
		// Startup failed (serve already returned and done is closed) or the
		// lifecycle is ending (activeServer cleared before the deferred Discovery
		// cleanup). In both cases wait for done so Shutdown never returns while
		// Discovery could still advertise (ALP06 residual).
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := s.Shutdown(ctx); err != nil {
		return err
	}
	// Wait for serve to fully return, which includes Discovery termination.
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
