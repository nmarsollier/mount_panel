package fanproto

import "fmt"

// Error is a rejected request: the fan answered with a nonzero result code. The
// numeric code is stable and mapped to Alpaca error numbers by the caller.
type Error struct {
	Code uint8
	Name string
}

func (e *Error) Error() string {
	if e.Name != "" {
		return e.Name
	}
	return fmt.Sprintf("result %d", e.Code)
}

func errorForResult(result uint8) *Error {
	return &Error{Code: result, Name: resultNames[result]}
}

// invalidRequest reports a local request argument or serialization failure,
// classified as the protocol's INVALID_REQUEST result (maps to the Alpaca
// invalid-value error, never not-connected).
func invalidRequest(format string, args ...any) error {
	return &Error{Code: ResultInvalidRequest, Name: fmt.Sprintf(format, args...)}
}

// InvalidRequest reports a local argument validation failure (maps to the Alpaca
// invalid-value error, never not-connected). It is the exported form of
// invalidRequest, used by the model layer for cross-layer validation.
func InvalidRequest(format string, args ...any) error {
	return invalidRequest(format, args...)
}

// OutOfRange reports a well-formed value outside the firmware-declared range.
func OutOfRange() error {
	return errorForResult(ResultOutOfRange)
}

// ProtocolError is a malformed response from the fan: a line the gateway cannot
// interpret (bad result field, unknown result code, or wrong arity). It is
// distinct from a domain rejection (*Error) and from a transport failure.
type ProtocolError struct {
	Msg string
}

func (e *ProtocolError) Error() string {
	return e.Msg
}
