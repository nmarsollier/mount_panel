package eafproto

import (
	"fmt"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// maxName is the decoded bound on the capabilities display name (EAF spec §5.1;
// PROTO01_COMMON §3: name ≤ 16 decoded bytes).
const maxName = 16

// parseState accumulates the first parse error; the caller checks it once after
// parsing every field of a response. It reuses the shared numeric and text
// grammar in internal/proto and adds only the EAF-specific enum and fault
// lookups. STATE has no cross-field invariants (EAF spec §5.2 documents that its
// fields are read under separate locks), so no semantic checks are added here.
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

func (p *parseState) i64(s, what string) int64 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictInt(s, 64)
	if err != nil {
		p.fail("%s: %v", what, err)
		return 0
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
// rather than silently narrowing to a valid member. An in-range but unknown
// member is also an error, never a fabricated default.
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

func (p *parseState) state(s string) string {
	return p.enum(s, stateNames, "state")
}

func (p *parseState) opStatus(s string) string {
	return p.enum(s, opStatusNames, "op_status")
}

// fault parses the three-value fault code (0 none, 1 recoverable, 2 latched).
// An out-of-representation or unknown value is an error, never a fabricated
// "none" (EAF-G08 §16: unknown fault values must not silently map to "ok").
func (p *parseState) fault(s string) uint8 {
	if p.err != nil {
		return 0
	}
	v, err := proto.StrictUint(s, 8)
	if err != nil {
		p.fail("fault: %v", err)
		return 0
	}
	switch uint8(v) {
	case FaultNone, FaultRecoverable, FaultLatched:
		return uint8(v)
	default:
		p.fail("fault: unknown value %d", v)
		return 0
	}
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
