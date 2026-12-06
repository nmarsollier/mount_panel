package eafproto

import "github.com/nmarsollier/mount_panel/internal/proto"

// maxName is the decoded bound on the capabilities display name (EAF spec §5.1;
// PROTO01_COMMON §3: name ≤ 16 decoded bytes).
const maxName = 16

// parseState embeds the shared accumulator and adds the EAF-specific enum and
// fault lookups. STATE has no cross-field invariants (EAF spec §5.2 documents
// that its fields are read under separate locks), so no semantic checks are
// added here.
type parseState struct {
	proto.ParseState
}

func (p *parseState) state(s string) string {
	return p.Enum(s, stateNames, "state")
}

func (p *parseState) opStatus(s string) string {
	return p.Enum(s, opStatusNames, "op_status")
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
