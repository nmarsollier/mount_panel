package proto

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial"
)

// CSVMaxLine is the maximum payload bytes of one CSV line, excluding CR, LF and
// the terminating NUL (PROTO01 §9).
const CSVMaxLine = 512

// DefaultTimeout is the round-trip timeout once a device is connected.
const DefaultTimeout = 5 * time.Second

var errCSVTimeout = errors.New("serial request timed out")

// csvKey correlates a response to the request that asked for it, by command and
// request id (E188: both must match).
type csvKey struct {
	cmd uint32
	id  uint32
}

// CSVResponse is a parsed CSV response line: command, request id, result code
// and the remaining fields.
type CSVResponse struct {
	Cmd       uint32
	ID        uint32
	Result    uint8
	Fields    []string
	Malformed bool // result field was missing, malformed, or the line framing-invalid
}

// CSVClient owns a serial port and correlates LF-terminated CSV lines to the
// request that asked for them, keyed by (cmd, id). It is transport-only: it
// knows nothing about the mount command contract. A single request is in
// flight at a time.
type CSVClient struct {
	port serial.Port
	name string

	reqMu     sync.Mutex
	pendingMu sync.Mutex
	pending   map[csvKey]chan *CSVResponse
	nextID    uint32
	timeout   time.Duration

	failMu  sync.Mutex
	failErr error

	closeOnce sync.Once
	closed    atomic.Bool
	closeErr  error
	done      chan struct{}
}

