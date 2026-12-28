package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRequiresDevice(t *testing.T) {
	if err := run([]string{"x.csv"}); err == nil || !strings.Contains(err.Error(), "device") {
		t.Fatalf("run without --device: err = %v, want a device error", err)
	}
}

func TestRunRejectsInvalidPier(t *testing.T) {
	if err := run([]string{"--device", "H300", "--pier", "north", "x.csv"}); err == nil || !strings.Contains(err.Error(), "pier") {
		t.Fatalf("invalid --pier: err = %v, want a pier error", err)
	}
}

func TestRunRejectsInvalidTrain(t *testing.T) {
	if err := run([]string{"--device", "H300", "--train", "1.5", "x.csv"}); err == nil || !strings.Contains(err.Error(), "train") {
		t.Fatalf("invalid --train: err = %v, want a train error", err)
	}
}

func TestRunRequiresCSV(t *testing.T) {
	if err := run([]string{"--device", "H300"}); err == nil || !strings.Contains(err.Error(), "CSV") {
		t.Fatalf("run without CSV: err = %v, want a CSV error", err)
	}
}

func TestRunReadOnlyFit(t *testing.T) {
	// A clean synthetic capture (harmonics 1/2/4 of 3.574°) must fit read-only without
	// touching config.json or hardware.
	path := filepath.Join(t.TempDir(), "east.csv")
	writeSyntheticCSV(t, path, 3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 1200, "east")
	if err := run([]string{"--device", "H300", path}); err != nil {
		t.Fatalf("read-only fit: %v", err)
	}
}

func TestRunAcceptRequiresConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "east.csv")
	writeSyntheticCSV(t, path, 3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 1200, "east")
	if err := run([]string{"--device", "H300", "--accept", path}); err == nil || !strings.Contains(err.Error(), "config") {
		t.Fatalf("--accept without --config: err = %v, want a config error", err)
	}
}

func TestRunAcceptRejectsInvalidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "east.csv")
	writeSyntheticCSV(t, path, 3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 1200, "east")
	bad := filepath.Join(t.TempDir(), "config.json")
	if err := run([]string{"--device", "H300", "--accept", "--config", bad, path}); err == nil {
		t.Fatal("--accept with a missing config file accepted")
	}
}

func TestRunAcceptNoSuitableModel(t *testing.T) {
	// A flat capture yields no suitable model, so --accept must fail without touching
	// the (valid) config.
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"site_lat": -32.8}`), 0o644); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(t.TempDir(), "flat.csv")
	writeFlatCSV(t, csvPath)

	if err := run([]string{"--device", "H300", "--accept", "--config", configPath, csvPath}); err == nil || !strings.Contains(err.Error(), "no suitable model") {
		t.Fatalf("--accept on a flat capture: err = %v, want a no-suitable-model error", err)
	}
	data, _ := os.ReadFile(configPath)
	if strings.Contains(string(data), `"pec"`) {
		t.Fatalf("config modified despite no suitable model: %s", data)
	}
}

func TestRunAcceptPersistsModel(t *testing.T) {
	// A successful acceptance persists the model identity, pier side and components
	// into the given config, preserving unrelated settings.
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, []byte(`{"site_lat": -32.8908, "guide_rate_ra": 0.002089}`), 0o644); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(dir, "east.csv")
	writeSyntheticCSV(t, csvPath, 3.574, []float64{16, 8, 0, 4}, []float64{0.3, 1.1, 0, 2.0}, 1200, "east")

	if err := run([]string{"--device", "H300", "--accept", "--config", configPath, csvPath}); err != nil {
		t.Fatalf("accept: %v", err)
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{
		`"H300"`,            // device key and device_id
		`"east"`,            // pier key and pier_side
		`"amplitude_arcsec"`, // component persisted
		`"period_deg"`,
		`"phase_rad"`,
		`"site_lat"`, // unrelated settings preserved
		`-32.8908`,
		`"guide_rate_ra"`,
		`0.002089`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("persisted config missing %s:\n%s", want, s)
		}
	}
}

// writeSyntheticCSV writes a capture CSV whose cumulative signed correction reconstructs
// to the given harmonic family, mirroring the internal/pec test fixture so the offline
// tool can be exercised end-to-end.
func writeSyntheticCSV(t *testing.T, path string, fund float64, amps, phases []float64, n int, side string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("interval,send_wall_clock_ms,accept_wall_clock_ms,elapsed_ms,phase_deg,velocity_dps,duration_ms,pier_side,boot_id,tracking,uncertain\n")
	const spanDeg = 30.0
	prev := 0.0
	for i := 0; i < n; i++ {
		th := spanDeg * float64(i) / float64(n-1)
		d := 0.0
		for k, A := range amps {
			if A != 0 {
				d += A * math.Sin(2*math.Pi*th/(fund/float64(k+1)) + phases[k])
			}
		}
		delta := -(d - prev)
		prev = d
		v := delta / (0.1 * 3600.0)
		fmt.Fprintf(&b, "1,0,0,%d,%.6f,%.9f,100,%s,1,true,false\n", i*1000, th, v, side)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeFlatCSV writes a flat capture (zero correction) that yields no periodic evidence,
// so the fit is unsuitable.
func writeFlatCSV(t *testing.T, path string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("interval,elapsed_ms,phase_deg,velocity_dps,duration_ms,pier_side,boot_id,tracking,uncertain\n")
	const n = 300
	for i := 0; i < n; i++ {
		th := 30.0 * float64(i) / float64(n-1)
		fmt.Fprintf(&b, "1,%d,%.6f,0,0,east,1,true,false\n", i*1000, th)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
