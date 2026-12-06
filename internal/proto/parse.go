package proto

import (
	"fmt"
	"strings"
)

// ParseState accumulates the first parse error across the fields of a response;
// the caller checks Err once after parsing every field. A malformed field is a
// protocol error, never a silently-zero value. It reuses the strict numeric and
// text grammar in csvfield.go and adds only the generic field-label convention
// shared by every device catalog; device-specific enums, ranges and precision
// checks live in the per-device packages.
type ParseState struct {
	err error
}

// Err returns the first parse error recorded, or nil.
func (p *ParseState) Err() error {
	return p.err
}

// Fail records the first parse error. Later failures are ignored, preserving the
// first-error behaviour every catalog relies on.
func (p *ParseState) Fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
}

// U32 parses a decimal unsigned 32-bit integer field.
func (p *ParseState) U32(s, what string) uint32 {
	if p.err != nil {
		return 0
	}
	v, err := StrictUint(s, 32)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return 0
	}
	return uint32(v)
}

// U64 parses a decimal unsigned 64-bit integer field.
func (p *ParseState) U64(s, what string) uint64 {
	if p.err != nil {
		return 0
	}
	v, err := StrictUint(s, 64)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return 0
	}
	return v
}

// I64 parses a decimal signed 64-bit integer field.
func (p *ParseState) I64(s, what string) int64 {
	if p.err != nil {
		return 0
	}
	v, err := StrictInt(s, 64)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return 0
	}
	return v
}

// I32 parses a decimal signed 32-bit integer field.
func (p *ParseState) I32(s, what string) int {
	if p.err != nil {
		return 0
	}
	v, err := StrictInt(s, 32)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return 0
	}
	return int(v)
}

// U8 parses a decimal unsigned 8-bit integer field.
func (p *ParseState) U8(s, what string) uint8 {
	if p.err != nil {
		return 0
	}
	v, err := StrictUint(s, 8)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return 0
	}
	return uint8(v)
}

// Float parses a float field under the PROTO01 grammar.
func (p *ParseState) Float(s, what string) float64 {
	if p.err != nil {
		return 0
	}
	v, err := StrictFloat(s)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return 0
	}
	return v
}

// Bool parses the strict 0/1 boolean representation.
func (p *ParseState) Bool(s, what string) bool {
	if p.err != nil {
		return false
	}
	switch s {
	case "0":
		return false
	case "1":
		return true
	default:
		p.Fail("%s: invalid boolean %q", what, s)
		return false
	}
}

// Enum parses a decimal u8 enum and maps it through m. The value is parsed with
// StrictUint(s, 8) so an out-of-representation value (256, 257, …) is rejected
// rather than silently narrowing to a valid member; an in-range but unknown
// member is also an error, never a fabricated default.
func (p *ParseState) Enum(s string, m map[uint8]string, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := StrictUint(s, 8)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return ""
	}
	name, ok := m[uint8(v)]
	if !ok {
		p.Fail("%s: unknown value %d", what, v)
		return ""
	}
	return name
}

// Text percent-decodes a text field and validates it against the decoded bound.
func (p *ParseState) Text(s string, maxDecoded int, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := DecodeText(s, maxDecoded)
	if err != nil {
		p.Fail("%s: %v", what, err)
		return ""
	}
	return v
}

// RangeU32 parses a uint32 and enforces a closed range.
func (p *ParseState) RangeU32(s string, min, max uint32, what string) uint32 {
	v := p.U32(s, what)
	if p.err == nil && (v < min || v > max) {
		p.Fail("%s %d out of range [%d,%d]", what, v, min, max)
	}
	return v
}

// Decimals returns the number of digits after the decimal point, or 0 when the
// field has no decimal point.
func Decimals(s string) int {
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return len(s) - i - 1
	}
	return 0
}
