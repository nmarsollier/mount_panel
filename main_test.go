package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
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

// TestConfiguredDevices verifies the complete logical device inventory assembled
// at the composition point: four devices in the established order with their
// external identities unchanged.
func TestConfiguredDevices(t *testing.T) {
	devices := configuredDevices()
	if len(devices) != 4 {
		t.Fatalf("configured devices = %d, want 4", len(devices))
	}

	want := []struct{ name, typ, id string }{
		{"NRM TELESCOPE", "Telescope", "nrm-telescope"},
		{"NRM FOCUSER", "Focuser", "nrm-focuser"},
		{"NRM WEATHER", "ObservingConditions", "nrm-weather"},
		{"NRM SWITCH", "Switch", "nrm-switch"},
	}
	for i, w := range want {
		d := devices[i]
		if d.DeviceName != w.name || d.DeviceType != w.typ || d.UniqueID != w.id {
			t.Errorf("device %d = %+v, want name=%s type=%s id=%s", i, d, w.name, w.typ, w.id)
		}
	}
}

// TestCompositionRegistersRoutes verifies that composing the router registers
// the common management endpoints and a representative route for each of the
// four logical device adapters.
func TestCompositionRegistersRoutes(t *testing.T) {
	engine := composeRouter()

	have := map[string]bool{}
	for _, r := range engine.Routes() {
		have[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{
		"GET /management/v1/configureddevices",
		"GET /api/v1/telescope/0/connected",
		"GET /api/v1/focuser/0/position",
		"GET /api/v1/switch/0/maxswitch",
		"GET /api/v1/observingconditions/0/temperature",
	} {
		if !have[want] {
			t.Errorf("route %q not registered", want)
		}
	}
}

// TestProductionHTTPRouterExercisesFullPath issues real HTTP requests through the
// composed production router (admission middleware + all four adapters +
// management), verifying the routing, admission and response envelope path rather
// than direct handler invocation (CP5-B).
func TestProductionHTTPRouterExercisesFullPath(t *testing.T) {
	engine := composeRouter()

	send := func(method, target, body, contentType string) (int, *alpaca.Response) {
		t.Helper()
		var req *http.Request
		if body != "" {
			req = httptest.NewRequest(method, target, strings.NewReader(body))
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
		} else {
			req = httptest.NewRequest(method, target, nil)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		var r alpaca.Response
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			return w.Code, nil
		}
		return w.Code, &r
	}

	// Management inventory is served through the composed router.
	if code, r := send(http.MethodGet, "/management/v1/configureddevices", "", ""); code != http.StatusOK || r == nil || r.ErrorNumber != 0 {
		t.Fatalf("configureddevices: status=%d resp=%+v", code, r)
	}
	// A representative metadata route for each adapter resolves through the router.
	for _, p := range []string{
		"/api/v1/telescope/0/name",
		"/api/v1/focuser/0/description",
		"/api/v1/switch/0/maxswitch",
		"/api/v1/observingconditions/0/averageperiod",
	} {
		if code, r := send(http.MethodGet, p, "", ""); code != http.StatusOK || r == nil || r.ErrorNumber != 0 {
			t.Errorf("%s: status=%d resp=%+v", p, code, r)
		}
	}
	// The admission middleware rejects a PUT with an unsupported content type.
	if code, _ := send(http.MethodPut, "/api/v1/telescope/0/tracking", "Tracking=true", "application/json"); code != http.StatusBadRequest {
		t.Errorf("unsupported content-type status=%d, want 400", code)
	}
	// An unknown path is a 400, not a 404 (ALP03).
	if code, _ := send(http.MethodGet, "/api/v1/nope", "", ""); code != http.StatusBadRequest {
		t.Errorf("unknown path status=%d, want 400", code)
	}
}
