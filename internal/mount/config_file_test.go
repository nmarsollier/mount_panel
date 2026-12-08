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
	elev := 750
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
	if !got.configured() || *got.SiteLat != lat || *got.SiteLon != lon ||
		*got.SiteElevation != elev || *got.GuideRateRa != ra || *got.GuideRateDec != dec {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
}

func TestConfigMissingFileDefaults(t *testing.T) {
	cfg, err := loadConfigFrom(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.configured() {
		t.Fatal("missing file reported a configured site")
	}
	if *cfg.GuideRateRa != defaultGuideRate || *cfg.GuideRateDec != defaultGuideRate {
		t.Fatalf("default guide rates not applied: %+v", cfg)
	}
}

func TestConfigValidZeroCoordinates(t *testing.T) {
	// lat=0, lon=0 are valid geographical coordinates, distinct from missing.
	lat, lon := 0.0, 0.0
	cfg := config{SiteLat: &lat, SiteLon: &lon}
	if !cfg.configured() {
		t.Fatal("zero coordinates not treated as configured")
	}
}

func TestConfigIncompleteSite(t *testing.T) {
	lat := 30.0
	if (config{SiteLat: &lat}).configured() {
		t.Fatal("latitude alone established a configured site")
	}
	lon := -60.0
	if (config{SiteLon: &lon}).configured() {
		t.Fatal("longitude alone established a configured site")
	}
	elev := 750
	if (config{SiteElevation: &elev}).configured() {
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
	if !cfg.configured() || *cfg.SiteLat != -32.5 || *cfg.SiteElevation != 750 || *cfg.GuideRateRa != 0.5 {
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
		t.Fatal("latitude alone configured the site")
	}
	cfg, err := loadConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.configured() || cfg.SiteLat == nil || *cfg.SiteLat != 30 || cfg.SiteLon != nil {
		t.Fatalf("partial site not preserved on reload: %+v", cfg)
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
