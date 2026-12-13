// Package deviceconn persists the last successfully connected serial port for each
// logical device (MOUNT, EAF, FAN, AMB), so discovery can prioritise the
// remembered port on the next connection (USB01). The remembered port is a
// discovery hint only; device identity, protocol compatibility and ownership are
// still validated by each device's handshake.
package deviceconn

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Device keys. The preference belongs to the logical device, not to an individual
// mount profile: H300, BFT and Monturita share the MOUNT preference.
const (
	Mount = "mount"
	EAF   = "eaf"
	Fan   = "fan"
	Amb   = "amb"
)

// prefs is the persisted JSON shape: one optional port per logical device.
type prefs struct {
	Mount string `json:"mount"`
	EAF   string `json:"eaf"`
	Fan   string `json:"fan"`
	Amb   string `json:"amb"`
}

// storePath is the persistence file path, alongside the gateway's other files in
// the user config directory; overridable in tests.
var storePath = defaultStorePath

func defaultStorePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "mount_panel_ports.json"
	}
	return filepath.Join(dir, "mount_panel", "ports.json")
}

// mu serialises the load-modify-save of the single shared file so concurrent
// connections of different devices cannot lose each other's update.
var mu sync.Mutex

// Remembered returns the last successfully connected port for the logical device,
// or "" when none is remembered or the file cannot be read. The persisted name is
// returned as-is: it is the endpoint that was actually connected, so a dial-in
// /dev/tty.X is used directly rather than rewritten to a possibly-nonexistent
// callout.
func Remembered(device string) string {
	mu.Lock()
	defer mu.Unlock()
	return rememberedAt(storePath(), device)
}

// Remember persists the last successfully connected port for the logical device.
func Remember(device, port string) error {
	mu.Lock()
	defer mu.Unlock()
	return rememberAt(storePath(), device, port)
}

// RememberConnected persists port for device and reports the outcome. label is
// the device's log component name (e.g. "Mount", "EAF"); preferred is the port
// remembered before this connection ("" when none). The outcome is logged only
// after the store actually succeeds, and only when something changed.
func RememberConnected(label, device, port, preferred string) {
	mu.Lock()
	defer mu.Unlock()
	rememberConnectedAt(storePath(), label, device, port, preferred)
}

// rememberConnectedAt is the unlocked core (the caller serialises); tests use it
// with a temporary path.
func rememberConnectedAt(path, label, device, port, preferred string) {
	if err := rememberAt(path, device, port); err != nil {
		log.Printf("[USB01] %s: persist remembered port failed: %v", label, err)
		return
	}
	switch {
	case preferred == "":
		log.Printf("[USB01] %s: saved remembered port %s", label, port)
	case preferred != port:
		log.Printf("[USB01] %s: updated remembered port %s -> %s", label, preferred, port)
	}
}

// rememberedAt is the unlocked core (the caller serialises); tests use it with a
// temporary path.
func rememberedAt(path, device string) string {
	p, err := readFile(path)
	if err != nil {
		log.Printf("WARN ports: read remembered port: %v", err)
		return ""
	}
	return p.get(device)
}

// rememberAt is the unlocked load-modify-save core. It skips the write when the
// persisted value already equals port, so reusing a remembered port does not
// rewrite ports.json. The comparison uses the freshly-read file under the
// caller's mutex, never a stale loaded value.
func rememberAt(path, device, port string) error {
	p, err := readFile(path)
	if err != nil {
		log.Printf("WARN ports: read remembered port: %v", err)
		p = prefs{}
	}
	if p.get(device) == port {
		return nil
	}
	if !p.set(device, port) {
		return fmt.Errorf("unknown device %q", device)
	}
	return writeFile(path, p)
}

func (p *prefs) get(device string) string {
	switch device {
	case Mount:
		return p.Mount
	case EAF:
		return p.EAF
	case Fan:
		return p.Fan
	case Amb:
		return p.Amb
	default:
		return ""
	}
}

func (p *prefs) set(device, port string) bool {
	switch device {
	case Mount:
		p.Mount = port
	case EAF:
		p.EAF = port
	case Fan:
		p.Fan = port
	case Amb:
		p.Amb = port
	default:
		return false
	}
	return true
}

// readFile reads the persisted preferences. A missing file yields an empty set
// (no preference) and is not an error.
func readFile(path string) (prefs, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return prefs{}, nil
	}
	if err != nil {
		return prefs{}, err
	}
	var p prefs
	if err := json.Unmarshal(data, &p); err != nil {
		return prefs{}, err
	}
	return p, nil
}

// writeFile persists the preferences atomically (temp file + rename).
func writeFile(path string, p prefs) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ports-*.tmp")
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
