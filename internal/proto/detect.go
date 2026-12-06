package proto

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"go.bug.st/serial"
)

// CandidatePorts returns the USB CDC-ACM port names to probe, sorted. The
// mount and accessory controllers are CDC devices; non-CDC ports (Bluetooth,
// debug consoles) never match and only add a handshake timeout each, so they
// are excluded.
func CandidatePorts() ([]string, error) {
	ports, err := serial.GetPortsList()
	if err != nil {
		return nil, fmt.Errorf("enumerate serial ports: %w", err)
	}

	var cdc []string
	for _, name := range ports {
		if IsCdcName(name) {
			cdc = append(cdc, name)
		}
	}
	sort.Strings(cdc)
	return cdc, nil
}

// IsCdcName reports whether a port name looks like a USB CDC-ACM device.
func IsCdcName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "usbmodem") || // macOS
		strings.Contains(n, "ttyacm") || // Linux
		strings.Contains(n, "ttyusb") || // Linux / USB serial adapters
		strings.HasPrefix(n, "com") // Windows
}

// handshakeTimeout is how long a candidate port gets to answer the CSV
// handshake during detection. A foreign device (or a wrong-identity CSV device)
// does not answer the expected handshake, so a timeout cleanly excludes it.
const handshakeTimeout = 1500 * time.Millisecond

// Detect scans the CDC ports in order and returns the first device whose probe
// succeeds. probe wraps the freshly-opened CSV client in the device's typed
// client and performs its handshake, returning the typed client on success or an
// error on failure. On success the returned client owns the port, and the
// round-trip timeout is switched to the operational DefaultTimeout; on failure
// the client is closed (releasing the port) before the next candidate is tried.
// Detection is serialized across devices (DetectMu) and each candidate is
// claimed atomically, so a port already owned by another device is skipped.
func Detect[T any](label string, none error, probe func(base *CSVClient) (T, error)) (T, error) {
	DetectMu.Lock()
	defer DetectMu.Unlock()

	ports, err := CandidatePorts()
	if err != nil {
		var zero T
		return zero, err
	}

	for _, name := range ports {
		if !ClaimPort(name) {
			log.Printf("INFO %s: skip %s (owned by another device)", label, name)
			continue
		}

		p, err := OpenPort(name)
		if err != nil {
			ReleasePort(name)
			continue
		}

		base := NewCSVClient(p, name, handshakeTimeout)
		client, err := probe(base)
		if err == nil {
			base.SetTimeout(DefaultTimeout)
			return client, nil
		}
		log.Printf("INFO %s: probe %s: %v", label, name, err)
		base.Close()
	}

	var zero T
	return zero, none
}
