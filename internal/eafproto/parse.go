package eafproto

import "github.com/nmarsollier/mount_panel/internal/proto"

// maxName is the decoded bound on the capabilities display name (EAF spec §5.1;
// PROTO01_COMMON §3: name ≤ 16 decoded bytes).
const maxName = 16

// DS18B20 physical temperature range (EAF spec §5.2 / S18B20.md). The firmware
// publishes temp_c as a placeholder 0.00 when temp_valid=0, so the value is
// range-checked regardless of validity: an out-of-range temp_c is a protocol
// error, never a silently-clamped reading.
const (
	tempMinC = -55.0
	tempMaxC = 125.0
)

// parseState embeds the shared accumulator and adds the EAF-specific enum and
// fault lookups. STATE has no cross-field invariants (EAF spec §5.2 documents
// that its fields are read under separate locks), so no semantic checks are
// added here beyond each field's own grammar and range.
type parseState struct {
	proto.ParseState
}

func (p *parseState) state(s string) string {
	return p.Enum(s, stateNames, "state")
}

func (p *parseState) opStatus(s string) string {
	return p.Enum(s, opStatusNames, "op_status")
}

// tempC parses the temperature field under the strict PROTO01 float grammar and
// enforces the sensor's physical range. NaN/Inf and malformed forms are already
// rejected by the shared StrictFloat grammar.
func (p *parseState) tempC(s string) float64 {
	v := p.Float(s, "temp_c")
	if p.Err() == nil && (v < tempMinC || v > tempMaxC) {
		p.Fail("temp_c %v out of range [%v,%v]", v, tempMinC, tempMaxC)
		return 0
	}
	return v
}

// fault parses the three-value fault code (0 none, 1 recoverable, 2 latched).
// An out-of-representation or unknown value is an error, never a fabricated
// "none" (EAF-G08 §16: unknown fault values must not silently map to "ok").
func (p *parseState) fault(s string) uint8 {
	v := p.U8(s, "fault")
	if p.Err() != nil {
		return 0
	}
	switch v {
	case FaultNone, FaultRecoverable, FaultLatched:
		return v
	default:
		p.Fail("fault: unknown value %d", v)
		return 0
	}
}
