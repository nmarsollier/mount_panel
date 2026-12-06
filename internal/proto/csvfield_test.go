package proto

import (
	"strings"
	"testing"
)

// The gateway enforces the same numeric and text grammar as the firmware
// (PROTO01_COMMON §6.2–§6.3): a value accepted by one must be accepted by the
// other, and a malformed field is never silently replaced with zero.

func TestStrictFloatGrammar(t *testing.T) {
	valid := []string{"0", "1.5", "-1.5", "3.141500", "-0.000001", "24", "0.0"}
	for _, s := range valid {
		if _, err := StrictFloat(s); err != nil {
			t.Errorf("StrictFloat(%q) rejected a valid value: %v", s, err)
		}
	}

	invalid := []string{
		"", "+1.5", "1e5", "1E5", ".5", "1.", "nan", "inf", "NaN", "Inf",
		" 1.5", "1.5 ", "1,5", "0x1p2",
	}
	for _, s := range invalid {
		if _, err := StrictFloat(s); err == nil {
			t.Errorf("StrictFloat(%q) accepted an invalid value", s)
		}
	}
}

func TestStrictFloatWidthBound(t *testing.T) {
	if _, err := StrictFloat(strings.Repeat("9", MaxNumField+1)); err == nil {
		t.Fatal("over-24-byte float accepted")
	}
	if _, err := StrictFloat(strings.Repeat("9", MaxNumField)); err != nil {
		t.Fatalf("24-byte float rejected: %v", err)
	}
}

func TestStrictUintGrammar(t *testing.T) {
	for _, s := range []string{"0", "1", "383890973", "007"} {
		if _, err := StrictUint(s, 32); err != nil {
			t.Errorf("StrictUint(%q) rejected a valid value: %v", s, err)
		}
	}
	for _, s := range []string{"", "-1", "+1", "1.0", "1e3", "abc", " 1"} {
		if _, err := StrictUint(s, 32); err == nil {
			t.Errorf("StrictUint(%q) accepted an invalid value", s)
		}
	}
}

func TestStrictIntGrammar(t *testing.T) {
	for _, s := range []string{"0", "-1", "9223372036854775807", "-9223372036854775808"} {
		if _, err := StrictInt(s, 64); err != nil {
			t.Errorf("StrictInt(%q) rejected a valid value: %v", s, err)
		}
	}
	for _, s := range []string{"", "+1", "1.0", "1e3", "abc", "-", " 1"} {
		if _, err := StrictInt(s, 64); err == nil {
			t.Errorf("StrictInt(%q) accepted an invalid value", s)
		}
	}
}