// NewCSVClient builds a CSV client on an open port and starts its reader.
func NewCSVClient(p serial.Port, name string, timeout time.Duration) *CSVClient {
	c := &CSVClient{
		port:    p,
		name:    name,
		pending: map[csvKey]chan *CSVResponse{},
		timeout: timeout,
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// PortName returns the serial port name this client is connected to.
func (c *CSVClient) PortName() string {
	return c.name
}

// Done is closed when the connection is lost or the client is closed.
func (c *CSVClient) Done() <-chan struct{} {
	return c.done
}

// SetTimeout changes the round-trip timeout, used after a detect handshake.
func (c *CSVClient) SetTimeout(d time.Duration) {
	c.timeout = d
}

// NextID allocates a fresh request id for this connection, starting at 1.
// Wraparound within a session fails the connection so ids are never reused.
func (c *CSVClient) NextID() uint32 {
	n := atomic.AddUint32(&c.nextID, 1)
	if n == 0 {
		c.fail(errors.New("request id wrapped around"))
	}
	return n
}

// Close releases the serial port. It is idempotent and does not acquire the
// request mutex, so a failing round trip can call it to interrupt a blocked
// read or write without deadlocking.
func (c *CSVClient) Close() error {
	c.closed.Store(true)
	c.closeOnce.Do(func() {
		c.closeErr = c.port.Close()
		ReleasePort(c.name)
		close(c.done)
	})
	return c.closeErr
}

// Err returns the first error that tore the connection down, or nil when the
// client was closed cleanly.
func (c *CSVClient) Err() error {
	c.failMu.Lock()
	defer c.failMu.Unlock()
	return c.failErr
}

// readLoop reads bytes from the serial port and dispatches complete lines. Every
// exit path goes through fail, which closes the client and Done.
func (c *CSVClient) readLoop() {
	buf := make([]byte, 4096)
	var scanner csvLineScanner

	for {
		n, err := c.port.Read(buf)
		if n > 0 {
			scanner.push(buf[:n], c.dispatch)
		}
		if err != nil {
			c.fail(err)
			return
		}
	}
}

// dispatch routes a response line to the request waiting on its (cmd, id).
func (c *CSVClient) dispatch(line string, truncated bool) {
	resp, err := parseCSVLine(line, truncated)
	if err != nil {
		return // uncorrelated: dropped
	}

	c.pendingMu.Lock()
	ch, ok := c.pending[csvKey{cmd: resp.Cmd, id: resp.ID}]
	c.pendingMu.Unlock()

	if !ok {
		return // stale/unknown response: discarded
	}

	// Non-blocking send: a duplicate response for an already-satisfied request
	// is dropped rather than blocking the reader (E159).
	select {
	case ch <- resp:
	default:
	}
}

// fail invalidates the connection: it records the first error and closes the
// port, which unblocks the reader and tears the session down. A round trip
// observes this through Done — a transport failure is never fabricated into a
// device response (E160).
func (c *CSVClient) fail(err error) {
	c.failMu.Lock()
	if c.failErr == nil {
		c.failErr = err
	}
	c.failMu.Unlock()
	c.Close()
}

// RoundTrip sends a CSV request line "cmd,id,fields..." and waits for the
// response with the matching (cmd, id), allocating the request id inside the
// serialized lifecycle.
func (c *CSVClient) RoundTrip(ctx context.Context, cmd uint32, fields []string) (*CSVResponse, error) {
	return c.roundTrip(ctx, cmd, fields, nil, nil, nil)
}

// RoundTripAudited is RoundTrip with an audit hook: beforeWrite is invoked with
// the freshly allocated id before the write, so the caller can record the audit
// event with the correct correlation id (E202) while ids stay strictly
// increasing across concurrent callers (E214).
func (c *CSVClient) RoundTripAudited(ctx context.Context, cmd uint32, fields []string, beforeWrite func(id uint32)) (*CSVResponse, error) {
	return c.roundTrip(ctx, cmd, fields, beforeWrite, nil, nil)
}

// RoundTripRequest is RoundTrip with optional admission and outcome hooks, both
// invoked inside the serialized lifecycle (E214). admit runs under reqMu before
// the write: a non-nil error vetoes the request without writing, without
// registering a pending entry and without failing the connection (a local
// admission veto, not a terminal failure). onResponse runs under reqMu after a
// correlated response is received and before reqMu is released, so a caller can
// publish an authorization-affecting outcome in serialized transport order.
// Both hooks are bounded synchronization/state hooks and must not issue further
// transport requests.
func (c *CSVClient) RoundTripRequest(ctx context.Context, cmd uint32, fields []string, beforeWrite func(id uint32), admit func() error, onResponse func(*CSVResponse)) (*CSVResponse, error) {
	return c.roundTrip(ctx, cmd, fields, beforeWrite, admit, onResponse)
}

// roundTrip is the serialized core: it holds reqMu across id allocation, audit,
// write and wait, so concurrent callers transmit strictly increasing ids (E214).
func (c *CSVClient) roundTrip(ctx context.Context, cmd uint32, fields []string, beforeWrite func(id uint32), admit func() error, onResponse func(*CSVResponse)) (*CSVResponse, error) {
	c.reqMu.Lock()
	defer c.reqMu.Unlock()

	if c.closed.Load() {
		return nil, errors.New("serial connection closed")
	}

	id := c.NextID()
	if id == 0 {
		return nil, errors.New("request id wrapped around")
	}

	// Outgoing framing safety at the transport boundary (E215): a raw delimiter,
	// CR, LF or NUL must never reach the wire inside an encoded field.
	for _, f := range fields {
		if strings.ContainsAny(f, ",\r\n\x00") {
			return nil, errors.New("request field contains a delimiter or control byte")
		}
	}

	parts := make([]string, 0, len(fields)+2)
	parts = append(parts, strconv.FormatUint(uint64(cmd), 10), strconv.FormatUint(uint64(id), 10))
	parts = append(parts, fields...)
	line := strings.Join(parts, ",") + "\n"
	if len(line)-1 > CSVMaxLine {
		return nil, errors.New("request line exceeds the maximum")
	}

	// Admission veto happens before the audit hook and before the pending entry is
	// registered: a rejected request is never recorded as sent and never transmitted.
	if admit != nil {
		if err := admit(); err != nil {
			return nil, err
		}
	}

	if beforeWrite != nil {
		beforeWrite(id)
	}

	ch := make(chan *CSVResponse, 1)
	c.pendingMu.Lock()
	c.pending[csvKey{cmd: cmd, id: id}] = ch
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, csvKey{cmd: cmd, id: id})
		c.pendingMu.Unlock()
	}()

	// Cancellation before writing must not transmit anything (E205).
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// One deadline covers the write and the response wait (E205).
	deadline := time.NewTimer(c.timeout)
	defer deadline.Stop()

	// The write is interruptible: a blocked write is unblocked by close (E205).
	writeErr := make(chan error, 1)
	go func() {
		n, err := c.port.Write([]byte(line))
		if err == nil && n != len(line) {
			err = errors.New("short serial write")
		}
		writeErr <- err
	}()

	select {
	case err := <-writeErr:
		if err != nil {
			c.fail(err)
			return nil, err
		}
	case <-ctx.Done():
		c.fail(ctx.Err())
		return nil, ctx.Err()
	case <-deadline.C:
		c.fail(errCSVTimeout)
		return nil, errCSVTimeout
	case <-c.done:
		if err := c.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("serial connection closed")
	}

	select {
	case resp := <-ch:
		if onResponse != nil {
			onResponse(resp)
		}
		return resp, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-deadline.C:
		c.fail(errCSVTimeout)
		return nil, errCSVTimeout
	case <-c.done:
		if err := c.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("serial connection closed")
	}
}

