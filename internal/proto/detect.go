package proto

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"go.bug.st/serial"
)

// canonicalPort maps a macOS/BSD dial-in alias (/dev/tty.X) to its callout pair
// (/dev/cu.X). It is the canonical physical identity used for port ownership:
// ClaimPort/ReleasePort key on it so the two names of one device share one owner.
// CandidatePorts applies it conditionally, preferring the callout only when it is
// actually enumerated. Names that do not carry the cu/tty pair are unchanged.
func canonicalPort(name string) string {
	const tty = "/dev/tty."
	if strings.HasPrefix(name, tty) {
		return "/dev/cu." + name[len(tty):]
	}
	return name
}

// CandidatePorts returns the USB CDC-ACM port names to probe, sorted and
// de-duplicated by physical identity. On macOS the /dev/cu.X and /dev/tty.X names
// of one device collapse to a single entry, preferring the callout /dev/cu.X when
// it is enumerated and keeping the lone dial-in name otherwise. Non-CDC ports
// (Bluetooth, debug consoles) are excluded.
func CandidatePorts() ([]string, error) {
	ports, err := serial.GetPortsList()
	if err != nil {
		return nil, fmt.Errorf("enumerate serial ports: %w", err)
	}
	return cdcCandidates(ports), nil
}

// cdcCandidates filters raw port names to CDC-ACM candidates and de-duplicates
// by physical identity, preferring the callout /dev/cu.X when the pair is present
// and keeping a lone /dev/tty.X otherwise. Non-CDC names are excluded.
func cdcCandidates(ports []string) []string {
	// The set of CDC names actually present, so the callout is preferred only
	// when it exists and a lone dial-in endpoint is never discarded.
	present := make(map[string]bool)
	for _, name := range ports {
		if IsCdcName(name) {
			present[name] = true
		}
	}

	seen := make(map[string]bool)
	var cdc []string
	for _, name := range ports {
		if !IsCdcName(name) {
			continue
		}
		canon := name
		if cu := canonicalPort(name); cu != name && present[cu] {
			canon = cu // prefer the callout alias when the pair exists
		}
		if seen[canon] {
			continue
		}
		seen[canon] = true
		cdc = append(cdc, canon)
	}
	sort.Strings(cdc)
	return cdc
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

// candidatePorts and openPort are the discovery I/O seams, overridable in tests
// to drive Detect without real serial hardware.
var (
	candidatePorts = CandidatePorts
	openPort       = OpenPort
)

// candidateResult distinguishes why a candidate port was not usable.
type candidateResult int

const (
	candidateOK candidateResult = iota
	candidateOwned
	candidateOpenFailed
	candidateRejected
)

// Detect attempts the remembered port directly, before any serial enumeration,
// and only falls back to a full scan when the direct attempt fails. probe wraps
// the freshly-opened CSV client in the device's typed client and performs its
// handshake, returning the typed client on success or an error on failure. On
// success the returned client owns the port, and the round-trip timeout is
// switched to the operational DefaultTimeout; on failure the client is closed
// (releasing the port) before the next candidate is tried. Detection is
// serialized across devices (DetectMu) and each candidate is claimed atomically,
// so a port already owned by another device is skipped.
func Detect[T any](label string, none error, preferred string, probe func(base *CSVClient) (T, error)) (T, error) {
	DetectMu.Lock()
	defer DetectMu.Unlock()

	var zero T

	// Direct remembered-port attempt, before any enumeration (R06).
	if preferred != "" {
		log.Printf("[USB01] %s: trying remembered port %s directly", label, preferred)
		if c, res := tryCandidate(label, preferred, probe); res == candidateOK {
			return c, nil
		} else {
			switch res {
			case candidateOwned:
				log.Printf("[USB01] %s: remembered port %s owned by another device", label, preferred)
			case candidateOpenFailed:
				log.Printf("[USB01] %s: remembered port %s open failed", label, preferred)
			case candidateRejected:
				log.Printf("[USB01] %s: remembered port %s rejected by handshake", label, preferred)
			}
			log.Printf("[USB01] %s: remembered port failed, enumerating", label)
		}
	}

	ports, err := candidatePorts()
	if err != nil {
		return zero, err
	}
	if preferred != "" {
		log.Printf("[USB01] %s: fallback discovery, candidates %v", label, ports)
	} else {
		log.Printf("[USB01] %s: discovery start: no remembered port, candidates %v", label, ports)
	}

	for _, name := range ports {
		if name == preferred {
			continue // already attempted directly; avoid probing it twice
		}
		if c, res := tryCandidate(label, name, probe); res == candidateOK {
			return c, nil
		}
	}

	return zero, none
}

// tryCandidate claims, opens and probes one candidate port, returning the typed
// client when the handshake succeeds. The result reports why an unusable
// candidate was skipped; ownership and cleanup are always released on failure.
func tryCandidate[T any](label string, name string, probe func(base *CSVClient) (T, error)) (T, candidateResult) {
	var zero T
	if !ClaimPort(name) {
		log.Printf("INFO %s: skip %s (owned by another device)", label, name)
		return zero, candidateOwned
	}
	p, err := openPort(name)
	if err != nil {
		ReleasePort(name)
		log.Printf("INFO %s: open %s: %v", label, name, err)
		return zero, candidateOpenFailed
	}
	base := NewCSVClient(p, name, handshakeTimeout)
	client, err := probe(base)
	if err == nil {
		base.SetTimeout(DefaultTimeout)
		return client, candidateOK
	}
	log.Printf("INFO %s: probe %s: %v", label, name, err)
	base.Close()
	return zero, candidateRejected
}
