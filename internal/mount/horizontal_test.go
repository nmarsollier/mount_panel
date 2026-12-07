package mount

import (
	"math"
	"testing"
)

// Tests for the existing horizontal (alt/az) calculation in astronomy.go. Independent
// expected values are computed from the standard spherical formula and known geometry
// (zenith, horizon, cardinal azimuths, poles), not by re-deriving the production
// formula. The azimuth convention is 0 = north, 90 = east, 180 = south, 270 = west.
// Hour angle is HA = LST − RA, so an eastern target has HA = −6h (RA = LST + 6h).

func TestHorizontalZenith(t *testing.T) {
	// At the zenith (alt 90) the azimuth is genuinely undefined; the closed form yields
	// an arbitrary finite value. Assert altitude and only that the azimuth is finite.
	alt, az := horizontal(geoLst(), 0.0, 0.0, geoLst()) // H = 0, DEC = lat = 0
	if !isFinite(alt) || math.Abs(alt-90.0) > 1e-9 {
		t.Errorf("zenith alt = %v, want 90", alt)
	}
	if math.IsNaN(az) || math.IsInf(az, 0) {
		t.Errorf("zenith az = %v, want finite (undefined)", az)
	}
}

func TestHorizontalCardinalAzimuths(t *testing.T) {
	lst := geoLst()
	east := geoNormHours(lst + 6) // HA = LST − RA = −6h (rising east)
	west := geoNormHours(lst - 6) // HA = +6h (setting west)
	if alt, az := horizontal(east, 0.0, 33.0, lst); !isFinite(alt) || !isFinite(az) || math.Abs(alt-0.0) > 1e-9 || math.Abs(az-90.0) > 1e-9 {
		t.Errorf("east: alt=%v az=%v, want 0/90", alt, az)
	}
	if alt, az := horizontal(west, 0.0, 33.0, lst); !isFinite(alt) || !isFinite(az) || math.Abs(alt-0.0) > 1e-9 || math.Abs(az-270.0) > 1e-9 {
		t.Errorf("west: alt=%v az=%v, want 0/270", alt, az)
	}
	if alt, az := horizontal(lst, 0.0, 33.0, lst); !isFinite(alt) || !isFinite(az) || math.Abs(alt-57.0) > 1e-6 || math.Abs(az-180.0) > 1e-6 {
		t.Errorf("transit: alt=%v az=%v, want 57/180", alt, az)
	}
	if alt, az := horizontal(lst, 57.0, 33.0, lst); !isFinite(alt) || !isFinite(az) || math.Abs(alt-66.0) > 1e-6 || math.Abs(az-0.0) > 1e-6 {
		t.Errorf("north transit: alt=%v az=%v, want 66/0", alt, az)
	}
}

func TestHorizontalCelestialPole(t *testing.T) {
	// The celestial pole has a defined azimuth: south pole due south (180) for a
	// southern observer, north pole due north (0) for a northern observer. The
	// closed-form azimuth is numerically ill-conditioned near the pole (≈1° float
	// error); the value must remain finite.
	alt, az := horizontal(geoLst(), -90.0, geoLatSouth, geoLst())
	if !isFinite(alt) || math.Abs(alt-32.89) > 1e-6 {
		t.Errorf("south pole alt = %v, want 32.89", alt)
	}
	if !isFinite(az) || math.Abs(az-180.0) > 2.0 {
		t.Errorf("south pole az = %v, want ~180", az)
	}
	alt, az = horizontal(geoLst(), 90.0, 33.0, geoLst())
	if !isFinite(alt) || math.Abs(alt-33.0) > 1e-6 {
		t.Errorf("north pole alt = %v, want 33", alt)
	}
	if !isFinite(az) || math.Abs(az-0.0) > 2.0 {
		t.Errorf("north pole az = %v, want ~0", az)
	}
}

func TestHorizontalHemispheres(t *testing.T) {
	lst := geoLst()
	_, azN := horizontal(lst, 0.0, 33.0, lst)
	_, azS := horizontal(lst, 0.0, -33.0, lst)
	if !isFinite(azN) || math.Abs(azN-180.0) > 1e-6 {
		t.Errorf("northern transit az = %v, want 180", azN)
	}
	if !isFinite(azS) || math.Abs(azS-0.0) > 1e-6 {
		t.Errorf("southern transit az = %v, want 0", azS)
	}
}

func TestHorizontalAzimuthRange(t *testing.T) {
	lst := geoLst()
	for haH := -11.9; haH <= 11.9; haH += 0.5 {
		ra := geoNormHours(lst - haH)
		_, az := horizontal(ra, 0.0, 33.0, lst)
		if !isFinite(az) || az < 0 || az >= 360 {
			t.Errorf("azimuth %v out of [0,360) for HA=%v", az, haH)
		}
	}
}

func TestHorizontalNonzeroLongitude(t *testing.T) {
	// The longitude enters through LST: a target at HA = −6h is due east (az 90)
	// regardless of the longitude used to compute LST.
	lst := lstHours(68.8, geoNow)
	ra := geoNormHours(lst + 6) // HA = LST − RA = −6h (east)
	if alt, az := horizontal(ra, 0.0, 33.0, lst); !isFinite(alt) || !isFinite(az) || math.Abs(alt-0.0) > 1e-9 || math.Abs(az-90.0) > 1e-9 {
		t.Errorf("east at lon=68.8: alt=%v az=%v, want 0/90", alt, az)
	}
}
