package mount

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	lat, lon := -32.5, -68.5
	elev := 750.0
	ra, dec := 0.5, 0.6
	cfg := config{
		SiteLat:       &lat,
		SiteLon:       &lon,
		SiteElevation: &elev,
		GuideRateRa:   &ra,
		GuideRateDec:  &dec,
	}
	if err := saveConfigTo(cfg, path); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.SiteLat == nil || got.SiteLon == nil || *got.SiteLat != lat || *got.SiteLon != lon ||
		*got.SiteElevation != elev || *got.GuideRateRa != ra || *got.GuideRateDec != dec {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
}

func TestConfigMissingFileDefaults(t *testing.T) {
	cfg, err := loadConfigFrom(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Historical behavior: an absent config seeds the factory observer site defaults.
	if cfg.SiteLat == nil || cfg.SiteLon == nil {
		t.Fatal("missing file did not yield the default configured site")
	}
	if cfg.SiteLat == nil || *cfg.SiteLat != defaultSiteLat ||
		cfg.SiteLon == nil || *cfg.SiteLon != defaultSiteLon ||
		cfg.SiteElevation == nil || *cfg.SiteElevation != defaultSiteElevation {
		t.Fatalf("historical site defaults not applied: %+v", cfg)
	}
	if *cfg.GuideRateRa != defaultGuideRate || *cfg.GuideRateDec != defaultGuideRate {
		t.Fatalf("default guide rates not applied: %+v", cfg)
	}
}

// TestConfigHistoricalDefaultsLiteral asserts the owner-approved literal values independently of
// the production constants, so a drift in the constants is caught.
func TestConfigHistoricalDefaultsLiteral(t *testing.T) {
	cfg, err := loadConfigFrom(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if *cfg.SiteLat != -32.8908 || *cfg.SiteLon != -68.8272 || *cfg.SiteElevation != 750 {
		t.Fatalf("historical defaults drifted: lat=%v lon=%v elev=%v", *cfg.SiteLat, *cfg.SiteLon, *cfg.SiteElevation)
	}
}

// TestConfigEmptyJSONDefaults verifies an empty JSON object falls back to the defaults.
func TestConfigEmptyJSONDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteLat == nil || cfg.SiteLon == nil || *cfg.SiteLat != defaultSiteLat || *cfg.SiteLon != defaultSiteLon {
		t.Fatalf("empty JSON did not fall back to defaults: %+v", cfg)
	}
}

// TestConfigNullFieldsDefaults verifies explicit null coordinates fall back to the defaults.
func TestConfigNullFieldsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"site_lat": null, "site_lon": null, "site_elevation": null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteLat == nil || cfg.SiteLon == nil || *cfg.SiteLat != defaultSiteLat || *cfg.SiteLon != defaultSiteLon || *cfg.SiteElevation != defaultSiteElevation {
		t.Fatalf("null fields did not fall back to defaults: %+v", cfg)
	}
}

// TestConfigOmittedFieldDefaults verifies an omitted coordinate falls back to its default.
func TestConfigOmittedFieldDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"site_lat": 30.0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteLat == nil || cfg.SiteLon == nil || *cfg.SiteLat != 30.0 || *cfg.SiteLon != defaultSiteLon {
		t.Fatalf("omitted longitude did not fall back to default: %+v", cfg)
	}
}

// TestConfigCustomValuesPreserved verifies explicitly persisted custom values are preserved.
func TestConfigCustomValuesPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"site_lat": 10.5, "site_lon": -20.25, "site_elevation": 123}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if *cfg.SiteLat != 10.5 || *cfg.SiteLon != -20.25 || *cfg.SiteElevation != 123 {
		t.Fatalf("custom values not preserved: %+v", cfg)
	}
}

// TestConfigExplicitZerosPreserved verifies explicit zero coordinates are preserved and configured.
func TestConfigExplicitZerosPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"site_lat": 0, "site_lon": 0, "site_elevation": 0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteLat == nil || cfg.SiteLon == nil || *cfg.SiteLat != 0 || *cfg.SiteLon != 0 || *cfg.SiteElevation != 0 {
		t.Fatalf("explicit zeros not preserved: %+v", cfg)
	}
}

