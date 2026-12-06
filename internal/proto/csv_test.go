package proto

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"
)

// scriptedCSVPort returns the given lines (already LF-terminated) on Read, one
// per Write (so a response is only read after its request is written); Write
// records what was sent.
type scriptedCSVPort struct {
	mu      sync.Mutex
	lines   []string
	idx     int
	written []byte
	short   bool // return a short write (E161)
	respCh  chan struct{}
}

func newScriptedCSVPort(lines ...string) *scriptedCSVPort {
	return &scriptedCSVPort{lines: lines, respCh: make(chan struct{}, 1)}
}

func (p *scriptedCSVPort) Read(buf []byte) (int, error) {
	<-p.respCh
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.lines) {
		return 0, errors.New("no more responses")
	}
	n := copy(buf, p.lines[p.idx])
	p.idx++
	return n, nil
}

func (p *scriptedCSVPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, b...)
	p.mu.Unlock()
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	if p.short {
		return len(b) - 1, nil // partial write with no error
	}
	return len(b), nil
}

func (p *scriptedCSVPort) sent() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.written)
}

func (p *scriptedCSVPort) Close() error               { return nil }
func (p *scriptedCSVPort) SetMode(*serial.Mode) error { return nil }
func (p *scriptedCSVPort) Drain() error               { return nil }
func (p *scriptedCSVPort) ResetInputBuffer() error    { return nil }
func (p *scriptedCSVPort) ResetOutputBuffer() error   { return nil }
func (p *scriptedCSVPort) SetDTR(bool) error          { return nil }
func (p *scriptedCSVPort) SetRTS(bool) error          { return nil }
func (p *scriptedCSVPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *scriptedCSVPort) SetReadTimeout(time.Duration) error { return nil }
func (p *scriptedCSVPort) Break(time.Duration) error          { return nil }

func TestCSVLineScannerFragmented(t *testing.T) {
	var s csvLineScanner
	var got []string
	feed := func(b string) { s.push([]byte(b), func(l string, _ bool) { got = append(got, l) }) }

	// A line split across several reads.
	for _, c := range "1,2,3" {
		feed(string(c))
	}
	feed("\n")
	if len(got) != 1 || got[0] != "1,2,3" {
		t.Fatalf("got %v, want [1,2,3]", got)
	}
}

func TestCSVLineScannerMultipleAndCRLF(t *testing.T) {
	var s csvLineScanner
	var got []string
	s.push([]byte("1,2\n3,4\r\n5,6\n"), func(l string, _ bool) { got = append(got, l) })
	if len(got) != 3 || got[0] != "1,2" || got[1] != "3,4" || got[2] != "5,6" {
		t.Fatalf("got %v, want [1,2 3,4 5,6]", got)
	}
}

func TestCSVLineScannerOversizeAndNul(t *testing.T) {
	var s csvLineScanner
	var got []string
	push := func(b string) {
		s.push([]byte(b), func(l string, truncated bool) {
			if !truncated {
				got = append(got, l)
			}
		})
	}

	push(strings.Repeat("a", CSVMaxLine+10)) // no LF: over-long, discarded
	push("\nok\n")
	if len(got) != 1 || got[0] != "ok" {
		t.Fatalf("got %v, want [ok]", got)
	}

	push("1,2\x002\n")
	push("good\n")
	if len(got) != 2 || got[1] != "good" {
		t.Fatalf("embedded NUL not recovered: %v", got)
	}
}

