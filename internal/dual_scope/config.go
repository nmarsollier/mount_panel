package dual_scope

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// configPath returns the single dual-scope calibration file, alongside the
// gateway astronomical config in the user config directory.
func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "mount_panel_dual_scope.json"
	}
	return filepath.Join(dir, "mount_panel", "dual_scope.json")
}

// configFile is the calibration file path; overridable in tests.
var configFile = configPath()

// Load returns the persisted calibration. The second result is false when no
// configuration has been saved yet; a malformed or incomplete configuration is an
// error (never silently accepted).
func Load() (Calibration, bool, error) {
	data, err := os.ReadFile(configFile)
	if os.IsNotExist(err) {
		return Calibration{}, false, nil
	}
	if err != nil {
		return Calibration{}, false, fmt.Errorf("read dual_scope config: %w", err)
	}
	var cal Calibration
	if err := json.Unmarshal(data, &cal); err != nil {
		return Calibration{}, false, fmt.Errorf("parse dual_scope config: %w", err)
	}
	if err := validateCalibration(cal); err != nil {
		return Calibration{}, false, err
	}
	return cal, true, nil
}

// validateCalibration rejects an incomplete or unusable calibration: both
// instrument identities must be present, and the offset must be a finite,
// non-zero unit vector.
func validateCalibration(cal Calibration) error {
	if !instrumentPresent(cal.Main) || !instrumentPresent(cal.Guide) {
		return errors.New("dual_scope: calibration missing instrument identity")
	}
	if !isFinite(cal.Offset.Dx) || !isFinite(cal.Offset.Dy) || !isFinite(cal.Offset.Dz) {
		return errors.New("dual_scope: calibration offset not finite")
	}
	n := cal.Offset.Dx*cal.Offset.Dx + cal.Offset.Dy*cal.Offset.Dy + cal.Offset.Dz*cal.Offset.Dz
	if n < 0.5 {
		return errors.New("dual_scope: calibration offset is zero-length")
	}
	if !isFinite(cal.ThetaM) {
		return errors.New("dual_scope: calibration position angle not finite")
	}
	return nil
}

func instrumentPresent(i Instrument) bool {
	return i.ProfileID != "" || i.ProfileName != "" || i.CameraName != ""
}

// Save persists the calibration, overwriting any existing configuration.
func Save(cal Calibration) error {
	data, err := json.MarshalIndent(cal, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(configFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dual_scope-*.tmp")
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
	if err := os.Rename(name, configFile); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
