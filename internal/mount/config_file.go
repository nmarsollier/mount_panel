package mount

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// defaultGuideRate is the established guide-rate default (deg/s), matching the
// former firmware default.
const defaultGuideRate = 0.25

// defaultSiteLat, defaultSiteLon and defaultSiteElevation are the historical factory
// observer-site defaults (C firmware main/mount/mount_settings_load.c), restored per-field
// when the config file is absent or a coordinate is null/omitted. They are the single
// authoritative Go default — not duplicated in the UI.
const (
	defaultSiteLat       = -32.8908
	defaultSiteLon       = -68.8272
	defaultSiteElevation = 750.0
)

// minSiteElevation / maxSiteElevation bound the permitted site elevation
// (metres, ASCOM telescope convention); the official ITelescopeV4 page states
// only "InvalidValueException if an invalid elevation is set" without a numeric
// range, so this is the de-facto platform range.
const (
	minSiteElevation = -300.0
	maxSiteElevation = 10000.0
)

// configPath returns the gateway-owned astronomical configuration file, alongside
// the event database in the user config directory. It is independent of the
// disposable event database.
func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "mount_panel_config.json"
	}
	return filepath.Join(dir, "mount_panel", "config.json")
}

// config is the persistent gateway-owned astronomical configuration (D08), stored
// as JSON. Site latitude/longitude are nullable so a missing coordinate is
// distinguished from a valid zero; guide rates default to defaultGuideRate.
type config struct {
	SiteLat       *float64 `json:"site_lat"`
	SiteLon       *float64 `json:"site_lon"`
	SiteElevation *float64 `json:"site_elevation"`
	GuideRateRa   *float64 `json:"guide_rate_ra"`
	GuideRateDec  *float64 `json:"guide_rate_dec"`
}

// loadConfigFrom reads and validates the configuration at path. A missing file yields the
// historical observer-site defaults plus the guide-rate defaults; a present file overlays the
// persisted fields independently, so a null/omitted coordinate falls back to its default while
// an explicit value (including zero) is preserved. A malformed or out-of-range file is reported
// as an error, never silently replaced by apparently valid zero-valued settings.
func loadConfigFrom(path string) (config, error) {
	cfg := config{
		SiteLat:       float64Ptr(defaultSiteLat),
		SiteLon:       float64Ptr(defaultSiteLon),
		SiteElevation: float64Ptr(defaultSiteElevation),
		GuideRateRa:   float64Ptr(defaultGuideRate),
		GuideRateDec:  float64Ptr(defaultGuideRate),
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return config{}, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return config{}, fmt.Errorf("parse config: %w", err)
	}
	// A null (or omitted) coordinate means "use the default", mirroring the firmware's
	// per-field NVS overlay; an explicit persisted value, including zero, is left intact.
	if cfg.SiteLat == nil {
		cfg.SiteLat = float64Ptr(defaultSiteLat)
	}
	if cfg.SiteLon == nil {
		cfg.SiteLon = float64Ptr(defaultSiteLon)
	}
	if cfg.SiteElevation == nil {
		cfg.SiteElevation = float64Ptr(defaultSiteElevation)
	}
	if *cfg.SiteLat < -90 || *cfg.SiteLat > 90 {
		return config{}, fmt.Errorf("site_lat out of range")
	}
	if *cfg.SiteLon < -180 || *cfg.SiteLon > 180 {
		return config{}, fmt.Errorf("site_lon out of range")
	}
	if *cfg.SiteElevation < minSiteElevation || *cfg.SiteElevation > maxSiteElevation {
		return config{}, fmt.Errorf("site_elevation out of range")
	}
	if cfg.GuideRateRa != nil && (*cfg.GuideRateRa < 0 || *cfg.GuideRateRa > 1) {
		return config{}, fmt.Errorf("guide_rate_ra out of range")
	}
	if cfg.GuideRateDec != nil && (*cfg.GuideRateDec < 0 || *cfg.GuideRateDec > 1) {
		return config{}, fmt.Errorf("guide_rate_dec out of range")
	}
	if cfg.GuideRateRa == nil {
		cfg.GuideRateRa = float64Ptr(defaultGuideRate)
	}
	if cfg.GuideRateDec == nil {
		cfg.GuideRateDec = float64Ptr(defaultGuideRate)
	}
	return cfg, nil
}

// saveConfigTo writes the configuration atomically: it writes to a temporary file
// in the same directory and renames it over the target, so a crash never leaves a
// truncated file.
func saveConfigTo(cfg config, path string) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// currentConfig snapshots the current in-memory astronomical state under mu. The
// caller holds configMu, so the snapshot and the subsequent persist/publish are one
// serialized logical operation.
func (m *Mount) currentConfig() config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return config{
		SiteLat:       m.site.lat,
		SiteLon:       m.site.lon,
		SiteElevation: float64Ptr(m.site.elevation),
		GuideRateRa:   float64Ptr(m.guideRateRa),
		GuideRateDec:  float64Ptr(m.guideRateDec),
	}
}

// updateConfig validates a complete candidate, persists it, then publishes it to
// memory — a failed persistence leaves the in-memory state unchanged. The caller
// holds configMu.
func (m *Mount) updateConfig(next config) error {
	if err := saveConfigTo(next, m.configFile); err != nil {
		return err
	}
	m.mu.Lock()
	latChanged := next.SiteLat != nil && (m.site.lat == nil || *m.site.lat != *next.SiteLat)
	lonChanged := next.SiteLon != nil && (m.site.lon == nil || *m.site.lon != *next.SiteLon)
	if next.SiteLat != nil {
		m.site.lat = next.SiteLat
	}
	if next.SiteLon != nil {
		m.site.lon = next.SiteLon
	}
	if next.SiteElevation != nil {
		m.site.elevation = *next.SiteElevation
	}
	if next.GuideRateRa != nil {
		m.guideRateRa = *next.GuideRateRa
	}
	if next.GuideRateDec != nil {
		m.guideRateDec = *next.GuideRateDec
	}
	if latChanged || lonChanged {
		m.sync = nil
		m.astroRev++
	}
	m.mu.Unlock()
	return nil
}

func float64Ptr(v float64) *float64 { return &v }
