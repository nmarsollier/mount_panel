package dual_scope

import (
	"math"
	"testing"
)

func TestNormalizeIdentifier(t *testing.T) {
	cases := map[string]string{
		"M42":              "M42",
		"M 42":             "M42",
		"m42":              "M42",
		"NGC1976":          "NGC1976",
		"NGC 1976":         "NGC1976",
		"ngc 1976":         "NGC1976",
		"NGC0224":          "NGC224",
		"andromeda galaxy": "ANDROMEDAGALAXY",
	}
	for in, want := range cases {
		if got := normalizeIdentifier(in); got != want {
			t.Errorf("normalizeIdentifier(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveKnown(t *testing.T) {
	cases := []struct {
		query   string
		ra, dec float64
	}{
		{"M42", 83.818667, -5.389667},
		{"M 42", 83.818667, -5.389667},
		{"NGC 253", 11.888000, -25.288222},
		{"IC 434", 85.253667, -2.453778},
		{"M31", 10.684792, 41.269056},
		{"Andromeda Galaxy", 10.684792, 41.269056},
	}
	for _, c := range cases {
		obj, err := Resolve(c.query)
		if err != nil {
			t.Errorf("Resolve(%q): %v", c.query, err)
			continue
		}
		if math.Abs(obj.RA-c.ra) > 1e-5 || math.Abs(obj.Dec-c.dec) > 1e-5 {
			t.Errorf("Resolve(%q) = (%v, %v), want (%v, %v)", c.query, obj.RA, obj.Dec, c.ra, c.dec)
		}
	}
}

func TestResolveUnknown(t *testing.T) {
	if _, err := Resolve("zzz not an object"); err == nil {
		t.Fatal("Resolve(unknown) succeeded, want error")
	}
}

func TestResolveEmpty(t *testing.T) {
	if _, err := Resolve("   "); err == nil {
		t.Fatal("Resolve(empty) succeeded, want error")
	}
}

func TestResolveCommaSeparatedCrossReferences(t *testing.T) {
	// IC5003 has comma-separated IC cross-references (5029, 5039, 5046); each
	// alias must resolve individually to the same position.
	obj, err := Resolve("IC5029")
	if err != nil {
		t.Fatalf("Resolve(IC5029): %v", err)
	}
	if math.Abs(obj.RA-310.809750) > 1e-5 || math.Abs(obj.Dec-(-29.853389)) > 1e-5 {
		t.Fatalf("Resolve(IC5029) = (%v, %v), want IC5003 position", obj.RA, obj.Dec)
	}
}
