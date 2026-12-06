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

// requestPort maps each request line to a response via a function, so a
// concurrent test can answer an arbitrary interleaving deterministically. Read
// blocks until a response is queued or the port is closed.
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

// TestConcurrentConfigSetSerialisesReadModifyWrite runs concurrent single-field
// site and guide setters and asserts each read-modify-write sequence
// (CONFIG_GET → CONFIG_SITE/GUIDE → CONFIG_GET) stays atomic, never interleaved
// with another caller's sequence.
func TestConcurrentConfigSetSerialisesReadModifyWrite(t *testing.T) {
	respond := func(line string) string {
		parts := strings.Split(line, ",")
		cmd, id := parts[0], parts[1]
		switch cmd {
		case "3":
			return fmt.Sprintf("3,%s,0,0,-32.890000,-68.830000,750,0.250000,0.250000,2026-01-01T00:00:00Z\n", id)
		case "4", "5":
			return fmt.Sprintf("%s,%s,0,1\n", cmd, id)
		}
		return ""
	}
	p := newRequestPort(respond)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				lat := float64(i)
				_, errs[i] = c.ConfigSet(ConfigRequest{Lat: &lat})
			} else {
				ra := float64(i) / 100
				_, errs[i] = c.ConfigSet(ConfigRequest{GuideRateRa: &ra})
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent ConfigSet %d: %v", i, err)
		}
	}

	p.mu.Lock()
	log := append([]string(nil), p.log...)
	p.mu.Unlock()

	// Each ConfigSet emits a contiguous [3, 4, 3] (site) or [3, 5, 3] (guide)
	// triple; assert the triples never interleave.
	if len(log) != 3*n {
		t.Fatalf("request count = %d, want %d: %v", len(log), 3*n, log)
	}
	for i := 0; i < len(log); i += 3 {
		triple := log[i : i+3]
		mid := cmdOf(triple[1])
		if cmdOf(triple[0]) != "3" || cmdOf(triple[2]) != "3" || (mid != "4" && mid != "5") {
			t.Fatalf("read-modify-write interleaved at %d: %v", i, triple)
		}
	}
}

func cmdOf(line string) string {
	return strings.SplitN(line, ",", 2)[0]
}

// TestConcurrentMonotonicIDs verifies E214: request ids are allocated inside the
// serialized lifecycle, so concurrent callers transmit strictly increasing ids
// (1..n) with no reordering or gap.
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
			_ = c.Control(ControlRequest{Tracking: "sidereal"})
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
			t.Fatalf("transmitted id at position %d = %d, want %d (not monotonic)", i, id, i+1)
		}
	}
}

// configState is the mutable configuration the scripted port holds, so the test
// can verify that concurrent single-field updates are all preserved.
type configState struct {
	mu       sync.Mutex
	lat, lon float64
	elev     int
	guideRa  float64
	guideDec float64
	rev      uint32
}

// TestConcurrentConfigSetPreservesAllUpdates runs concurrent updates to
// different site fields and different guide-rate fields against a stateful port
// and asserts every successful change is preserved (E219).
func TestConcurrentConfigSetPreservesAllUpdates(t *testing.T) {
	st := &configState{lat: -32.89, lon: -68.83, elev: 750, guideRa: 0.25, guideDec: 0.25}

	respond := func(line string) string {
		parts := strings.Split(line, ",")
		cmd, id := parts[0], parts[1]
		st.mu.Lock()
		defer st.mu.Unlock()
		switch cmd {
		case "3":
			return fmt.Sprintf("3,%s,0,%d,%.6f,%.6f,%d,%.6f,%.6f,2026-01-01T00:00:00Z\n",
				id, st.rev, st.lat, st.lon, st.elev, st.guideRa, st.guideDec)
		case "4":
			lat, _ := strconv.ParseFloat(parts[2], 64)
			lon, _ := strconv.ParseFloat(parts[3], 64)
			elev, _ := strconv.Atoi(parts[4])
			st.lat, st.lon, st.elev = lat, lon, elev
			st.rev++
			return fmt.Sprintf("4,%s,0,%d\n", id, st.rev)
		case "5":
			ra, _ := strconv.ParseFloat(parts[2], 64)
			dec, _ := strconv.ParseFloat(parts[3], 64)
			st.guideRa, st.guideDec = ra, dec
			st.rev++
			return fmt.Sprintf("5,%s,0,%d\n", id, st.rev)
		}
		return ""
	}
	p := newRequestPort(respond)
	c := &Client{CSVClient: proto.NewCSVClient(p, "fake", time.Second)}
	defer c.Close()

	// Each field is updated once, concurrently; every change must survive.
	lat, lon, elev := -30.0, -60.0, 1000
	ra, dec := 0.5, 0.6
	updates := []ConfigRequest{
		{Lat: &lat},
		{Lon: &lon},
		{Elevation: &elev},
		{GuideRateRa: &ra},
		{GuideRateDec: &dec},
	}
	var wg sync.WaitGroup
	errs := make([]error, len(updates))
	for i, req := range updates {
		wg.Add(1)
		go func(i int, req ConfigRequest) {
			defer wg.Done()
			_, errs[i] = c.ConfigSet(req)
		}(i, req)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent ConfigSet %d: %v", i, err)
		}
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.lat != lat || st.lon != lon || st.elev != elev {
		t.Fatalf("site state not fully preserved: lat=%v lon=%v elev=%v", st.lat, st.lon, st.elev)
	}
	if st.guideRa != ra || st.guideDec != dec {
		t.Fatalf("guide state not fully preserved: ra=%v dec=%v", st.guideRa, st.guideDec)
	}
	if st.rev != uint32(len(updates)) {
		t.Fatalf("config_rev = %d, want %d (each write must increment it)", st.rev, len(updates))
	}
}
