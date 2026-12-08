package mountproto

import (
	"math"
	"strconv"

	"github.com/nmarsollier/mount_panel/internal/proto"
)

// The device-independent strict numeric and text grammar (StrictUint, StrictInt,
// StrictFloat, DecodeText, EncodeText, MaxNumField) and the shared ParseState live
// in internal/proto. This file keeps the MOUNT-specific helpers and the outbound
// request formatting, which classifies local validation failures as the protocol's
// INVALID_REQUEST (malformed) or OUT_OF_RANGE (finite out-of-domain) result (E212).

// parseState embeds the shared accumulator.
type parseState struct {
	proto.ParseState
}

// ── MOUNT-specific response parsing ───────────────────────────────

// nonNegative parses a float and enforces it is not negative (E198).
func (p *parseState) nonNegative(s, what string) float64 {
	v := p.Float(s, what)
	if p.Err() == nil && v < 0 {
		p.Fail("%s %v must be non-negative", what, v)
	}
	return v
}

// positive parses a float and enforces it is strictly positive (E198).
func (p *parseState) positive(s, what string) float64 {
	v := p.Float(s, what)
	if p.Err() == nil && v <= 0 {
		p.Fail("%s %v must be positive", what, v)
	}
	return v
}

// ── Request field formatting (E203/E212) ───────────────────────────

// numField enforces the inclusive 24-byte numeric field bound. A failure is a local
// argument validation, classified as INVALID_REQUEST (E212).
func numField(s string) (string, error) {
	if len(s) == 0 || len(s) > proto.MaxNumField {
		return "", invalidRequest("numeric field %q outside the %d-byte bound", s, proto.MaxNumField)
	}
	return s, nil
}

// f64 formats a float for the wire, rejecting non-finite values as a local argument
// validation (E212). A non-finite value is malformed and classified INVALID_REQUEST.
func f64(v float64) (string, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", invalidRequest("non-finite float")
	}
	return numField(strconv.FormatFloat(v, 'f', -1, 64))
}

// f64s formats each float; the first non-finite fails the whole request.
func f64s(vs ...float64) ([]string, error) {
	out := make([]string, len(vs))
	for i, v := range vs {
		s, err := f64(v)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

func u32s(v uint32) (string, error) {
	return numField(strconv.FormatUint(uint64(v), 10))
}

func u8s(v uint8) (string, error) {
	return numField(strconv.FormatUint(uint64(v), 10))
}

// textField percent-encodes the reserved bytes (`,` and `%`). The encoding and its
// validation live in internal/proto (EncodeText); the failure is classified here as
// INVALID_REQUEST (E212).
func textField(s string, maxDecoded int) (string, error) {
	v, err := proto.EncodeText(s, maxDecoded)
	if err != nil {
		return "", invalidRequest("%v", err)
	}
	return v, nil
}
