package alpaca

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// resetLifecycle restores the package-level lifecycle singletons so each test is
// independent. It is a test-only seam.
func resetLifecycle(t *testing.T) {
	t.Helper()
	serveOnce = sync.Once{}
	serveErr = nil
	readyOnce = sync.Once{}
	ready = make(chan struct{})
	doneOnce = sync.Once{}
	done = make(chan struct{})
	activeMu.Lock()
	activeServer = nil
	activeMu.Unlock()
}

// ephemeralPort reserves a free loopback TCP port and returns it.
func ephemeralPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ephemeral port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestServeStartupFailure(t *testing.T) {
	resetLifecycle(t)
	oldHost, oldPort := Host, Port
	Host, Port = "127.0.0.1", ephemeralPort(t)
	t.Cleanup(func() { Host, Port = oldHost, oldPort })

	// Occupy the port so the second bind fails.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", Port))
	if err != nil {
		t.Fatalf("occupy: %v", err)
	}
	defer ln.Close()

	engine := gin.New()
	if err := serve(engine); err == nil {
		t.Fatalf("serve succeeded despite an occupied port")
	}
}

func TestServeAndShutdown(t *testing.T) {
	resetLifecycle(t)
	oldHost, oldPort, oldDisc := Host, Port, discoveryPort
	Host, Port = "127.0.0.1", ephemeralPort(t)
	discoveryPort = ephemeralPort(t)
	t.Cleanup(func() { Host, Port, discoveryPort = oldHost, oldPort, oldDisc })

	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	serveErr := make(chan error, 1)
	go func() { serveErr <- serve(engine) }()
	<-Ready()

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/probe", Port))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ok" {
		t.Fatalf("probe = %q, want ok", body)
	}

	if err := Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-serveErr; err != nil {
		t.Fatalf("serve: %v", err)
	}

	// The listener is gone: a second GET fails.
	if _, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/probe", Port)); err == nil {
		t.Fatalf("server still reachable after shutdown")
	}
}

func TestShutdownDuringStartupAndRepeated(t *testing.T) {
	resetLifecycle(t)
	oldHost, oldPort, oldDisc := Host, Port, discoveryPort
	Host, Port = "127.0.0.1", ephemeralPort(t)
	discoveryPort = ephemeralPort(t)
	t.Cleanup(func() { Host, Port, discoveryPort = oldHost, oldPort, oldDisc })

	engine := gin.New()
	serveErr := make(chan error, 1)
	go func() { serveErr <- serve(engine) }()

	// Shutdown concurrent with startup: it waits for startup, then shuts down.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown during startup: %v", err)
	}
	if err := <-serveErr; err != nil {
		t.Fatalf("serve: %v", err)
	}

	// A repeated shutdown is a safe no-op.
	if err := Shutdown(ctx); err != nil {
		t.Fatalf("repeated Shutdown: %v", err)
	}
}

func TestStartDiscoveryLifecycle(t *testing.T) {
	oldHost, oldDisc, oldPort := Host, discoveryPort, Port
	Host, Port = "127.0.0.1", ephemeralPort(t)
	discoveryPort = ephemeralPort(t)
	t.Cleanup(func() { Host, Port, discoveryPort = oldHost, oldPort, oldDisc })

	ready, stop := startDiscovery()
	<-ready
	defer stop()

	client, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	defer client.Close()

	target := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: discoveryPort}
	if _, err := client.WriteToUDP([]byte("alpacadiscovery1"), target); err != nil {
		t.Fatalf("write: %v", err)
	}
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 128)
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no discovery response: %v", err)
	}

	var resp struct {
		AlpacaPort int `json:"AlpacaPort"`
	}
	if err := json.Unmarshal(buf[:n], &resp); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if resp.AlpacaPort != Port {
		t.Errorf("AlpacaPort = %d, want %d", resp.AlpacaPort, Port)
	}

	// Invalid request produces no response.
	client.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := client.WriteToUDP([]byte("garbage"), target); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, _, err := client.ReadFromUDP(buf); err == nil {
		t.Errorf("unexpected response to an invalid discovery request")
	}

	// Stop terminates the listener; a subsequent valid request gets no response.
	stop()
	client.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := client.WriteToUDP([]byte("alpacadiscovery1"), target); err != nil {
		t.Fatalf("write after stop: %v", err)
	}
	if _, _, err := client.ReadFromUDP(buf); err == nil {
		t.Errorf("unexpected response after stop")
	}
}

func TestServeExactlyOnce(t *testing.T) {
	resetLifecycle(t)
	oldHost, oldPort, oldDisc := Host, Port, discoveryPort
	Host, Port = "127.0.0.1", ephemeralPort(t)
	discoveryPort = ephemeralPort(t)
	t.Cleanup(func() { Host, Port, discoveryPort = oldHost, oldPort, oldDisc })

	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	firstErr := make(chan error, 1)
	go func() { firstErr <- Serve(engine) }()
	<-Ready()

	if err := Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-firstErr; err != nil {
		t.Fatalf("first Serve: %v", err)
	}

	// A second Serve returns immediately (the once is done) with the first result.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	secondErr := make(chan error, 1)
	go func() { secondErr <- Serve(engine) }()
	select {
	case err := <-secondErr:
		if err != nil {
			t.Fatalf("second Serve: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("second Serve blocked (serveOnce not honored)")
	}
}

func TestServePreservesStartupError(t *testing.T) {
	resetLifecycle(t)
	oldHost, oldPort := Host, Port
	Host, Port = "127.0.0.1", ephemeralPort(t)
	t.Cleanup(func() { Host, Port = oldHost, oldPort })

	// Occupy the port so the first Serve fails to bind.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", Port))
	if err != nil {
		t.Fatalf("occupy: %v", err)
	}
	defer ln.Close()

	engine := gin.New()
	first := Serve(engine)
	if first == nil {
		t.Fatalf("first Serve succeeded despite an occupied port")
	}
	// A subsequent Serve must report the same original error, not a fresh nil
	// (ALP06 residual).
	second := Serve(engine)
	if second == nil {
		t.Fatalf("second Serve returned nil, concealing the original startup error")
	}
	if second.Error() != first.Error() {
		t.Errorf("second Serve error %q != first %q", second, first)
	}
}
