package alpaca

import (
	"encoding/json"
	"os"
	"testing"
)

func TestIsDiscoveryRequest(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"valid version 1", "alpacadiscovery1", true},
		{"valid with reserved expansion bytes", "alpacadiscovery1\x00\x00\x00\x00", true},
		{"empty", "", false},
		{"prefix only (no version byte)", "alpacadiscovery", false},
		{"wrong prefix", "notalpacadiscovery1", false},
		{"unsupported numeric version", "alpacadiscovery2", false},
		{"unsupported letter version", "alpacadiscoveryA", false},
		{"garbage", "hello, world", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isDiscoveryRequest([]byte(tc.in)); got != tc.want {
				t.Fatalf("isDiscoveryRequest(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestDiscoveryResponseCarriesPort(t *testing.T) {
	b := discoveryResponse()
	var resp map[string]any
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatalf("discovery response is not valid JSON: %v", err)
	}
	// The AlpacaPort field must be present and carry the actual HTTP port (ALP08).
	port, ok := resp["AlpacaPort"].(float64)
	if !ok {
		t.Fatalf("discovery response is missing AlpacaPort: %s", b)
	}
	if int(port) != Port {
		t.Errorf("AlpacaPort = %v, want %d", port, Port)
	}
}

func TestResolveDiscoveryPort(t *testing.T) {
	os.Unsetenv("ALPACA_DISCOVERY_PORT")
	if got := resolveDiscoveryPort(); got != defaultDiscoveryPort {
		t.Errorf("default = %d, want %d", got, defaultDiscoveryPort)
	}
	os.Setenv("ALPACA_DISCOVERY_PORT", "40000")
	if got := resolveDiscoveryPort(); got != 40000 {
		t.Errorf("override = %d, want 40000", got)
	}
	os.Setenv("ALPACA_DISCOVERY_PORT", "abc")
	if got := resolveDiscoveryPort(); got != defaultDiscoveryPort {
		t.Errorf("invalid = %d, want default %d", got, defaultDiscoveryPort)
	}
	os.Setenv("ALPACA_DISCOVERY_PORT", "0")
	if got := resolveDiscoveryPort(); got != defaultDiscoveryPort {
		t.Errorf("out-of-range = %d, want default %d", got, defaultDiscoveryPort)
	}
	os.Unsetenv("ALPACA_DISCOVERY_PORT")
}
