package proto

import (
	"errors"
	"log"
	"reflect"
	"strings"
	"testing"

	"go.bug.st/serial"
)

// withDetectSeams overrides the discovery I/O for the test and restores it on
// cleanup, so Detect can be driven without real serial hardware. The shared
// port-ownership map is cleared so a prior test's owned port does not leak in.
func withDetectSeams(t *testing.T, ports []string) {
	t.Helper()
	portOwners.Clear()
	oldCandidates, oldOpen := candidatePorts, openPort
	t.Cleanup(func() {
		candidatePorts, openPort = oldCandidates, oldOpen
		portOwners.Clear()
	})
	candidatePorts = func() ([]string, error) { return ports, nil }
	openPort = func(string) (serial.Port, error) { return newFakePort(), nil }
}

func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf strings.Builder
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	fn()
	return buf.String()
}

func TestCanonicalPort(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/dev/tty.usbmodem5", "/dev/cu.usbmodem5"},
		{"/dev/cu.usbmodem5", "/dev/cu.usbmodem5"},
		{"/dev/ttyACM0", "/dev/ttyACM0"}, // Linux: no cu/tty dot pair
		{"COM5", "COM5"},                 // Windows
	}
	for _, tc := range cases {
		if got := canonicalPort(tc.in); got != tc.want {
			t.Errorf("canonicalPort(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCDCCandidates(t *testing.T) {
	cases := []struct {
		name  string
		ports []string
		want  []string
	}{
		{
			"cu/tty pair collapses to the callout",
			[]string{"/dev/cu.usbmodem5", "/dev/tty.usbmodem5"},
			[]string{"/dev/cu.usbmodem5"},
		},
		{
			"lone tty alias is kept",
			[]string{"/dev/tty.usbmodem5"},
			[]string{"/dev/tty.usbmodem5"},
		},
		{
			"non-CDC names are excluded",
			[]string{"/dev/cu.Bluetooth-Incoming-Port", "/dev/cu.usbmodem5", "/dev/tty.usbmodem5"},
			[]string{"/dev/cu.usbmodem5"},
		},
		{
			"distinct suffixes are preserved",
			[]string{"/dev/cu.usbmodem5", "/dev/tty.usbmodem5", "/dev/cu.usbmodem6", "/dev/tty.usbmodem6"},
			[]string{"/dev/cu.usbmodem5", "/dev/cu.usbmodem6"},
		},
		{
			"Linux names are unchanged",
			[]string{"/dev/ttyACM0", "/dev/ttyUSB1"},
			[]string{"/dev/ttyACM0", "/dev/ttyUSB1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cdcCandidates(tc.ports); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("cdcCandidates(%v) = %v, want %v", tc.ports, got, tc.want)
			}
		})
	}
}

func TestClaimPortCanonicalOwnership(t *testing.T) {
	portOwners.Clear()
	defer portOwners.Clear()

	if !ClaimPort("/dev/cu.usbmodem5") {
		t.Fatal("ClaimPort(cu) = false, want true")
	}
	if ClaimPort("/dev/tty.usbmodem5") {
		t.Fatal("ClaimPort(tty alias) = true, want false (same physical device)")
	}
	if !ClaimPort("/dev/cu.usbmodem6") {
		t.Fatal("ClaimPort(cu6) = false, want true (distinct device)")
	}

	ReleasePort("/dev/tty.usbmodem5") // release via the dial-in alias
	if !ClaimPort("/dev/cu.usbmodem5") {
		t.Fatal("ClaimPort(cu) after ReleasePort(tty alias) = false, want true")
	}
}

func TestDetectPrefersRememberedPort(t *testing.T) {
	withDetectSeams(t, []string{"a", "b", "c"})

	var probed []string
	_, err := Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
		probed = append(probed, base.PortName())
		return "ok", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(probed) == 0 || probed[0] != "b" {
		t.Fatalf("first probed = %v, want remembered port b first", probed)
	}
}

func TestDetectDirectAttemptWithoutEnumeration(t *testing.T) {
	portOwners.Clear()
	defer portOwners.Clear()
	oldCandidates, oldOpen := candidatePorts, openPort
	defer func() { candidatePorts, openPort = oldCandidates, oldOpen }()

	enumerated := false
	candidatePorts = func() ([]string, error) {
		enumerated = true
		return []string{"a", "b"}, nil
	}
	openPort = func(string) (serial.Port, error) { return newFakePort(), nil }

	if _, err := Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
		return "ok", nil
	}); err != nil {
		t.Fatal(err)
	}
	if enumerated {
		t.Fatal("Detect enumerated despite a successful direct remembered-port attempt")
	}
}

