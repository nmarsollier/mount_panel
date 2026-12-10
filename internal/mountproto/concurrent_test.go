package mountproto

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// requestPort maps each request line to a response via a function, so a concurrent
// test can answer an arbitrary interleaving deterministically.
type requestPort struct {
	mu      sync.Mutex
	log     []string
	respCh  chan string
	respond func(line string) string

	closeCh   chan struct{}
	closeOnce sync.Once
}

func newRequestPort(respond func(string) string) *requestPort {
	return &requestPort{
		respCh:  make(chan string, 64),
		respond: respond,
		closeCh: make(chan struct{}),
	}
}

func (p *requestPort) Read(buf []byte) (int, error) {
	select {
	case resp := <-p.respCh:
		return copy(buf, resp), nil
	case <-p.closeCh:
		return 0, fmt.Errorf("port closed")
	}
}

func (p *requestPort) Write(b []byte) (int, error) {
	line := strings.TrimSuffix(string(b), "\n")
	p.mu.Lock()
	p.log = append(p.log, line)
	p.mu.Unlock()
	p.respCh <- p.respond(line)
	return len(b), nil
}

func (p *requestPort) Close() error {
	p.closeOnce.Do(func() { close(p.closeCh) })
	return nil
}

func (p *requestPort) SetMode(*serial.Mode) error { return nil }
func (p *requestPort) Drain() error               { return nil }
func (p *requestPort) ResetInputBuffer() error    { return nil }
func (p *requestPort) ResetOutputBuffer() error   { return nil }
func (p *requestPort) SetDTR(bool) error          { return nil }
func (p *requestPort) SetRTS(bool) error          { return nil }
func (p *requestPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *requestPort) SetReadTimeout(time.Duration) error { return nil }
func (p *requestPort) Break(time.Duration) error          { return nil }

// TestConcurrentMonotonicIDs verifies E214: request ids are allocated inside the
// serialized lifecycle, so concurrent callers transmit strictly increasing ids.
func TestConcurrentMonotonicIDs(t *testing.T) {
	respond := func(line string) string {
		parts := strings.Split(line, ",")
		return parts[0] + "," + parts[1] + ",0\n"
	}
	p := newRequestPort(respond)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()

	const n = 16
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.MoveAxis(0, 0.5)
		}()
	}
	wg.Wait()

	p.mu.Lock()
	log := append([]string(nil), p.log...)
	p.mu.Unlock()

	if len(log) != n {
		t.Fatalf("request count = %d, want %d", len(log), n)
	}
	for i, line := range log {
		parts := strings.Split(line, ",")
		id, err := strconv.Atoi(parts[1])
		if err != nil {
			t.Fatalf("unparseable id %q: %v", parts[1], err)
		}
		if id != i+1 {
			t.Fatalf("transmitted id at position %d = %d, want %d", i, id, i+1)
		}
	}
}
