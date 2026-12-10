package main

import (
	"io/fs"
	"strings"
	"testing"
)

// TestEmbeddedFrontendIsCurrent is a build-deployment regression: it verifies the embedded
// frontend build (frontend/dist, via //go:embed) contains the corrected observer-settings
// parser (reading the canonical `elevation` field) and the extracted AppLogic module. It fails
// while the dist is stale — the pre-E535 build still reads `d.elev`, so `updateSettings()` never
// persists and custom settings do not survive restart (ASTRO01.7.5.5 observer persistence
// regression). Rebuild with `cd frontend && npm run build` to satisfy it.
func TestEmbeddedFrontendIsCurrent(t *testing.T) {
	data, err := fs.ReadFile(assets, "frontend/dist/index.html")
	if err != nil {
		t.Fatalf("read embedded frontend: %v", err)
	}
	html := string(data)
	if strings.Contains(html, "parseFloat(d.elev)") {
		t.Fatal("embedded frontend is stale: still reads the pre-E535 parseFloat(d.elev)")
	}
	if !strings.Contains(html, "parseFloat(d.elevation)") {
		t.Fatal("embedded frontend does not read the canonical parseFloat(d.elevation)")
	}
	if !strings.Contains(html, "AppLogic") {
		t.Fatal("embedded frontend does not contain the extracted AppLogic module")
	}
}
