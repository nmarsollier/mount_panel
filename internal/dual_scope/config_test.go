package dual_scope

import (
	"os"
	"path/filepath"
	"testing"
)

func testConfig(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "dual_scope.json")
}

func TestConfigRoundTrip(t *testing.T) {
	configFile = testConfig(t)
	if err := Save(sampleCalibration()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	cal, ok, err := Load()
	if err != nil || !ok {
		t.Fatalf("Load = (ok=%v, err=%v), want ok", ok, err)
	}
	if cal.Main.ProfileID != "pid-main" || cal.Guide.ProfileID != "pid-guide" {
		t.Fatalf("identities = %+v / %+v", cal.Main, cal.Guide)
	}
	if cal.Offset.Dx != offsetEast().Dx || cal.ThetaM != 0 {
		t.Fatalf("transform not preserved: %+v", cal)
	}
}

func TestConfigOverwrite(t *testing.T) {
	configFile = testConfig(t)
	first := sampleCalibration()
	if err := Save(first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.Offset.Dx = 0.5 // guidescope physically displaced
	if err := Save(second); err != nil {
		t.Fatal(err)
	}
	cal, ok, _ := Load()
	if !ok {
		t.Fatal("config missing after overwrite")
	}
	if cal.Offset.Dx != 0.5 {
		t.Fatalf("overwrite not applied: Dx = %v, want 0.5", cal.Offset.Dx)
	}
}

func TestConfigMissing(t *testing.T) {
	configFile = testConfig(t)
	if _, ok, err := Load(); err != nil || ok {
		t.Fatalf("Load missing = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
}

func TestConfigMalformed(t *testing.T) {
	path := testConfig(t)
	configFile = path
	if err := os.WriteFile(path, []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(); err == nil {
		t.Fatal("Load malformed succeeded, want error")
	}
}

func TestConfigRejectsMissingIdentity(t *testing.T) {
	configFile = testConfig(t)
	data := `{"main":{},"guide":{},"offset":{"dx":1,"dy":0,"dz":0},"theta_m":0}`
	if err := os.WriteFile(configFile, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(); err == nil {
		t.Fatal("Load of a calibration missing identity succeeded, want error")
	}
}

func TestConfigRejectsZeroOffset(t *testing.T) {
	configFile = testConfig(t)
	data := `{"main":{"camera_name":"M"},"guide":{"camera_name":"G"},"offset":{"dx":0,"dy":0,"dz":0},"theta_m":0}`
	if err := os.WriteFile(configFile, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(); err == nil {
		t.Fatal("Load of a zero-length offset succeeded, want error")
	}
}