// TestConfigEffectiveSiteExposure verifies the effective site is exposed through the public
// accessors after the production load path, without duplicating the Init site-assignment logic.
// (The singleton Init() is exercised at runtime, not unit-tested, to avoid a test-only
// production abstraction.)
func TestConfigEffectiveSiteExposure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := loadConfigFrom(path) // missing → historical defaults
	if err != nil {
		t.Fatal(err)
	}
	m := &Mount{configFile: path}
	if err := m.SetSite(*cfg.SiteLat, *cfg.SiteLon, *cfg.SiteElevation); err != nil {
		t.Fatal(err)
	}
	if !m.siteConfigured() || m.SiteLatitude() != *cfg.SiteLat ||
		m.SiteLongitude() != *cfg.SiteLon || m.SiteElevation() != *cfg.SiteElevation {
		t.Fatalf("effective site not exposed: lat=%v lon=%v elev=%v",
			m.SiteLatitude(), m.SiteLongitude(), m.SiteElevation())
	}
}

// TestPersistenceSurvivesRestart simulates the save → restart → recover cycle over the
// production loadConfigFrom/SetSite/saveConfigTo path with isolated storage: a first start shows
// factory defaults, a custom site is persisted, and a reload recovers the custom values.
func TestPersistenceSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	cfg1, err := loadConfigFrom(path) // "first start": no file → factory defaults
	if err != nil {
		t.Fatal(err)
	}
	if cfg1.SiteLat == nil || cfg1.SiteLon == nil || *cfg1.SiteLat != defaultSiteLat || *cfg1.SiteLon != defaultSiteLon {
		t.Fatalf("first start did not show factory defaults: %+v", cfg1)
	}

	m := &Mount{configFile: path}
	if err := m.SetSite(10.5, -20.25, 123); err != nil {
		t.Fatal(err)
	}

	cfg2, err := loadConfigFrom(path) // "restart": reload the persisted file
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.SiteLat == nil || cfg2.SiteLon == nil || *cfg2.SiteLat != 10.5 || *cfg2.SiteLon != -20.25 || *cfg2.SiteElevation != 123 {
		t.Fatalf("restart did not recover the custom site: %+v", cfg2)
	}
}

func TestConfigValidZeroCoordinates(t *testing.T) {
	// lat=0, lon=0 are valid geographical coordinates, distinct from missing: the
	// production site predicate treats a present coordinate — even zero — as configured.
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := m.SetSite(0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if !m.siteConfigured() {
		t.Fatal("zero coordinates not treated as configured")
	}
}

func TestConfigIncompleteSite(t *testing.T) {
	// A single coordinate (or elevation alone) does not establish a configured site.
	latOnly := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := latOnly.SetSiteLatitude(30.0); err != nil {
		t.Fatal(err)
	}
	if latOnly.siteConfigured() {
		t.Fatal("latitude alone established a configured site")
	}
	lonOnly := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := lonOnly.SetSiteLongitude(-60.0); err != nil {
		t.Fatal(err)
	}
	if lonOnly.siteConfigured() {
		t.Fatal("longitude alone established a configured site")
	}
	elevOnly := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := elevOnly.SetSiteElevation(750); err != nil {
		t.Fatal(err)
	}
	if elevOnly.siteConfigured() {
		t.Fatal("elevation alone established a configured site")
	}
}

func TestConfigInvalidRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	badLat := 120.0
	if err := saveConfigTo(config{SiteLat: &badLat}, path); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfigFrom(path); err == nil {
		t.Fatal("out-of-range latitude accepted")
	}
}

func TestConfigMalformedRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfigFrom(path); err == nil {
		t.Fatal("malformed config accepted")
	}
}

func TestSettersPreserveUnrelatedValues(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := m.SetSite(-32.5, -68.5, 750); err != nil {
		t.Fatal(err)
	}
	if err := m.SetGuideRateRA(0.5); err != nil {
		t.Fatal(err)
	}
	if !m.siteConfigured() || m.SiteLatitude() != -32.5 || m.SiteLongitude() != -68.5 || m.SiteElevation() != 750 {
		t.Fatal("site lost after guide-rate update")
	}
	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteLat == nil || cfg.SiteLon == nil || *cfg.SiteLat != -32.5 || *cfg.SiteElevation != 750 || *cfg.GuideRateRa != 0.5 {
		t.Fatalf("persisted config mismatch: %+v", cfg)
	}
}