// csvLineScanner reassembles LF-terminated lines from a raw byte stream. A read
// is never a message boundary; CR immediately before LF is dropped (CRLF); an
// embedded NUL, a stray or repeated CR, or an over-long line is a framing error:
// the buffered prefix is delivered marked-invalid (for correlation, E207) and the
// scanner resynchronises at the next LF.
type csvLineScanner struct {
	buf      []byte
	sawCR    bool
	skipping bool
}

func (s *csvLineScanner) push(data []byte, onLine func(line string, truncated bool)) {
	for _, b := range data {
		if s.skipping {
			if b == '\n' {
				s.skipping = false
			}
			continue
		}
		switch {
		case b == '\n':
			if onLine != nil {
				onLine(string(s.buf), false)
			}
			s.buf = s.buf[:0]
			s.sawCR = false
		case b == '\r':
			if s.sawCR {
				// repeated CR is a framing error (E206).
				s.emitTruncated(onLine)
			} else {
				s.sawCR = true
			}
		case b == 0:
			s.emitTruncated(onLine)
		case s.sawCR:
			// CR not followed by LF is a framing error.
			s.emitTruncated(onLine)
		case len(s.buf) >= CSVMaxLine:
			s.emitTruncated(onLine)
		default:
			s.buf = append(s.buf, b)
		}
	}
}

// emitTruncated delivers the buffered prefix (marked framing-invalid) for
// correlation, then resynchronises at the next LF.
func (s *csvLineScanner) emitTruncated(onLine func(string, bool)) {
	if len(s.buf) > 0 && onLine != nil {
		onLine(string(s.buf), true)
	}
	s.buf = s.buf[:0]
	s.sawCR = false
	s.skipping = true
}

// parseCSVLine splits a response line into command, request id, result code and
// the remaining fields. A recoverably-correlated line whose result field is
// missing or malformed — or that is framing-invalid — is surfaced as Malformed
// rather than dropped (which would read as a timeout, E207). A line whose cmd or
// id cannot be recovered is an error (dropped as uncorrelated).
func parseCSVLine(line string, truncated bool) (*CSVResponse, error) {
	fields := strings.Split(line, ",")
	if len(fields) < 2 {
		return nil, errors.New("uncorrelated CSV response line")
	}
	cmd, err := csvParseUint(fields[0], 32)
	if err != nil {
		return nil, err
	}
	// A truncated (framing-failed) line recovers the id only when a comma follows
	// it (>=3 fields); a valid line delimits the id with LF too (>=2 fields).
	if truncated && len(fields) < 3 {
		return nil, errors.New("uncorrelated truncated response line")
	}
	id, err := csvParseUint(fields[1], 32)
	if err != nil {
		return nil, err
	}
	if truncated {
		return &CSVResponse{Cmd: uint32(cmd), ID: uint32(id), Result: 0xFF, Malformed: true}, nil
	}
	if len(fields) < 3 {
		// Correlated (cmd/id recoverable) but the result field is missing.
		return &CSVResponse{Cmd: uint32(cmd), ID: uint32(id), Result: 0xFF, Malformed: true}, nil
	}
	result, err := csvParseUint(fields[2], 8)
	if err != nil {
		return &CSVResponse{Cmd: uint32(cmd), ID: uint32(id), Result: 0xFF, Malformed: true}, nil
	}
	return &CSVResponse{
		Cmd:    uint32(cmd),
		ID:     uint32(id),
		Result: uint8(result),
		Fields: fields[3:],
	}, nil
}

// csvParseUint parses a decimal unsigned header field (cmd, id, result). It is
// the header-facing alias of StrictUint: both enforce the identical PROTO01
// unsigned grammar (SHARED04), so delegating keeps a single implementation and
// does not change correlation behaviour.
func csvParseUint(s string, bits int) (uint64, error) {
	return StrictUint(s, bits)
}