func TestCSVParseLine(t *testing.T) {
	r, err := parseCSVLine("2,7,0,0,0,123", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cmd != 2 || r.ID != 7 || r.Result != 0 || len(r.Fields) != 3 {
		t.Fatalf("bad parse: %+v", r)
	}
	if r, err := parseCSVLine("2,7", false); err != nil || !r.Malformed {
		t.Fatal("a valid line missing its result field must be correlated malformed")
	}
	if _, err := parseCSVLine("a,b,c", false); err == nil {
		t.Fatal("non-numeric accepted")
	}
}

func TestCSVRoundTripCorrelatesCmdAndID(t *testing.T) {
	p := newScriptedCSVPort("7,1,0\n")
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	resp, err := c.RoundTrip(context.Background(), 7, []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Cmd != 7 || resp.ID != 1 || resp.Result != 0 {
		t.Fatalf("bad correlation: %+v", resp)
	}
	if p.sent() != "7,1,1\n" {
		t.Fatalf("bad request line: %q", p.sent())
	}
}

// E159: a duplicate response for an already-satisfied request must not block the
// reader. The dispatch uses a non-blocking send, so the second one is dropped.
func TestCSVDispatchDuplicateDoesNotBlock(t *testing.T) {
	p := newScriptedCSVPort()
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	ch := make(chan *CSVResponse, 1)
	c.pendingMu.Lock()
	c.pending[csvKey{cmd: 7, id: 1}] = ch
	c.pendingMu.Unlock()

	c.dispatch("7,1,0", false)
	done := make(chan struct{})
	go func() {
		c.dispatch("7,1,0", false) // duplicate: must not block the reader
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("dispatch blocked on duplicate response")
	}
}

// E161: a short write is a transport failure, never silently accepted.
func TestCSVShortWriteFails(t *testing.T) {
	p := newScriptedCSVPort()
	p.short = true
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	_, err := c.RoundTrip(context.Background(), 7, nil)
	if err == nil {
		t.Fatal("short write accepted")
	}
}

// E160: a transport failure surfaces as a Go error, never as a fabricated device
// response.
func TestCSVTransportErrorIsGoError(t *testing.T) {
	p := newScriptedCSVPort("7,1,0\n") // only one response; then error
	c := NewCSVClient(p, "fake", time.Second)

	first, err := c.RoundTrip(context.Background(), 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Result != 0 {
		t.Fatalf("unexpected first result %d", first.Result)
	}
	// The second read fails (no more scripted lines); it must be a Go error.
	if _, err := c.RoundTrip(context.Background(), 7, nil); err == nil {
		t.Fatal("expected a transport error on the second round trip")
	}
}

// E206: a repeated CR is a framing error — the buffered line is discarded and
// the scanner resynchronises at the next LF.
func TestCSVLineScannerRepeatedCR(t *testing.T) {
	var s csvLineScanner
	var got []string
	s.push([]byte("1,2\r\r3,4\nok\n"), func(l string, truncated bool) {
		if !truncated {
			got = append(got, l)
		}
	})
	if len(got) != 1 || got[0] != "ok" {
		t.Fatalf("got %v, want [ok] after a repeated CR", got)
	}
}

// A CR not followed by LF is a framing error too.
func TestCSVLineScannerCRNotLF(t *testing.T) {
	var s csvLineScanner
	var got []string
	s.push([]byte("1,2\rX\nok\n"), func(l string, truncated bool) {
		if !truncated {
			got = append(got, l)
		}
	})
	if len(got) != 1 || got[0] != "ok" {
		t.Fatalf("got %v, want [ok] after a stray CR", got)
	}
}

// E205: a request whose context is already cancelled must not write anything.
func TestCSVRoundTripCancellationBeforeWrite(t *testing.T) {
	p := newScriptedCSVPort()
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.RoundTrip(ctx, 7, nil); err != context.Canceled {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if got := p.sent(); got != "" {
		t.Fatalf("cancelled request was written: %q", got)
	}
}

// E205: closing the client interrupts a blocked write and surfaces an error.
func TestCSVCloseInterruptsBlockedWrite(t *testing.T) {
	p := newFakePort()
	p.writeBlock = true
	c := NewCSVClient(p, "fake", time.Second)

	errCh := make(chan error, 1)
	go func() {
		_, err := c.RoundTrip(context.Background(), 7, nil)
		errCh <- err
	}()
	<-p.writeStart

	c.Close()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected an error from the interrupted write")
		}
	case <-time.After(time.Second):
		t.Fatal("RoundTrip did not return after Close")
	}
}

// E208: request id wraparound fails the connection so ids are never reused.
func TestCSVNextIDWraps(t *testing.T) {
	p := newScriptedCSVPort()
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	c.nextID = math.MaxUint32
	if id := c.NextID(); id != 0 {
		t.Fatalf("wrap returned %d, want 0", id)
	}
	if !c.closed.Load() {
		t.Fatal("client not failed after the id wrapped")
	}
}

// E207: a correlated response with a malformed result field is delivered (and
// flagged), never mistaken for a transport timeout.
func TestCSVMalformedResultIsNotTimeout(t *testing.T) {
	p := newScriptedCSVPort("7,1,notanumber\n")
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	resp, err := c.RoundTrip(context.Background(), 7, nil)
	if err != nil {
		t.Fatalf("malformed result surfaced as a transport error: %v", err)
	}
	if !resp.Malformed {
		t.Fatal("malformed result field not flagged")
	}
}

// A round trip that never answers times out and tears the connection down
// (E205), so an ambiguous motion outcome is never retried.
func TestCSVRoundTripTimeoutFailsClient(t *testing.T) {
	c := NewCSVClient(newFakePort(), "fake", 20*time.Millisecond)

	_, err := c.RoundTrip(context.Background(), 7, nil)
	if !errors.Is(err, errCSVTimeout) {
		t.Fatalf("want errCSVTimeout, got %v", err)
	}
	if !c.closed.Load() {
		t.Fatal("client not marked closed after timeout")
	}
}

// The CSV mount path and the JSON accessory path share the port-ownership map
// but must not interfere: each name is claimed and released independently.
func TestCSVAndJSONClientsCoexist(t *testing.T) {
	if !ClaimPort("csv-port") {
		t.Fatal("could not claim csv port")
	}
	if !ClaimPort("json-port") {
		t.Fatal("could not claim json port")
	}
	if ClaimPort("csv-port") {
		t.Fatal("duplicate claim of csv port allowed")
	}
	ReleasePort("csv-port")
	ReleasePort("json-port")
}

// singleReadPort returns one scripted byte sequence on Read (after a Write),
// then blocks until Close. It serves a length-prefixed JSON response.
type singleReadPort struct {
	data    []byte
	respCh  chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newSingleReadPort(data []byte) *singleReadPort {
	return &singleReadPort{data: data, respCh: make(chan struct{}, 1), closeCh: make(chan struct{})}
}

func (p *singleReadPort) Read(buf []byte) (int, error) {
	select {
	case <-p.respCh:
		return copy(buf, p.data), nil
	case <-p.closeCh:
		return 0, errors.New("port closed")
	}
}

func (p *singleReadPort) Write(b []byte) (int, error) {
	select {
	case p.respCh <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *singleReadPort) Close() error {
	p.once.Do(func() { close(p.closeCh) })
	return nil
}

func (p *singleReadPort) SetMode(*serial.Mode) error { return nil }
func (p *singleReadPort) Drain() error               { return nil }
func (p *singleReadPort) ResetInputBuffer() error    { return nil }
func (p *singleReadPort) ResetOutputBuffer() error   { return nil }
func (p *singleReadPort) SetDTR(bool) error          { return nil }
func (p *singleReadPort) SetRTS(bool) error          { return nil }
func (p *singleReadPort) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	return nil, nil
}
func (p *singleReadPort) SetReadTimeout(time.Duration) error { return nil }
func (p *singleReadPort) Break(time.Duration) error          { return nil }

// TestCSVAndJSONSimulatedCoexist runs a JSON (length-prefixed) client and a CSV
// (line) client side by side and verifies each round trip completes without the
// other interfering.
func TestCSVAndJSONSimulatedCoexist(t *testing.T) {
	jsonClient := NewClient(newSingleReadPort(encodeFrame([]byte(`{"id":1,"ok":true}`))), "json", time.Second)
	defer jsonClient.Close()

	csvClient := NewCSVClient(newScriptedCSVPort("7,1,0\n"), "csv", time.Second)
	defer csvClient.Close()

	csvResp, err := csvClient.RoundTrip(context.Background(), 7, nil)
	if err != nil {
		t.Fatalf("CSV round trip: %v", err)
	}
	if csvResp.Cmd != 7 || csvResp.ID != 1 || csvResp.Result != 0 {
		t.Fatalf("bad CSV correlation: %+v", csvResp)
	}

	jsonResp, err := jsonClient.RoundTrip(context.Background(), 1, []byte(`{"type":"state","id":1}`))
	if err != nil {
		t.Fatalf("JSON round trip: %v", err)
	}
	if !strings.Contains(string(jsonResp), `"ok":true`) {
		t.Fatalf("bad JSON response: %s", jsonResp)
	}
}

// A response whose command does not match, then one whose id does not match,
// are both dropped; only the correct (cmd, id) is delivered (E207, correlation).
func TestCSVRoundTripIgnoresWrongCmdAndID(t *testing.T) {
	p := newScriptedCSVPort("8,1,0\n7,2,0\n7,1,0\n")
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	resp, err := c.RoundTrip(context.Background(), 7, []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Cmd != 7 || resp.ID != 1 || resp.Result != 0 {
		t.Fatalf("wrong correlation: %+v", resp)
	}
}

// E205: the operation timeout automatically interrupts a blocked write (via the
// shared Close), without an explicit Close from the test.
func TestCSVRoundTripTimeoutInterruptsBlockedWrite(t *testing.T) {
	p := newFakePort()
	p.writeBlock = true
	c := NewCSVClient(p, "fake", 20*time.Millisecond)

	_, err := c.RoundTrip(context.Background(), 7, nil)
	if !errors.Is(err, errCSVTimeout) {
		t.Fatalf("want errCSVTimeout, got %v", err)
	}
}

// E205: context cancellation automatically interrupts a blocked write.
func TestCSVRoundTripCancellationInterruptsBlockedWrite(t *testing.T) {
	p := newFakePort()
	p.writeBlock = true
	c := NewCSVClient(p, "fake", time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := c.RoundTrip(ctx, 7, nil)
		errCh <- err
	}()
	<-p.writeStart // the write is now blocked
	cancel()

	select {
	case err := <-errCh:
		if err != context.Canceled {
			t.Fatalf("want context.Canceled, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("RoundTrip did not return after cancellation")
	}
}

// E207: a framing-invalid (embedded NUL) response with a recoverable cmd/id is
// delivered as correlated-malformed, not dropped into a timeout.
func TestCSVRoundTripCorrelatedTruncated(t *testing.T) {
	p := newScriptedCSVPort("7,1,0\x00junk\n")
	c := NewCSVClient(p, "fake", time.Second)
	defer c.Close()

	resp, err := c.RoundTrip(context.Background(), 7, []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Malformed {
		t.Fatal("framing-invalid response not flagged malformed")
	}
}

// The scanner delivers the buffered prefix of a framing-invalid line as
// truncated, for correlation (E207).
func TestCSVLineScannerDeliversTruncatedPrefix(t *testing.T) {
	var s csvLineScanner
	var truncated []string
	s.push([]byte("7,1,0\x00junk\nok\n"), func(l string, tr bool) {
		if tr {
			truncated = append(truncated, l)
		}
	})
	if len(truncated) != 1 || truncated[0] != "7,1,0" {
		t.Fatalf("truncated prefix = %v, want [7,1,0]", truncated)
	}
}

// E218: the common 24-byte numeric limit applies to the cmd/id/result header
// fields, including over-long fields of leading zeros.
func TestCSVParseLineHeaderWidthBound(t *testing.T) {
	// 24-byte cmd (leading zeros) is within the bound.
	if _, err := parseCSVLine(strings.Repeat("0", 23)+"7,1,0", false); err != nil {
		t.Fatalf("24-byte cmd rejected: %v", err)
	}
	// 25-byte cmd is rejected.
	if _, err := parseCSVLine(strings.Repeat("0", 24)+"7,1,0", false); err == nil {
		t.Fatal("25-byte cmd accepted")
	}
	// 25-byte id is rejected.
	if _, err := parseCSVLine("7,"+strings.Repeat("0", 24)+"1,0", false); err == nil {
		t.Fatal("25-byte id accepted")
	}
	// 25-byte result is correlated-malformed, not an error.
	if r, err := parseCSVLine("7,1,"+strings.Repeat("0", 24)+"1", false); err != nil || !r.Malformed {
		t.Fatal("25-byte result should be correlated malformed")
	}
}

// The transport preserves intermediate and trailing empty CSV fields; legality
// of an empty field is decided by each command catalog, never by the splitter.
func TestCSVParseLinePreservesEmptyFields(t *testing.T) {
	r, err := parseCSVLine("2,7,0,,123", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Fields) != 2 || r.Fields[0] != "" || r.Fields[1] != "123" {
		t.Fatalf("intermediate empty field lost: %+v", r)
	}

	r, err = parseCSVLine("2,7,0,1,,", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Fields) != 3 || r.Fields[0] != "1" || r.Fields[1] != "" || r.Fields[2] != "" {
		t.Fatalf("trailing empty fields lost: %+v", r)
	}
}

// A line of exactly CSVMaxLine payload bytes (terminators excluded) is accepted
// with either LF or CRLF; one byte more is a framing error and the scanner
// resynchronises at the next LF (SHARED01).
func TestCSVLineScannerMaxLineBoundary(t *testing.T) {
	exact := strings.Repeat("a", CSVMaxLine)
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"512+LF accepted", exact + "\n", []string{exact}},
		{"512+CRLF accepted", exact + "\r\n", []string{exact}},
		{"513+LF rejected+recover", strings.Repeat("a", CSVMaxLine+1) + "\nok\n", []string{"ok"}},
		{"513+CRLF rejected+recover", strings.Repeat("a", CSVMaxLine+1) + "\r\nok\n", []string{"ok"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var s csvLineScanner
			var got []string
			s.push([]byte(tc.in), func(l string, tr bool) {
				if !tr {
					got = append(got, l)
				}
			})
			if len(got) != len(tc.want) {
				t.Fatalf("got %d lines, want %d: %v", len(got), len(tc.want), got)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("line %d = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}
