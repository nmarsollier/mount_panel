package proto

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxNumField is the inclusive maximum length, in bytes, of a numeric CSV field
// (PROTO01_COMMON §6.2). It is shared by the transport header fields (cmd, id,
// result — see csvParseUint) and the device payload fields (see StrictUint /
// StrictInt / StrictFloat below).
const MaxNumField = 24

// ── Device-independent CSV field grammar (PROTO01_COMMON §6.2–§6.3) ─────────
//
// These helpers implement the numeric and text grammar that every PROTO01 device
// (MOUNT and the accessories) shares. They are transport-adjacent and sit next to
// the line framing in csv.go. The per-device catalogs (mountproto, and later the
// accessory catalogs) wrap them with their own result-code / error
// classification; nothing here knows about a device contract.

// numericWidth enforces the inclusive 24-byte numeric field bound.
func numericWidth(s string) error {
	if len(s) == 0 || len(s) > MaxNumField {
		return fmt.Errorf("numeric field %q outside the %d-byte bound", s, MaxNumField)
	}
	return nil
}

// StrictUint parses a decimal unsigned integer under the PROTO01 grammar
// ([0-9]+ only, no sign) with the inclusive 24-byte width bound and full
// consumption (strconv does the latter; the byte walk does the former).
func StrictUint(s string, bits int) (uint64, error) {
	if err := numericWidth(s); err != nil {
		return 0, err
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid uint field %q", s)
		}
	}
	return strconv.ParseUint(s, 10, bits)
}

// StrictInt parses a decimal signed integer under the PROTO01 grammar
// (-?[0-9]+, no leading '+') with the inclusive width bound and full
// consumption.
func StrictInt(s string, bits int) (int64, error) {
	if err := numericWidth(s); err != nil {
		return 0, err
	}
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	if i == len(s) {
		return 0, fmt.Errorf("invalid int field %q", s)
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid int field %q", s)
		}
	}
	return strconv.ParseInt(s, 10, bits)
}

// StrictFloat parses a float under the PROTO01 grammar: -?[0-9]+(\.[0-9]+)?.
// It rejects '+', exponent, '.5', '1.', whitespace, NaN and Inf, and enforces
// the inclusive 24-byte width bound.
func StrictFloat(s string) (float64, error) {
	if err := numericWidth(s); err != nil {
		return 0, err
	}
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, fmt.Errorf("invalid float field %q", s)
	}
	if i < len(s) && s[i] == '.' {
		i++
		start = i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return 0, fmt.Errorf("invalid float field %q", s)
		}
	}
	if i != len(s) {
		return 0, fmt.Errorf("invalid float field %q", s)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid float field %q", s)
	}
	return v, nil
}

// hexVal returns the value of a hex digit, or -1.
func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// DecodeText percent-decodes an inbound text field under PROTO01_COMMON §6.3.
// Only the reserved escapes are grammatical: %2C (,) and %25 (%); %0A/%0D decode
// to control bytes and are rejected by the control-byte check below; any other
// escape (including %00) is invalid. The decoded text must be strict UTF-8, free
// of control bytes, non-empty and within maxDecoded bytes.
func DecodeText(s string, maxDecoded int) (string, error) {
	if !strings.Contains(s, "%") {
		return validateText(s, maxDecoded)
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '%' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+2 >= len(s) {
			return "", fmt.Errorf("truncated percent escape in %q", s)
		}
		hi := hexVal(s[i+1])
		lo := hexVal(s[i+2])
		if hi < 0 || lo < 0 {
			return "", fmt.Errorf("invalid percent escape in %q", s)
		}
		dec := byte(hi<<4 | lo)
		switch dec {
		case ',', '%', '\n', '\r':
			b.WriteByte(dec)
		default:
			return "", fmt.Errorf("disallowed percent escape %%%02X in %q", dec, s)
		}
		i += 3
	}
	return validateText(b.String(), maxDecoded)
}

// EncodeText percent-encodes the reserved bytes (`,` and `%`) and validates the
// input text before encoding (non-empty, decoded bound, strict UTF-8, no control
// bytes), so encoding and decoding are symmetric over the reserved set
// (PROTO01_COMMON §6.3). The error is a plain Go error; the caller classifies it
// (e.g. as INVALID_REQUEST).
func EncodeText(s string, maxDecoded int) (string, error) {
	if _, err := validateText(s, maxDecoded); err != nil {
		return "", err
	}
	if !strings.ContainsAny(s, ",%") {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		switch c {
		case ',':
			b.WriteString("%2C")
		case '%':
			b.WriteString("%25")
		default:
			b.WriteRune(c)
		}
	}
	return b.String(), nil
}

// validateText enforces the decoded bound, non-emptiness, strict UTF-8 and the
// control-byte restriction on a decoded text field.
func validateText(s string, maxDecoded int) (string, error) {
	if len(s) == 0 {
		return "", fmt.Errorf("empty text field")
	}
	if len(s) > maxDecoded {
		return "", fmt.Errorf("text field exceeds %d bytes", maxDecoded)
	}
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			return "", fmt.Errorf("text field is not valid UTF-8")
		}
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("text field contains a control byte")
		}
		i += size
	}
	return s, nil
}
