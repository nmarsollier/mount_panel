package alpacatelescope

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// newTelescopeRouter builds an isolated production router with the real admission
// middleware and the Telescope routes, exercising the full routing + admission +
// response path (CP5-B) rather than invoking a handler directly.
func newTelescopeRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	e := alpaca.NewRouter()
	Init(e)
	return e
}

// doHTTP issues a real HTTP request through the production router and decodes the
// Alpaca response envelope (or returns the raw status for non-envelope responses).
func doHTTP(t *testing.T, e *gin.Engine, method, target, body, contentType string) (int, *alpaca.Response) {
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
	e.ServeHTTP(w, req)

	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		return w.Code, nil
	}
	return w.Code, &r
}

// TestProductionHTTPPutExercisesFormBody verifies a PUT with a URL-encoded form
// body flows through the production admission middleware and reaches the handler
// (the known Telescope PUT test-helper gap). TrackingRate is a local setpoint that
// needs no physical connection or config persistence, so it isolates the HTTP
// protocol path.
func TestProductionHTTPPutExercisesFormBody(t *testing.T) {
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(nil) })
	e := newTelescopeRouter()

	// A PUT with a form body: the admission middleware parses it, and the handler
	// reads the value from the body (not the query string).
	code, r := doHTTP(t, e, http.MethodPut, "/api/v1/telescope/0/trackingrate", "TrackingRate=2", "application/x-www-form-urlencoded")
	if code != http.StatusOK || r == nil || r.ErrorNumber != 0 {
		t.Fatalf("PUT trackingrate: status=%d resp=%+v", code, r)
	}

	// The GET reads the stored value back through the router.
	code, r = doHTTP(t, e, http.MethodGet, "/api/v1/telescope/0/trackingrate", "", "")
	if code != http.StatusOK || r == nil || r.ErrorNumber != 0 {
		t.Fatalf("GET trackingrate: status=%d resp=%+v", code, r)
	}
	var v float64
	if err := json.Unmarshal(r.Value, &v); err != nil || v != 2 {
		t.Errorf("trackingrate = %s (err %v), want 2", r.Value, err)
	}
}

// TestProductionHTTPAdmission verifies the production admission middleware rejects
// malformed requests and routes invalid paths/methods through the real router.
func TestProductionHTTPAdmission(t *testing.T) {
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(nil) })
	e := newTelescopeRouter()

	// Missing Content-Type on a PUT with a body → 400.
	if code, _ := doHTTP(t, e, http.MethodPut, "/api/v1/telescope/0/tracking", "Tracking=true", ""); code != http.StatusBadRequest {
		t.Errorf("missing content-type status=%d, want 400", code)
	}
	// Unsupported Content-Type → 400.
	if code, _ := doHTTP(t, e, http.MethodPut, "/api/v1/telescope/0/tracking", "Tracking=true", "application/json"); code != http.StatusBadRequest {
		t.Errorf("json content-type status=%d, want 400", code)
	}
	// Unknown path → 400 (not 404).
	if code, _ := doHTTP(t, e, http.MethodGet, "/api/v1/telescope/0/nonsense", "", ""); code != http.StatusBadRequest {
		t.Errorf("unknown path status=%d, want 400", code)
	}
	// Unsupported method on a known path → 400.
	if code, _ := doHTTP(t, e, http.MethodPost, "/api/v1/telescope/0/name", "", ""); code != http.StatusBadRequest {
		t.Errorf("unsupported method status=%d, want 400", code)
	}
	// Metadata GET is accessible while disconnected (name → 200).
	code, r := doHTTP(t, e, http.MethodGet, "/api/v1/telescope/0/name", "", "")
	if code != http.StatusOK || r == nil || r.ErrorNumber != 0 {
		t.Errorf("name: status=%d resp=%+v", code, r)
	}
}

// TestProductionHTTPCaseInsensitiveParam verifies GET parameter keys are matched
// case-insensitively through the production router.
func TestProductionHTTPCaseInsensitiveParam(t *testing.T) {
	setConnectedMount(t)
	e := newTelescopeRouter()

	code, _ := doHTTP(t, e, http.MethodGet, "/api/v1/telescope/0/siteelevation?ClientTransactionID=7", "", "")
	if code != http.StatusOK {
		t.Fatalf("status=%d, want 200", code)
	}
	// Lowercase parameter key is accepted and echoed.
	_, r := doHTTP(t, e, http.MethodGet, "/api/v1/telescope/0/siteelevation?clienttransactionid=7", "", "")
	if r == nil || r.ClientTransactionID != 7 {
		t.Errorf("lowercase ClientTransactionID not echoed: %+v", r)
	}
}
