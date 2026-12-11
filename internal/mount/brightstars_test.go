package mount

import (
	"math"
	"testing"
	"time"
)

// j2000Unix is the fractional unix instant of J2000.0 (2000-01-01T12:00:00Z).
const j2000Unix = 946728000.0

func TestBrightStarCatalogIntegrity(t *testing.T) {
	if len(brightStarCatalog) != 38 {
		t.Fatalf("catalog has %d stars, want 38", len(brightStarCatalog))
	}
	seen := make(map[string]bool)
	south, north := 0, 0
	for _, s := range brightStarCatalog {
		if s.name == "" {
			t.Fatal("empty star name")
		}
		if seen[s.name] {
			t.Fatalf("duplicate star %q", s.name)
		}
		seen[s.name] = true
		if s.raJ2000 < 0 || s.raJ2000 >= 24 {
			t.Fatalf("star %s RA %v out of [0,24)", s.name, s.raJ2000)
		}
		if s.decJ2000 < -90 || s.decJ2000 > 90 {
			t.Fatalf("star %s DEC %v out of [-90,90]", s.name, s.decJ2000)
		}
		if s.mag < -2 || s.mag > 3 {
			t.Fatalf("star %s magnitude %v implausible", s.name, s.mag)
		}
		if s.decJ2000 < 0 {
			south++
		} else {
			north++
		}
	}
	if south != 20 || north != 18 {
		t.Fatalf("hemisphere split = %d south / %d north, want 20/18", south, north)
	}
}

func TestPrecessJ2000ToDateIdentity(t *testing.T) {
	// At the J2000 epoch (T=0) precession and proper motion are the identity.
	ra, dec := precessJ2000ToDate(6.0, -16.0, 0, 0, j2000Unix)
	if math.Abs(ra-6.0) > 1e-12 || math.Abs(dec+16.0) > 1e-12 {
		t.Fatalf("identity failed: got (%v, %v), want (6, -16)", ra, dec)
	}
}

func TestPrecessEclipticPoleFixed(t *testing.T) {
	// The ecliptic north pole (RA 18h, DEC +66.56°) is the fixed axis of the
	// precession rotation, so precessing it by a century leaves it (nearly)
	// unchanged. This is an independent reference for the precession matrix.
	j2100 := j2000Unix + 100*365.25*86400.0
	ra, dec := precessJ2000ToDate(18.0, 66.5607, 0, 0, j2100)
	if math.Abs(ra-18.0) > 0.02 || math.Abs(dec-66.5607) > 0.02 {
		t.Fatalf("ecliptic pole precessed to (%v, %v), want ~(18, 66.5607)", ra, dec)
	}
}

func TestPrecessProperMotion(t *testing.T) {
	// Sirius has large proper motion; its DEC shift over 25 years must match the
	// catalog PM (independent of precession, which cancels in the difference).
	j2025 := j2000Unix + 25*365.25*86400.0
	_, dec := precessJ2000ToDate(6.75247778, -16.71611, -546.01, -1223.07, j2025)
	_, decNoPM := precessJ2000ToDate(6.75247778, -16.71611, 0, 0, j2025)
	decDiff := (dec - decNoPM) * 3600.0 // arcsec
	want := -1223.07 * 25 / 1000.0       // arcsec
	if math.Abs(decDiff-want) > 0.5 {
		t.Fatalf("DEC proper-motion shift = %v arcsec, want ~%v", decDiff, want)
	}
}

func TestSignedHourAngle(t *testing.T) {
	cases := []struct{ lst, ra, want float64 }{
		{12.0, 12.0, 0.0},  // on the meridian
		{13.0, 12.0, 1.0},  // west
		{11.0, 12.0, -1.0}, // east
		{0.0, 23.0, 1.0},   // wrap: -23 -> +1 (west)
		{23.0, 0.0, -1.0},  // wrap: +23 -> -1 (east)
		{12.0, 0.0, -12.0}, // boundary: +12 maps to -12
		{0.0, 12.0, -12.0}, // boundary: -12 stays -12
	}
	for _, tc := range cases {
		if got := signedHourAngle(tc.lst, tc.ra); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("signedHourAngle(%v, %v) = %v, want %v", tc.lst, tc.ra, got, tc.want)
		}
	}
	// Result must always lie in [-12, 12).
	for i := 0; i < 24*4; i++ {
		lst := float64(i) * 0.25
		for j := 0; j < 24*4; j++ {
			ra := float64(j) * 0.25
			ha := signedHourAngle(lst, ra)
			if ha < -12.0 || ha >= 12.0 {
				t.Fatalf("signedHourAngle(%v, %v) = %v out of [-12, 12)", lst, ra, ha)
			}
		}
	}
}

