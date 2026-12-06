package proto

import "testing"

func TestParseStateSuccessNoError(t *testing.T) {
	var ps ParseState
	if got := ps.U32("42", "u"); got != 42 {
		t.Fatalf("U32 = %d, want 42", got)
	}
	if got := ps.I64("-7", "i"); got != -7 {
		t.Fatalf("I64 = %d, want -7", got)
	}
	if got := ps.Float("1.5", "f"); got != 1.5 {
		t.Fatalf("Float = %v, want 1.5", got)
	}
	if got := ps.Bool("1", "b"); got != true {
		t.Fatalf("Bool = %v, want true", got)
	}
	if got := ps.Enum("2", map[uint8]string{2: "two"}, "e"); got != "two" {
		t.Fatalf("Enum = %q, want two", got)
	}
	if got := ps.Text("abc", 3, "t"); got != "abc" {
		t.Fatalf("Text = %q, want abc", got)
	}
	if err := ps.Err(); err != nil {
		t.Fatalf("successful parse recorded an error: %v", err)
	}
}

func TestParseStateFirstErrorPreserved(t *testing.T) {
	var ps ParseState
	ps.Fail("first")
	ps.Fail("second")
	// A primitive failing after an accumulated error must not overwrite it.
	ps.U32("bad", "u")
	if got := ps.Err(); got == nil || got.Error() != "first" {
		t.Fatalf("Err = %v, want first", got)
	}
}

func TestParseStateZeroValuesAfterError(t *testing.T) {
	var ps ParseState
	ps.Fail("stop")
	if got := ps.U32("1", "u"); got != 0 {
		t.Errorf("U32 after error = %d, want 0", got)
	}
	if got := ps.U64("1", "u"); got != 0 {
		t.Errorf("U64 after error = %d, want 0", got)
	}
	if got := ps.I64("1", "i"); got != 0 {
		t.Errorf("I64 after error = %d, want 0", got)
	}
	if got := ps.I32("1", "i"); got != 0 {
		t.Errorf("I32 after error = %d, want 0", got)
	}
	if got := ps.U8("1", "u"); got != 0 {
		t.Errorf("U8 after error = %d, want 0", got)
	}
	if got := ps.Float("1", "f"); got != 0 {
		t.Errorf("Float after error = %v, want 0", got)
	}
	if got := ps.Bool("1", "b"); got != false {
		t.Errorf("Bool after error = %v, want false", got)
	}
	if got := ps.Enum("0", map[uint8]string{0: "a"}, "e"); got != "" {
		t.Errorf("Enum after error = %q, want empty", got)
	}
	if got := ps.Text("a", 1, "t"); got != "" {
		t.Errorf("Text after error = %q, want empty", got)
	}
	if got := ps.RangeU32("1", 0, 10, "r"); got != 0 {
		t.Errorf("RangeU32 after error = %d, want 0", got)
	}
}

func TestParseStateUintOverflow(t *testing.T) {
	var ps ParseState
	ps.U32("4294967296", "u") // 2^32 overflows uint32
	if ps.Err() == nil {
		t.Fatal("uint32 overflow accepted")
	}
}

func TestParseStateBoolStrict(t *testing.T) {
	var ps ParseState
	ps.Bool("2", "b")
	if ps.Err() == nil {
		t.Fatal("non-0/1 boolean accepted")
	}
}

func TestParseStateEnumUnknown(t *testing.T) {
	var ps ParseState
	ps.Enum("5", map[uint8]string{0: "a"}, "e")
	if ps.Err() == nil {
		t.Fatal("unknown enum value accepted")
	}
}

func TestParseStateEnumOutOfUint8(t *testing.T) {
	var ps ParseState
	ps.Enum("256", map[uint8]string{0: "a"}, "e")
	if ps.Err() == nil {
		t.Fatal("enum value outside uint8 accepted")
	}
}

func TestParseStateRangeU32(t *testing.T) {
	var ps ParseState
	if got := ps.RangeU32("5", 0, 10, "r"); got != 5 || ps.Err() != nil {
		t.Fatalf("in-range = %d, err %v", got, ps.Err())
	}
	if got := ps.RangeU32("10", 0, 10, "r"); got != 10 || ps.Err() != nil {
		t.Fatalf("inclusive upper bound = %d, err %v", got, ps.Err())
	}
	ps.RangeU32("11", 0, 10, "r")
	if ps.Err() == nil {
		t.Fatal("out-of-range value accepted")
	}
}

func TestDecimals(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"1", 0},
		{"1.0", 1},
		{"1.23", 2},
		{"-1.234", 3},
		{"0.0000", 4},
	}
	for _, c := range cases {
		if got := Decimals(c.in); got != c.want {
			t.Errorf("Decimals(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}
