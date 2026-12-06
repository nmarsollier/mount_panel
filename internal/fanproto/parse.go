package fanproto

import "github.com/nmarsollier/mount_panel/internal/proto"

// maxName is the decoded bound on the capabilities display name (FAN spec §10).
const maxName = 16

// minMirrorC / maxMirrorC are the documented serialized mirror-temperature wire
// range (§6.2.1), the full int16 raw/16 range — not the narrower DS18B20
// datasheet operating range.
const (
	minMirrorC = -2048.00
	maxMirrorC = 2047.94
)

// parseState embeds the shared accumulator and adds the fan-specific enum
// lookups and the mirror-temperature range/precision check.
type parseState struct {
	proto.ParseState
}

func (p *parseState) mode(s string) string {
	return p.Enum(s, modeNames, "mode")
}

func (p *parseState) resetReason(s string) string {
	return p.Enum(s, resetReasonNames, "reset_reason")
}

// temperature parses a mirror-temperature float and enforces the documented wire
// range [-2048.00, 2047.94] and the 2-decimal precision (FAN02). A valid zero is
// preserved; no narrower datasheet clamp is applied.
func (p *parseState) temperature(s string) float64 {
	v := p.Float(s, "mirror_c")
	if p.Err() != nil {
		return 0
	}
	if v < minMirrorC || v > maxMirrorC {
		p.Fail("mirror_c %v outside [%v,%v]", v, minMirrorC, maxMirrorC)
	}
	if proto.Decimals(s) > 2 {
		p.Fail("mirror_c %q has more than 2 decimals", s)
	}
	return v
}
