package pecstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/pec"
)

func testModel(pier string, amp float64) pec.AcceptedModel {
	return pec.AcceptedModel{
		Model: pec.Model{
			Gain:       1.0,
			Components: []pec.Component{{AmplitudeArcsec: amp, PeriodDeg: 3.574, PhaseRad: 0.3}},
			PierSide:   pier,
		},
		FundamentalDeg: 3.574,
		LearnedAtMs:    1735344000000,
		DeviceID:       "H300",
	}
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertAtPreservesUnrelatedSettingsAndUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, "{\n  \"site_lat\": -32.8908,\n  \"guide_rate_ra\": 0.002089,\n"+
		"  \"stow\": {\"H300\": {\"ra_deg\": 1.5, \"dec_deg\": -2.5}},\n"+
		"  \"pec\": {\"bft\": {\"east\": {\"model\": {\"gain\": 1.0, \"components\": []}, \"fundamental_deg\": 3.5, \"future_field\": \"keep-me\"}}}\n}\n")

	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err != nil {
		t.Fatal(err)
	}

	raw, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw["site_lat"]) != "-32.8908" {
		t.Fatalf("site_lat mutated: %s", raw["site_lat"])
	}
	if string(raw["guide_rate_ra"]) != "0.002089" {
		t.Fatalf("guide_rate_ra mutated: %s", raw["guide_rate_ra"])
	}
	if !strings.Contains(string(raw["stow"]), `"ra_deg": 1.5`) {
		t.Fatalf("stow mutated: %s", raw["stow"])
	}
	// The untouched bft model's unknown field must survive byte-for-byte.
	if !strings.Contains(string(raw["pec"]), "future_field") || !strings.Contains(string(raw["pec"]), "keep-me") {
		t.Fatalf("unknown field in untouched model lost: %s", raw["pec"])
	}
	// The int64 timestamp must round-trip exactly (never through float64).
	if !strings.Contains(string(raw["pec"]), "1735344000000") {
		t.Fatalf("learned_at_ms lost precision: %s", raw["pec"])
	}
}

func TestUpsertAtPreservesOtherModels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, `{"pec": {}}`)
	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err != nil {
		t.Fatal(err)
	}
	if err := UpsertAt(path, "H300", "west", testModel("west", 7.0)); err != nil {
		t.Fatal(err)
	}
	if err := UpsertAt(path, "bft", "east", testModel("east", 5.0)); err != nil {
		t.Fatal(err)
	}

	raw, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	pecBytes := string(raw["pec"])
	for _, want := range []string{`"H300"`, `"bft"`, `"east"`, `"west"`} {
		if !strings.Contains(pecBytes, want) {
			t.Fatalf("missing %s in pec: %s", want, pecBytes)
		}
	}
}

func TestUpsertAtRejectsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "config.json")
	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err == nil {
		t.Fatal("missing config file accepted")
	}
}

func TestUpsertAtRejectsEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, "")
	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err == nil {
		t.Fatal("empty config file accepted")
	}
}

func TestUpsertAtRejectsNullRoot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, "null")
	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err == nil {
		t.Fatal("null-root config accepted")
	}
}

func TestUpsertAtRejectsMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, "{not valid json")
	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err == nil {
		t.Fatal("malformed config accepted")
	}
}

func TestUpsertAtRejectsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, `{"pec": {}}`)
	if err := UpsertAt(path, "", "east", testModel("east", 1.0)); err == nil {
		t.Fatal("empty device id accepted")
	}
	if err := UpsertAt(path, "H300", "north", testModel("north", 1.0)); err == nil {
		t.Fatal("invalid pier side accepted")
	}
}

func TestUpsertAtRejectsCaseCollision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, `{"pec": {"h300": {"east": {}}}}`)
	err := UpsertAt(path, "H300", "east", testModel("east", 8.78))
	if err == nil || !strings.Contains(err.Error(), "collides") {
		t.Fatalf("case collision not rejected: %v", err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "H300") {
		t.Fatalf("config modified on a rejected collision: %s", data)
	}
}

func TestUpsertAtNullDeviceEntry(t *testing.T) {
	// A JSON-null device entry must not panic the write; it is treated as an empty
	// device and the target pier is written underneath it.
	path := filepath.Join(t.TempDir(), "config.json")
	writeConfig(t, path, `{"pec": {"H300": null}}`)
	if err := UpsertAt(path, "H300", "east", testModel("east", 8.78)); err != nil {
		t.Fatalf("null device entry: %v", err)
	}
	raw, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw["pec"]), `"east"`) {
		t.Fatalf("east pier not written after a null device entry: %s", raw["pec"])
	}
}

func TestValidateConfig(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.json")
	writeConfig(t, valid, `{"site_lat": -32.8}`)
	if err := ValidateConfig(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	for name, content := range map[string]string{
		"empty":    "",
		"null":     "null",
		"malformed": "{bad",
	} {
		p := filepath.Join(dir, name+".json")
		writeConfig(t, p, content)
		if err := ValidateConfig(p); err == nil {
			t.Fatalf("%s config accepted", name)
		}
	}
	if err := ValidateConfig(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing config accepted")
	}
}
