package mountproto

import "fmt"

// Error is a rejected request: the mount answered with a nonzero result code.
// The numeric code is stable and mapped to Alpaca error numbers by the caller.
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

// invalidRequest reports a local request argument or serialization failure that is
// malformed (non-finite, non-numeric, wrong enum, over-long), classified as the
// protocol's INVALID_REQUEST result. It maps to the Alpaca invalid-value error.
func invalidRequest(format string, args ...any) error {
	return &Error{Code: ResultInvalidRequest, Name: fmt.Sprintf(format, args...)}
}

// outOfRange reports a local request argument that is finite but outside the
// static documented domain, classified as OUT_OF_RANGE — matching the firmware's
// own classification of the same rejection, never INVALID_REQUEST. This is a
// static bound, not the firmware's dynamic state admission.
func outOfRange(format string, args ...any) error {
	return &Error{Code: ResultOutOfRange, Name: fmt.Sprintf(format, args...)}
}

// ProtocolError is a malformed response from the mount: the firmware answered with
// a line the gateway cannot interpret (a bad result field, an unknown result code,
// or the wrong arity). It is distinct from a domain rejection (*Error) and from a
// transport failure, so the caller can surface a protocol violation without
// misclassifying it as a connection loss (E212).
type ProtocolError struct {
	Msg string
}

func (e *ProtocolError) Error() string {
	return e.Msg
}
