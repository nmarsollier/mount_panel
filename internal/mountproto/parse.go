package mountproto

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// maxNumField is the inclusive maximum numeric field length (PROTO01_COMMON §6.2).
const maxNumField = 24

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
	v, err := strictFloat(s)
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
	v, err := strictInt(s, 64)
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
	v, err := strictUint(s, 32)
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
	v, err := strictUint(s, 64)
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
	v, err := strictInt(s, 32)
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
	v, err := strictUint(s, 8)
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
	v, err := decodeText(s, maxDecoded)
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

// strictUint parses a decimal unsigned integer under the PROTO01 grammar
// ([0-9]+ only, no sign) with the inclusive 24-byte width bound and full
// consumption (strconv does the latter; the byte walk does the former).
func strictUint(s string, bits int) (uint64, error) {
	if err := numericWidth(s); err != nil {
		return 0, err
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid uint field %q", s)
		}
	}
	return strconv.ParseUint(s, 10, bits)
}

// strictInt parses a decimal signed integer under the PROTO01 grammar
// (-?[0-9]+, no leading '+') with the inclusive width bound and full
// consumption.
func strictInt(s string, bits int) (int64, error) {
	if err := numericWidth(s); err != nil {
		return 0, err
	}
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	if i == len(s) {
		return 0, fmt.Errorf("invalid int field %q", s)
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid int field %q", s)
		}
	}
	return strconv.ParseInt(s, 10, bits)
}

// strictFloat parses a float under the PROTO01 grammar: -?[0-9]+(\.[0-9]+)?.
// It rejects '+', exponent, '.5', '1.', whitespace, NaN and Inf, and enforces
// the inclusive 24-byte width bound.
func strictFloat(s string) (float64, error) {
	if err := numericWidth(s); err != nil {
		return 0, err
	}
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, fmt.Errorf("invalid float field %q", s)
	}
	if i < len(s) && s[i] == '.' {
		i++
		start = i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return 0, fmt.Errorf("invalid float field %q", s)
		}
	}
	if i != len(s) {
		return 0, fmt.Errorf("invalid float field %q", s)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid float field %q", s)
	}
	return v, nil
}

// numericWidth enforces the inclusive 24-byte numeric field bound.
func numericWidth(s string) error {
	if len(s) == 0 || len(s) > maxNumField {
		return fmt.Errorf("numeric field %q outside the %d-byte bound", s, maxNumField)
	}
	return nil
}

// ── Request field formatting (E203) ───────────────────────────────

// numField enforces the inclusive 24-byte numeric field bound. A failure is a
// local argument validation, classified as INVALID_REQUEST (E212).
func numField(s string) (string, error) {
	if len(s) == 0 || len(s) > maxNumField {
		return "", invalidRequest("numeric field %q outside the %d-byte bound", s, maxNumField)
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

// textField percent-encodes the reserved bytes (`,` and `%`). It reuses the
// inbound text validator to reject empty fields, the decoded bound, strict UTF-8
// and control bytes before encoding (PROTO01_COMMON §6.3).
func textField(s string, maxDecoded int) (string, error) {
	if _, err := validateText(s, maxDecoded); err != nil {
		return "", invalidRequest("%v", err)
	}
	if !strings.ContainsAny(s, ",%") {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		switch c {
		case ',':
			b.WriteString("%2C")
		case '%':
			b.WriteString("%25")
		default:
			b.WriteRune(c)
		}
	}
	return b.String(), nil
}

// ── Inbound text decoding (E200) ──────────────────────────────────

// hexVal returns the value of a hex digit, or -1.
func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// decodeText percent-decodes an inbound text field under PROTO01_COMMON §6.3.
// Only the reserved escapes are grammatical: %2C (,) and %25 (%); %0A/%0D decode
// to control bytes and are rejected by the control-byte check below; any other
// escape (including %00) is invalid. The decoded text must be strict UTF-8, free
// of control bytes, non-empty and within maxDecoded bytes.
func decodeText(s string, maxDecoded int) (string, error) {
	if !strings.Contains(s, "%") {
		return validateText(s, maxDecoded)
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '%' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+2 >= len(s) {
			return "", fmt.Errorf("truncated percent escape in %q", s)
		}
		hi := hexVal(s[i+1])
		lo := hexVal(s[i+2])
		if hi < 0 || lo < 0 {
			return "", fmt.Errorf("invalid percent escape in %q", s)
		}
		dec := byte(hi<<4 | lo)
		switch dec {
		case ',', '%', '\n', '\r':
			b.WriteByte(dec)
		default:
			return "", fmt.Errorf("disallowed percent escape %%%02X in %q", dec, s)
		}
		i += 3
	}
	return validateText(b.String(), maxDecoded)
}

// validateText enforces the decoded bound, non-emptiness, strict UTF-8 and the
// control-byte restriction on a decoded text field.
func validateText(s string, maxDecoded int) (string, error) {
	if len(s) == 0 {
		return "", fmt.Errorf("empty text field")
	}
	if len(s) > maxDecoded {
		return "", fmt.Errorf("text field exceeds %d bytes", maxDecoded)
	}
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			return "", fmt.Errorf("text field is not valid UTF-8")
		}
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("text field contains a control byte")
		}
		i += size
	}
	return s, nil
}

// utcLayout is the exact UTC wire format (PROTO01_SPECIFICATION §5.4).
const utcLayout = "2006-01-02T15:04:05Z"

// validateUTC decodes and validates a UTC date/time field: after percent-decoding
// it must parse as a real calendar date/time in the exact YYYY-MM-DDTHH:MM:SSZ
// format (E199), and its canonical form must reproduce the input byte-for-byte,
// so fractional seconds and any other non-canonical representation are rejected.
func validateUTC(s string, maxDecoded int) (string, error) {
	v, err := decodeText(s, maxDecoded)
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
