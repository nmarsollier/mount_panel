package ambproto

import "fmt"

// Error is a rejected request: the amb answered with a nonzero result code. The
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

// ProtocolError is a malformed response from the amb: a line the gateway cannot
// interpret (bad result field, unknown result code, wrong arity, or an invalid
// payload field). It is distinct from a domain rejection (*Error) and from a
// transport failure.
type ProtocolError struct {
	Msg string
}

func (e *ProtocolError) Error() string {
	return e.Msg
}