func TestConfigValidationBeforeCommit(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := m.SetSite(-32.5, -68.5, 750); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSiteLatitude(120.0); err == nil {
		t.Fatal("out-of-range latitude accepted")
	}
	if m.SiteLatitude() != -32.5 {
		t.Fatalf("memory changed after rejected setter: %v", m.SiteLatitude())
	}
	cfg, _ := loadConfigFrom(m.configFile)
	if *cfg.SiteLat != -32.5 {
		t.Fatalf("disk changed after rejected setter: %v", *cfg.SiteLat)
	}
}

func TestPartialSiteSurvivesReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	m := &Mount{configFile: path}
	if err := m.SetSiteLatitude(30.0); err != nil {
		t.Fatal(err)
	}
	if m.siteConfigured() {
		t.Fatal("latitude alone configured the in-memory site")
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	// Historical behavior: the missing longitude falls back to its default on reload,
	// while the explicit latitude is preserved.
	if cfg.SiteLat == nil || *cfg.SiteLat != 30 ||
		cfg.SiteLon == nil || *cfg.SiteLon != defaultSiteLon {
		t.Fatalf("partial site not reconciled with the default on reload: %+v", cfg)
	}
}

func TestConcurrentSettersNoLostUpdate(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				errs[i] = m.SetSiteLatitude(float64(i))
			} else {
				errs[i] = m.SetGuideRateRA(float64(i) / 100)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("setter %d: %v", i, err)
		}
	}
	// Memory and disk must agree on every affected persisted property.
	cfg, err := loadConfigFrom(m.configFile)
	if err != nil {
		t.Fatal(err)
	}
	if m.SiteLatitude() != *cfg.SiteLat {
		t.Fatalf("site lat divergence: memory %v, disk %v", m.SiteLatitude(), *cfg.SiteLat)
	}
	if m.GuideRateRA() != *cfg.GuideRateRa {
		t.Fatalf("guide rate divergence: memory %v, disk %v", m.GuideRateRA(), *cfg.GuideRateRa)
	}
}

func TestPersistenceFailurePreservesState(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Mount{configFile: filepath.Join(blocker, "config.json")}
	m.site = siteLocation{lat: float64Ptr(-32.5), lon: float64Ptr(-68.5), elevation: 750}
	m.guideRateRa = 0.5
	m.guideRateDec = 0.5

	if err := m.SetSiteLatitude(30.0); err == nil {
		t.Fatal("expected persistence failure")
	}
	if m.SiteLatitude() != -32.5 {
		t.Fatalf("memory changed after failed persist: %v", m.SiteLatitude())
	}
}

func TestConfigFractionalElevationPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	m := &Mount{configFile: path}
	// A fractional elevation is preserved exactly (ALP15), including zero and negative.
	for _, elev := range []float64{750.5, 0, -150.25, 10000} {
		if err := m.SetSiteElevation(elev); err != nil {
			t.Fatalf("SetSiteElevation(%v): %v", elev, err)
		}
		got, err := loadConfigFrom(path)
		if err != nil {
			t.Fatal(err)
		}
		if got.SiteElevation == nil || *got.SiteElevation != elev {
			t.Errorf("elevation round-trip = %v, want %v", got.SiteElevation, elev)
		}
	}
}

func TestConfigIntegerElevationBackwardCompatible(t *testing.T) {
	// An existing config persisted with an integer elevation loads unchanged as the
	// equivalent float64 (JSON numbers are unmarshaled into float64) (ALP15).
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"site_lat": -32.5, "site_lon": -68.5, "site_elevation": 750}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteElevation == nil || *cfg.SiteElevation != 750.0 {
		t.Errorf("integer elevation = %v, want 750.0", cfg.SiteElevation)
	}
}

func TestConfigElevationOutOfRange(t *testing.T) {
	m := &Mount{configFile: filepath.Join(t.TempDir(), "config.json")}
	if err := m.SetSiteElevation(-301); err == nil {
		t.Error("elevation below -300 accepted")
	}
	if err := m.SetSiteElevation(10001); err == nil {
		t.Error("elevation above 10000 accepted")
	}
}
