// Package pecstore persists accepted PEC models into the gateway config.json for
// offline tooling, without importing the mount package (which would pull the serial
// and SQLite stacks into a CLI). It edits only the target device/pier-side entry and
// leaves every other top-level key, device, pier side and unknown field untouched, so
// an offline acceptance never mutates unrelated settings or other accepted models.
//
// It is a deliberate, minimal parallel to mount's own config persistence: mount's
// load/save materializes site and guide-rate defaults and would rewrite unrelated
// fields, so an offline read-modify-write must not go through it. The write is atomic
// (temp file + rename) and requires an existing, valid JSON configuration file — an
// offline acceptance never silently creates or replaces a config.
package pecstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nmarsollier/mount_panel/internal/pec"
)

// ValidateConfig reports whether the config file at path is a valid existing JSON
// object: it rejects a missing, empty, malformed or null-root configuration.
func ValidateConfig(path string) error {
	_, err := readConfig(path)
	return err
}

// UpsertAt persists model as the accepted model for deviceID and pier side at the
// given config path, preserving every other device, pier side, unrelated setting and
// unknown field. The file must already be a valid JSON configuration (see
// ValidateConfig); the write is atomic. It never activates PEC or touches hardware.
func UpsertAt(path, deviceID, pierSide string, model pec.AcceptedModel) error {
	if deviceID == "" {
		return fmt.Errorf("pecstore: empty device id")
	}
	if pierSide != "east" && pierSide != "west" {
		return fmt.Errorf("pecstore: invalid pier side %q", pierSide)
	}
	raw, err := readConfig(path)
	if err != nil {
		return err
	}
	return upsert(path, raw, deviceID, pierSide, model)
}

func upsert(path string, raw map[string]json.RawMessage, deviceID, pierSide string, model pec.AcceptedModel) error {
	// Decode only the "pec" object, one level at a time, so every untouched device and
	// pier side stays a raw JSON value (unknown fields within them are preserved).
	devices := map[string]json.RawMessage{}
	if p, ok := raw["pec"]; ok && len(p) > 0 && string(p) != "null" {
		if err := json.Unmarshal(p, &devices); err != nil {
			return fmt.Errorf("pecstore: parse pec: %w", err)
		}
	}

	// Identity is case-sensitive; reject a case-insensitive collision with an existing
	// device key rather than silently creating a duplicate model under a new key.
	for k := range devices {
		if strings.EqualFold(k, deviceID) && k != deviceID {
			return fmt.Errorf("pecstore: device id %q collides with existing key %q (case-insensitive)", deviceID, k)
		}
	}

	piers := map[string]json.RawMessage{}
	if d, ok := devices[deviceID]; ok && len(d) > 0 {
		if err := json.Unmarshal(d, &piers); err != nil {
			return fmt.Errorf("pecstore: parse device %q: %w", deviceID, err)
		}
	}
	// A JSON-null device entry unmarshals to a nil map; reinitialize it so the
	// assignment below never writes to a nil map.
	if piers == nil {
		piers = map[string]json.RawMessage{}
	}

	b, err := json.Marshal(model)
	if err != nil {
		return err
	}
	piers[pierSide] = b

	inner, err := json.Marshal(piers)
	if err != nil {
		return err
	}
	devices[deviceID] = inner

	pecBytes, err := json.Marshal(devices)
	if err != nil {
		return err
	}
	raw["pec"] = pecBytes
	return writeRaw(path, raw)
}

// readConfig reads the config file as a raw top-level JSON map, rejecting a missing,
// empty, malformed or null-root configuration.
func readConfig(path string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("pecstore: read config %s: %w", path, err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("pecstore: config %s is empty", path)
	}
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("pecstore: config %s is malformed: %w", path, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("pecstore: config %s has a null root", path)
	}
	return raw, nil
}

// writeRaw writes the document atomically (temp file in the same directory, renamed
// over the target), so a crash never leaves a truncated config.
func writeRaw(path string, raw map[string]json.RawMessage) error {
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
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
