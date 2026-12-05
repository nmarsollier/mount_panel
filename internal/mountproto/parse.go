package mountproto

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// The device-independent strict numeric and text grammar (StrictUint, StrictInt,
// StrictFloat, DecodeText, EncodeText, MaxNumField) lives in internal/proto,
// shared with the accessory catalogs. This file keeps the MOUNT-specific parse
// accumulator and the outbound request formatting, which classifies local
// validation failures as the protocol's INVALID_REQUEST result (E212).

// ── Response parsing (strict, E198) ───────────────────────────────

// parseState accumulates the first parse error; the caller checks it once after
// parsing every field of a response. A malformed field is a protocol error and
// never a silently-zero value.
type parseState struct {
	err error
}

func (p *parseState) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
}

func (p *parseState) f(s string) float64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictFloat(s)
	if err != nil {
		p.fail("%v", err)
		return 0
	}
	return v
}

func (p *parseState) i64(s string) int64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictInt(s, 64)
	if err != nil {
		p.fail("%v", err)
		return 0
	}
	return v
}

func (p *parseState) u32(s string) uint32 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 32)
	if err != nil {
		p.fail("%v", err)
		return 0
	}
	return uint32(v)
}

func (p *parseState) u64(s string) uint64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 64)
	if err != nil {
		p.fail("%v", err)
		return 0
	}
	return v
}

// i32 parses the elevation integer, an int32 on the wire (PROTO01_COMMON §6.2).
// The mount does not range-check elevation beyond the signed 32-bit width, so a
// value outside int32 is a protocol error, never silently widened.
func (p *parseState) i32(s string) int {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictInt(s, 32)
	if err != nil {
		p.fail("%v", err)
		return 0
	}
	return int(v)
}

func (p *parseState) u8(s string) uint8 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 8)
	if err != nil {
		p.fail("%v", err)
		return 0
	}
	return uint8(v)
}

func (p *parseState) b(s string) bool {
	if p.err != nil {
		return false
	}
	switch s {
	case "0":
		return false
	case "1":
		return true
	default:
		p.fail("invalid boolean %q", s)
		return false
	}
}

// enum parses s as an enum byte and maps it through m; an unknown value is an
// error rather than a fabricated default.
func (p *parseState) enum(s string, m map[uint8]string, what string) string {
	v := p.u8(s)
	if p.err != nil {
		return ""
	}
	name, ok := m[v]
	if !ok {
		p.fail("unknown %s value %q", what, s)
		return ""
	}
	return name
}

func (p *parseState) fs(s []string) []float64 {
	out := make([]float64, len(s))
	for i, x := range s {
		out[i] = p.f(x)
	}
	return out
}

// nonNegativeSlice parses each float in a slice and enforces non-negativity.
func (p *parseState) nonNegativeSlice(s []string, what string) []float64 {
	out := make([]float64, len(s))
	for i, x := range s {
		out[i] = p.nonNegative(x, what)
	}
	return out
}

// rangeF parses a float and enforces a closed range (E198).
func (p *parseState) rangeF(s string, min, max float64, what string) float64 {
	v := p.f(s)
	if p.err == nil && (v < min || v > max) {
		p.fail("%s %v out of range [%v,%v]", what, v, min, max)
	}
	return v
}

// rangeU32 parses a uint32 and enforces a closed range (E198).
func (p *parseState) rangeU32(s string, min, max uint32, what string) uint32 {
	v := p.u32(s)
	if p.err == nil && (v < min || v > max) {
		p.fail("%s %d out of range [%d,%d]", what, v, min, max)
	}
	return v
}

// rangeHalfOpen parses a float and enforces a half-open range [min, max) (E198),
// used for the periodic RA/LST normalisation bound.
func (p *parseState) rangeHalfOpen(s string, min, max float64, what string) float64 {
	v := p.f(s)
	if p.err == nil && (v < min || v >= max) {
		p.fail("%s %v out of range [%v,%v)", what, v, min, max)
	}
	return v
}

// nonNegative parses a float and enforces it is not negative (E198).
func (p *parseState) nonNegative(s string, what string) float64 {
	v := p.f(s)
	if p.err == nil && v < 0 {
		p.fail("%s %v must be non-negative", what, v)
	}
	return v
}