func TestDecodeText(t *testing.T) {
	valid := []struct{ in, want string }{
		{"nrm-ha", "nrm-ha"},
		{"a%2Cb", "a,b"},
		{"a%25b", "a%b"},
		{"100%25", "100%"},
	}
	for _, tc := range valid {
		got, err := DecodeText(tc.in, 16)
		if err != nil {
			t.Errorf("DecodeText(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("DecodeText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	invalid := []string{
		"%00", "%2C%zz", "%", "1%2", "%0A", "%0D", // escapes
		"",                      // empty
		strings.Repeat("a", 17), // over the 16-byte bound
		"a\x00b",                // raw NUL
		"a\x01b",                // raw control byte
		"a\xff",                 // invalid UTF-8
	}
	for _, in := range invalid {
		if _, err := DecodeText(in, 16); err == nil {
			t.Errorf("DecodeText(%q) accepted invalid text", in)
		}
	}
}

func TestEncodeText(t *testing.T) {
	valid := []struct{ in, want string }{
		{"EAF", "EAF"},
		{"a,b", "a%2Cb"},
		{"a%b", "a%25b"},
		{"100%", "100%25"},
		{"a,b%c", "a%2Cb%25c"},
	}
	for _, tc := range valid {
		got, err := EncodeText(tc.in, 16)
		if err != nil {
			t.Errorf("EncodeText(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("EncodeText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	invalid := []struct {
		in  string
		max int
	}{
		{"", 16},                      // empty
		{strings.Repeat("a", 17), 16}, // over decoded bound
		{"a\x01b", 16},                // control byte
		{"a\xff", 16},                 // invalid UTF-8
	}
	for _, tc := range invalid {
		if _, err := EncodeText(tc.in, tc.max); err == nil {
			t.Errorf("EncodeText(%q, %d) accepted invalid text", tc.in, tc.max)
		}
	}
}

// Encode then decode is symmetric over the reserved set: a value with no reserved
// bytes round-trips, and the escaped forms decode back to the original bytes.
func TestTextEncodeDecodeSymmetry(t *testing.T) {
	for _, s := range []string{"EAF", "nrm-ha", "0.1.0", "ünïcodé", "comma,dot", "percent%"} {
		enc, err := EncodeText(s, 32)
		if err != nil {
			t.Fatalf("EncodeText(%q): %v", s, err)
		}
		dec, err := DecodeText(enc, 32)
		if err != nil {
			t.Fatalf("DecodeText(%q): %v", enc, err)
		}
		if dec != s {
			t.Errorf("round-trip %q -> %q -> %q", s, enc, dec)
		}
	}
}

func TestDecodeTextSinglePassAndUTF8(t *testing.T) {
	// Single-pass: "%25" decodes to "%"; the resulting "%2C" is literal text,
	// never re-decoded into "," (PROTO01_COMMON §6.3 "decoded once").
	if got, err := DecodeText("a%252Cb", 16); err != nil || got != "a%2Cb" {
		t.Fatalf("single-pass decode = %q, %v; want %q", got, err, "a%2Cb")
	}
	// Valid multibyte UTF-8 is accepted.
	if _, err := DecodeText("ünïcodé", 16); err != nil {
		t.Errorf("valid multibyte UTF-8 rejected: %v", err)
	}
	// The decoded length, not the encoded length, is bounded.
	if _, err := DecodeText("a%2Cb", 2); err == nil {
		t.Error("decoded length 3 accepted with bound 2")
	}
	if _, err := DecodeText(strings.Repeat("a", 16), 16); err != nil {
		t.Errorf("16-byte decoded text rejected: %v", err)
	}
	// Invalid UTF-8: overlong encoding and a surrogate.
	if _, err := DecodeText("a\xc0\xafb", 16); err == nil {
		t.Error("overlong UTF-8 accepted")
	}
	if _, err := DecodeText("a\xed\xa0\x80b", 16); err == nil {
		t.Error("surrogate UTF-8 accepted")
	}
}

func TestStrictIntOverflowAndWidth(t *testing.T) {
	if _, err := StrictInt("9223372036854775807", 64); err != nil {
		t.Errorf("max int64 rejected: %v", err)
	}
	if _, err := StrictInt("-9223372036854775808", 64); err != nil {
		t.Errorf("min int64 rejected: %v", err)
	}
	if _, err := StrictInt("9223372036854775808", 64); err == nil {
		t.Error("int64 overflow accepted")
	}
	if _, err := StrictInt("-9223372036854775809", 64); err == nil {
		t.Error("int64 underflow accepted")
	}
	// 24-byte field (leading zeros) is within the bound; 25 bytes is rejected.
	if _, err := StrictInt(strings.Repeat("0", 23)+"7", 64); err != nil {
		t.Errorf("24-byte int field rejected: %v", err)
	}
	if _, err := StrictInt(strings.Repeat("0", 24)+"7", 64); err == nil {
		t.Error("25-byte int field accepted")
	}
}

func TestStrictUintOverflowAndWidth(t *testing.T) {
	if _, err := StrictUint("18446744073709551615", 64); err != nil {
		t.Errorf("max uint64 rejected: %v", err)
	}
	if _, err := StrictUint("4294967295", 32); err != nil {
		t.Errorf("max uint32 rejected: %v", err)
	}
	if _, err := StrictUint("4294967296", 32); err == nil {
		t.Error("uint32 overflow accepted")
	}
	if _, err := StrictUint("18446744073709551616", 64); err == nil {
		t.Error("uint64 overflow accepted")
	}
	// 24-byte field (leading zeros) is within the bound; 25 bytes is rejected.
	if _, err := StrictUint(strings.Repeat("0", 23)+"7", 64); err != nil {
		t.Errorf("24-byte uint field rejected: %v", err)
	}
	if _, err := StrictUint(strings.Repeat("0", 24)+"7", 64); err == nil {
		t.Error("25-byte uint field accepted")
	}
}
