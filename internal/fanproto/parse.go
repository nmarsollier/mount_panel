package fanproto

import (
	"fmt"
	"strings"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// maxName is the decoded bound on the capabilities display name (FAN spec §10).
const maxName = 16

// minMirrorC / maxMirrorC are the documented serialized mirror-temperature wire
// range (§6.2.1), the full int16 raw/16 range — not the narrower DS18B20
// datasheet operating range.
const (
	minMirrorC = -2048.00
	maxMirrorC = 2047.94
)

// parseState accumulates the first parse error; the caller checks it once after
// parsing every field of a response. It reuses the shared numeric and text
// grammar in internal/proto, and adds only the fan-specific enum lookups and
// semantic range checks.
type parseState struct {
	err error
}

func (p *parseState) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
}

func (p *parseState) u32(s, what string) uint32 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 32)
	if err != nil {
		p.fail("%s: %v", what, err)
		return 0
	}
	return uint32(v)
}

func (p *parseState) u64(s, what string) uint64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 64)
	if err != nil {
		p.fail("%s: %v", what, err)
		return 0
	}
	return v
}

// rangeU32 parses a uint32 and enforces a closed range.
func (p *parseState) rangeU32(s string, min, max uint32, what string) uint32 {
	v := p.u32(s, what)
	if p.err == nil && (v < min || v > max) {
		p.fail("%s %d out of range [%d,%d]", what, v, min, max)
	}
	return v
}

func (p *parseState) f(s, what string) float64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictFloat(s)
	if err != nil {
		p.fail("%s: %v", what, err)
		return 0
	}
	return v
}

// temperature parses a mirror-temperature float and enforces the documented wire
// range [-2048.00, 2047.94] and the 2-decimal precision (FAN02). A valid zero is
// preserved; no narrower datasheet clamp is applied.
func (p *parseState) temperature(s string) float64 {
	v := p.f(s, "mirror_c")
	if p.err != nil {
		return 0
	}
	if v < minMirrorC || v > maxMirrorC {
		p.fail("mirror_c %v outside [%v,%v]", v, minMirrorC, maxMirrorC)
	}
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s)-i-1 > 2 {
		p.fail("mirror_c %q has more than 2 decimals", s)
	}
	return v
}

func (p *parseState) b(s, what string) bool {
	if p.err != nil {
		return false
	}
	switch s {
	case "0":
		return false
	case "1":
		return true
	default:
		p.fail("%s: invalid boolean %q", what, s)
		return false
	}
}

// enum parses s as a u8 enum and maps it through m. The value is parsed with
// StrictUint(s, 8) so an out-of-representation value (256, 257, …) is rejected
// rather than silently narrowing to a valid member (FAN01). An in-range but
// unknown member is also an error, never a fabricated default.
func (p *parseState) enum(s string, m map[uint8]string, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := proto.StrictUint(s, 8)
	if err != nil {
		p.fail("%s: %v", what, err)
		return ""
	}
	name, ok := m[uint8(v)]
	if !ok {
		p.fail("%s: unknown value %d", what, v)
		return ""
	}
	return name
}

func (p *parseState) mode(s string) string {
	return p.enum(s, modeNames, "mode")
}

func (p *parseState) resetReason(s string) string {
	return p.enum(s, resetReasonNames, "reset_reason")
}

func (p *parseState) text(s, what string) string {
	if p.err != nil {
		return ""
	}
	v, err := proto.DecodeText(s, maxName)
	if err != nil {
		p.fail("%s: %v", what, err)
		return ""
	}
	return v
}