func TestDetectNoPreferenceEnumerates(t *testing.T) {
	withDetectSeams(t, []string{"a", "b", "c"})

	var probed []string
	_, err := Detect("T", errors.New("none"), "", func(base *CSVClient) (string, error) {
		probed = append(probed, base.PortName())
		return "ok", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(probed) == 0 || probed[0] != "a" {
		t.Fatalf("first probed = %v, want a (no preference, sorted enumeration)", probed)
	}
}

func TestDetectFallsBackWhenRememberedFails(t *testing.T) {
	withDetectSeams(t, []string{"a", "b", "c"})

	var probed []string
	_, err := Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
		name := base.PortName()
		probed = append(probed, name)
		if name == "b" {
			return "", errors.New("rejected")
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(probed) < 2 || probed[0] != "b" || probed[1] != "a" {
		t.Fatalf("probe order = %v, want [b a]", probed)
	}
}

func TestDetectNoDuplicateProbe(t *testing.T) {
	withDetectSeams(t, []string{"a", "b", "c"})

	var probed []string
	_, _ = Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
		probed = append(probed, base.PortName())
		return "", errors.New("rejected")
	})
	// Direct attempt probes b; fallback enumerates [a b c] and skips b, so b is
	// probed exactly once.
	want := []string{"b", "a", "c"}
	if !reflect.DeepEqual(probed, want) {
		t.Fatalf("probe order = %v, want %v", probed, want)
	}
}

func TestDetectSkipsOwnedRememberedPort(t *testing.T) {
	withDetectSeams(t, []string{"a", "b", "c"})
	ClaimPort("b") // another device already owns the remembered port

	var probed []string
	_, err := Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
		probed = append(probed, base.PortName())
		return "ok", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(probed) == 0 || probed[0] != "a" {
		t.Fatalf("first probed = %v, want a (b is owned)", probed)
	}
}

func TestDetectOpenFailureReleasesOwnership(t *testing.T) {
	portOwners.Clear()
	defer portOwners.Clear()
	oldCandidates, oldOpen := candidatePorts, openPort
	defer func() { candidatePorts, openPort = oldCandidates, oldOpen }()

	candidatePorts = func() ([]string, error) { return []string{"a", "b"}, nil }
	openPort = func(name string) (serial.Port, error) {
		if name == "b" {
			return nil, errors.New("no such file")
		}
		return newFakePort(), nil
	}

	if _, err := Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
		return "ok", nil
	}); err != nil {
		t.Fatal(err)
	}
	if !ClaimPort("b") {
		t.Fatal("remembered port still owned after open failure (not released)")
	}
}

func TestDetectLogsRememberedPortPaths(t *testing.T) {
	t.Run("success via remembered port", func(t *testing.T) {
		withDetectSeams(t, []string{"a", "b", "c"})
		out := captureLog(t, func() {
			_, _ = Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
				return "ok", nil
			})
		})
		if !strings.Contains(out, "trying remembered port b directly") {
			t.Fatalf("log missing trying-directly message:\n%s", out)
		}
		if strings.Contains(out, "enumerating") || strings.Contains(out, "fallback discovery") {
			t.Fatalf("log must not report fallback on success:\n%s", out)
		}
	})

	t.Run("fallback when remembered port fails", func(t *testing.T) {
		withDetectSeams(t, []string{"a", "b", "c"})
		out := captureLog(t, func() {
			_, _ = Detect("T", errors.New("none"), "b", func(base *CSVClient) (string, error) {
				if base.PortName() == "b" {
					return "", errors.New("rejected")
				}
				return "ok", nil
			})
		})
		for _, want := range []string{
			"trying remembered port b directly",
			"remembered port b rejected by handshake",
			"remembered port failed, enumerating",
			"fallback discovery, candidates",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("log missing %q:\n%s", want, out)
			}
		}
	})
}
