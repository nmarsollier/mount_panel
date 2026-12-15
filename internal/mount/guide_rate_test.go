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

// TestSetGuideRatesConvertsSiderealFraction verifies the UI-facing setter stores
// the sidereal fraction as its deg/s equivalent and persists it.
func TestSetGuideRatesConvertsSiderealFraction(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := m.SetGuideRates(0.5, 1.0); err != nil {
		t.Fatal(err)
	}
	if got := m.GuideRateRA(); math.Abs(got-siderealDps*0.5) > 1e-12 {
		t.Errorf("GuideRateRA() = %.12f, want siderealDps*0.5 = %.12f", got, siderealDps*0.5)
	}
	if got := m.GuideRateDec(); math.Abs(got-siderealDps) > 1e-12 {
		t.Errorf("GuideRateDec() = %.12f, want siderealDps = %.12f", got, siderealDps)
	}
	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GuideRateRa == nil || math.Abs(*cfg.GuideRateRa-siderealDps*0.5) > 1e-12 {
		t.Errorf("persisted guide_rate_ra = %v, want %.12f", cfg.GuideRateRa, siderealDps*0.5)
	}
	if cfg.GuideRateDec == nil || math.Abs(*cfg.GuideRateDec-siderealDps) > 1e-12 {
		t.Errorf("persisted guide_rate_dec = %v, want %.12f", cfg.GuideRateDec, siderealDps)
	}
}

// TestSetGuideRatesRejectsOutOfRange verifies negative fractions and fractions
// whose deg/s equivalent exceeds the 0-1 deg/s bound are rejected.
func TestSetGuideRatesRejectsOutOfRange(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	for _, bad := range []float64{-0.001, math.NaN(), math.Inf(1), 1 / siderealDps * 1.01} {
		if err := m.SetGuideRates(bad, 0.5); err == nil {
			t.Errorf("SetGuideRates(ra=%v) accepted", bad)
		}
		if err := m.SetGuideRates(0.5, bad); err == nil {
			t.Errorf("SetGuideRates(dec=%v) accepted", bad)
		}
	}
}

// TestStatusSettingsGuideRateFraction verifies Status() exposes the guide rates as
// sidereal fractions for the UI, independent of the persisted deg/s unit.
func TestStatusSettingsGuideRateFraction(t *testing.T) {
	m := NewForTest(nil, 0, true, nil)
	m.guideRateRa = defaultGuideRate
	m.guideRateDec = siderealDps * 0.25
	st := m.Status()
	if math.Abs(st.Settings.GuideRateRa-0.5) > 1e-12 {
		t.Errorf("settings guide_rate_ra = %.12f, want 0.5", st.Settings.GuideRateRa)
	}
	if math.Abs(st.Settings.GuideRateDec-0.25) > 1e-12 {
		t.Errorf("settings guide_rate_dec = %.12f, want 0.25", st.Settings.GuideRateDec)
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