// positive parses a float and enforces it is strictly positive (E198).
func (p *parseState) positive(s string, what string) float64 {
	v := p.f(s)
	if p.err == nil && v <= 0 {
		p.fail("%s %v must be positive", what, v)
	}
	return v
}

// supportedMicrosteps is the set of physical microstep resolutions the TMC2209
// driver actually selects (2..128, powers of two).
var supportedMicrosteps = map[uint32]bool{
	2: true, 4: true, 8: true, 16: true, 32: true, 64: true, 128: true,
}

// microsteps parses an active physical microstep resolution and enforces it is
// one of the supported TMC2209 resolutions (E198).
func (p *parseState) microsteps(s string) uint32 {
	v := p.u32(s)
	if p.err == nil && !supportedMicrosteps[v] {
		p.fail("unsupported microsteps %d", v)
	}
	return v
}

// text decodes a text field (percent-decoding, strict UTF-8, control bytes,
// decoded bound, non-empty) and records any error (E200).
func (p *parseState) text(s string, maxDecoded int, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := proto.DecodeText(s, maxDecoded)
	if err != nil {
		p.fail("%s: %v", what, err)
		return ""
	}
	return v
}

// utc decodes and validates a UTC date/time field (E199): it must be a real
// calendar value in the exact YYYY-MM-DDTHH:MM:SSZ format.
func (p *parseState) utc(s string, maxDecoded int, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := validateUTC(s, maxDecoded)
	if err != nil {
		p.fail("%s: %v", what, err)
		return ""
	}
	return v
}

// ── Request field formatting (E203) ───────────────────────────────

// numField enforces the inclusive 24-byte numeric field bound. A failure is a
// local argument validation, classified as INVALID_REQUEST (E212).
func numField(s string) (string, error) {
	if len(s) == 0 || len(s) > proto.MaxNumField {
		return "", invalidRequest("numeric field %q outside the %d-byte bound", s, proto.MaxNumField)
	}
	return s, nil
}

// f64 formats a float for the wire, rejecting non-finite values as a local
// argument validation (E212).
func f64(v float64) (string, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", invalidRequest("non-finite float")
	}
	return numField(strconv.FormatFloat(v, 'f', -1, 64))
}

func i64s(v int64) (string, error) {
	return numField(strconv.FormatInt(v, 10))
}

func u32s(v uint32) (string, error) {
	return numField(strconv.FormatUint(uint64(v), 10))
}

// i32s formats the elevation integer, rejecting a value outside the signed
// int32 range as a local argument validation (E198, E212).
func i32s(v int) (string, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return "", invalidRequest("elevation %d out of int32 range", v)
	}
	return numField(strconv.Itoa(v))
}

func u8s(v uint8) (string, error) {
	return numField(strconv.FormatUint(uint64(v), 10))
}

// textField percent-encodes the reserved bytes (`,` and `%`). The encoding and
// its validation live in internal/proto (EncodeText); the failure is classified
// here as INVALID_REQUEST (E212).
func textField(s string, maxDecoded int) (string, error) {
	v, err := proto.EncodeText(s, maxDecoded)
	if err != nil {
		return "", invalidRequest("%v", err)
	}
	return v, nil
}

// utcLayout is the exact UTC wire format (PROTO01_SPECIFICATION §5.4).
const utcLayout = "2006-01-02T15:04:05Z"

// validateUTC decodes and validates a UTC date/time field: after percent-decoding
// it must parse as a real calendar date/time in the exact YYYY-MM-DDTHH:MM:SSZ
// format (E199), and its canonical form must reproduce the input byte-for-byte,
// so fractional seconds and any other non-canonical representation are rejected.
func validateUTC(s string, maxDecoded int) (string, error) {
	v, err := proto.DecodeText(s, maxDecoded)
	if err != nil {
		return "", err
	}
	t, err := time.Parse(utcLayout, v)
	if err != nil {
		return "", fmt.Errorf("invalid UTC %q", v)
	}
	if t.Format(utcLayout) != v {
		return "", fmt.Errorf("non-canonical UTC %q", v)
	}
	return v, nil
}