func TestStarPreferences(t *testing.T) {
	cases := []struct {
		name                   string
		lat, dec, ha           float64
		wantDec, wantMeridian  bool
	}{
		{"southern same-side east", -35, -20, -1, true, true},
		{"southern same-side west", -35, -20, 1, true, false},
		{"southern opposite-side east", -35, 20, -1, false, true},
		{"northern same-side west", 35, 20, 1, true, true},
		{"northern same-side east", 35, 20, -1, true, false},
		{"northern opposite-side west", 35, -20, 1, false, true},
		{"zero declination southern", -35, 0, -1, false, true},
		{"zero declination northern", 35, 0, 1, false, true},
		{"equator no preference", 0, 20, 1, true, true},
	}
	for _, tc := range cases {
		decPref, meridianPref := starPreferences(tc.lat, tc.dec, tc.ha)
		if decPref != tc.wantDec || meridianPref != tc.wantMeridian {
			t.Errorf("%s: starPreferences(%v,%v,%v) = (%v,%v), want (%v,%v)",
				tc.name, tc.lat, tc.dec, tc.ha, decPref, meridianPref, tc.wantDec, tc.wantMeridian)
		}
	}
}

func TestRecommendBrightStarsAltitudeThreshold(t *testing.T) {
	for _, site := range []struct{ lat, lon float64 }{{-35, -70}, {35, -70}} {
		for _, s := range recommendBrightStars(site.lat, site.lon, j2000Unix) {
			if s.Alt < brightStarsMinAltitude {
				t.Fatalf("star %s altitude %v below threshold %v", s.Name, s.Alt, brightStarsMinAltitude)
			}
			if s.Side != "E" && s.Side != "W" {
				t.Fatalf("star %s side %q not E/W", s.Name, s.Side)
			}
		}
	}
}

func TestRecommendBrightStarsOrderingAtEquator(t *testing.T) {
	// At latitude zero no hemisphere preference applies, so every qualifying
	// star is in the same group and the order is brightness then altitude.
	result := recommendBrightStars(0.0, -70.0, j2000Unix)
	if len(result) == 0 {
		t.Fatal("expected non-empty recommendations at the equator")
	}
	for i := 1; i < len(result); i++ {
		if result[i-1].Mag > result[i].Mag {
			t.Fatalf("order not by brightness: %s (%.2f) before %s (%.2f)",
				result[i-1].Name, result[i-1].Mag, result[i].Name, result[i].Mag)
		}
	}
}

func TestRecommendBrightStarsDeterministic(t *testing.T) {
	a := recommendBrightStars(-35.0, -70.0, j2000Unix)
	b := recommendBrightStars(-35.0, -70.0, j2000Unix)
	if len(a) != len(b) {
		t.Fatalf("non-deterministic length: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i].Name != b[i].Name {
			t.Fatalf("non-deterministic order at %d: %s vs %s", i, a[i].Name, b[i].Name)
		}
	}
}

func TestRecommendBrightStarsMonthlyCoverage(t *testing.T) {
	for _, site := range []struct {
		name      string
		lat, lon  float64
	}{
		{"southern mid-latitude", -35.0, -70.0},
		{"northern mid-latitude", 35.0, -70.0},
	} {
		min := 1 << 30
		for month := 1; month <= 12; month++ {
			unix := float64(time.Date(2026, time.Month(month), 15, 0, 0, 0, 0, time.UTC).Unix())
			n := len(recommendBrightStars(site.lat, site.lon, unix))
			t.Logf("%s month %02d: %d stars", site.name, month, n)
			if n < 2 {
				t.Fatalf("%s month %d: only %d eligible stars, want >= 2", site.name, month, n)
			}
			if n < min {
				min = n
			}
		}
		t.Logf("%s minimum monthly coverage: %d stars", site.name, min)
	}
}

func TestBrightStarsUnconfiguredSite(t *testing.T) {
	m := &Mount{}
	got, err := m.BrightStars()
	if err != errSiteNotConfigured {
		t.Fatalf("err = %v, want errSiteNotConfigured", err)
	}
	if got != nil {
		t.Fatalf("got = %v, want nil", got)
	}
}
