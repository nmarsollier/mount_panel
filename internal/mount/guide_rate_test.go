package mount

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// Guide-rate regression tests. The default is 0.5× the sidereal rate (deg/s).

func TestGuideRateDefaultIsHalfSidereal(t *testing.T) {
	if want := siderealDps * 0.5; defaultGuideRate != want {
		t.Fatalf("defaultGuideRate = %.12f, want siderealDps*0.5 = %.12f", defaultGuideRate, want)
	}
	if math.Abs(defaultGuideRate-0.002089037) > 1e-9 {
		t.Errorf("defaultGuideRate = %.12f deg/s, want ~0.002089037", defaultGuideRate)
	}
	if arcsec := defaultGuideRate * 3600; math.Abs(arcsec-7.5205332) > 1e-6 {
		t.Errorf("defaultGuideRate = %.6f arcsec/s, want ~7.52053", arcsec)
	}
}

func TestLoadConfigPreservesValidGuideRate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	// 1× sidereal and an arbitrary custom value are valid and must survive verbatim.
	raw := `{"guide_rate_ra": 0.004178074, "guide_rate_dec": 0.001}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GuideRateRa == nil || *cfg.GuideRateRa != 0.004178074 {
		t.Errorf("guide_rate_ra = %v, want 0.004178074 (preserved)", cfg.GuideRateRa)
	}
	if cfg.GuideRateDec == nil || *cfg.GuideRateDec != 0.001 {
		t.Errorf("guide_rate_dec = %v, want 0.001 (preserved)", cfg.GuideRateDec)
	}
}

func TestGuideRateValidationRange(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	for _, ok := range []float64{0, defaultGuideRate, 1} {
		if err := m.SetGuideRateRA(ok); err != nil {
			t.Errorf("SetGuideRateRA(%v) rejected: %v", ok, err)
		}
		if err := m.SetGuideRateDec(ok); err != nil {
			t.Errorf("SetGuideRateDec(%v) rejected: %v", ok, err)
		}
	}
	for _, bad := range []float64{-0.001, 1.001, math.NaN(), math.Inf(1)} {
		if err := m.SetGuideRateRA(bad); err == nil {
			t.Errorf("SetGuideRateRA(%v) accepted", bad)
		}
		if err := m.SetGuideRateDec(bad); err == nil {
			t.Errorf("SetGuideRateDec(%v) accepted", bad)
		}
	}
}

// TestPulseGuideVelocityUsesDefaultGuideRate verifies the guide-direction transform
// maps the default guide rate to the signed pulse velocity in deg/s, keeping the
// ASCOM property value and the PulseGuide velocity in the same units.
func TestPulseGuideVelocityUsesDefaultGuideRate(t *testing.T) {
	if axis, v, ok := guideDirectionCorrection(GeometryGerman, 0, 30, defaultGuideRate, defaultGuideRate, GuideEast); !ok || axis != 0 || v != -defaultGuideRate {
		t.Errorf("East: axis=%d v=%v ok=%v, want (0, %v)", axis, v, ok, -defaultGuideRate)
	}
	if axis, v, ok := guideDirectionCorrection(GeometryGerman, 0, 30, defaultGuideRate, defaultGuideRate, GuideWest); !ok || axis != 0 || v != defaultGuideRate {
		t.Errorf("West: axis=%d v=%v ok=%v, want (0, %v)", axis, v, ok, defaultGuideRate)
	}
	if axis, v, ok := guideDirectionCorrection(GeometryGerman, 0, 30, defaultGuideRate, defaultGuideRate, GuideNorth); !ok || axis != 1 || v != defaultGuideRate {
		t.Errorf("North: axis=%d v=%v ok=%v, want (1, %v)", axis, v, ok, defaultGuideRate)
	}
}
