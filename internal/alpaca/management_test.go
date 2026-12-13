package alpaca

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestConfiguredDevicesInventory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)
	SetConfiguredDevices([]DeviceInfo{
		{DeviceName: "NRM TELESCOPE", DeviceType: "Telescope", DeviceNumber: 0, UniqueID: "nrm-telescope"},
		{DeviceName: "NRM FOCUSER", DeviceType: "Focuser", DeviceNumber: 0, UniqueID: "nrm-focuser"},
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/management/v1/configureddevices", nil)
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}

	var resp configuredDevicesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if len(resp.Value) != 2 {
		t.Fatalf("configured devices = %d, want 2", len(resp.Value))
	}
	if resp.Value[0].DeviceType != "Telescope" || resp.Value[1].DeviceType != "Focuser" {
		t.Fatalf("unexpected inventory: %+v", resp.Value)
	}
}

func TestManagementRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)

	have := map[string]bool{}
	for _, r := range engine.Routes() {
		have[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{
		"GET /management/apiversions",
		"GET /management/v1/apiversions",
		"GET /management/description",
		"GET /management/v1/description",
		"GET /management/configureddevices",
		"GET /management/v1/configureddevices",
	} {
		if !have[want] {
			t.Errorf("route %q not registered", want)
		}
	}
}

func TestManagementTransactionEcho(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/management/v1/apiversions?ClientTransactionID=42", nil)
	engine.ServeHTTP(w, req)

	var resp apiVersionsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("non-JSON: %v", err)
	}
	if resp.ClientTransactionID != 42 {
		t.Errorf("ClientTransactionID = %d, want 42", resp.ClientTransactionID)
	}
	if resp.ServerTransactionID == 0 {
		t.Errorf("ServerTransactionID = 0, want nonzero")
	}
}

func TestManagementTransactionAbsent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/management/v1/apiversions", nil))

	var resp apiVersionsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("non-JSON: %v", err)
	}
	if resp.ClientTransactionID != 0 {
		t.Errorf("absent ClientTransactionID = %d, want 0", resp.ClientTransactionID)
	}
	if resp.ServerTransactionID == 0 {
		t.Errorf("ServerTransactionID = 0, want nonzero")
	}
}

func TestManagementConcurrentServerTx(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)

	const n = 20
	ids := make([]uint32, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/management/v1/apiversions", nil))
			var resp apiVersionsResponse
			_ = json.Unmarshal(w.Body.Bytes(), &resp)
			ids[i] = resp.ServerTransactionID
		}(i)
	}
	wg.Wait()

	seen := map[uint32]bool{}
	for _, id := range ids {
		if id == 0 {
			t.Errorf("zero ServerTransactionID")
		}
		if seen[id] {
			t.Errorf("duplicate ServerTransactionID %d", id)
		}
		seen[id] = true
	}
}

// TestSharedServerTxManagementAndDevice verifies that management and device
// endpoints allocate ServerTransactionIDs from one shared counter (ALP04): the
// mixed set is still unique under concurrency.
func TestSharedServerTxManagementAndDevice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)
	// A device route using a shared protocol-level handler (driverinfo, as every
	// adapter registers it) exercises the same NextServerTx path.
	engine.GET("/api/v1/telescope/0/driverinfo", GetDriverInfo)

	const n = 24
	ids := make([]uint32, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := "/management/v1/apiversions"
			if i%2 == 0 {
				path = "/api/v1/telescope/0/driverinfo"
			}
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			var resp txResponse
			_ = json.Unmarshal(w.Body.Bytes(), &resp)
			ids[i] = resp.ServerTransactionID
		}(i)
	}
	wg.Wait()

	seen := map[uint32]bool{}
	for _, id := range ids {
		if id == 0 {
			t.Errorf("zero ServerTransactionID")
		}
		if seen[id] {
			t.Errorf("duplicate ServerTransactionID %d across management/device", id)
		}
		seen[id] = true
	}
}

// txResponse decodes just the transaction fields of a management response.
type txResponse struct {
	ClientTransactionID uint32 `json:"ClientTransactionID"`
	ServerTransactionID uint32 `json:"ServerTransactionID"`
	ErrorNumber         int    `json:"ErrorNumber"`
}

func TestManagementEndpointsTransactionCases(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	InitManagement(engine)

	endpoints := []string{
		"/management/apiversions",
		"/management/v1/description",
		"/management/v1/configureddevices",
	}
	for _, ep := range endpoints {
		t.Run(ep, func(t *testing.T) {
			check := func(query string, wantCT uint32, wantStatus int) {
				t.Helper()
				w := httptest.NewRecorder()
				engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ep+query, nil))
				if w.Code != wantStatus {
					t.Fatalf("status = %d, want %d", w.Code, wantStatus)
				}
				if wantStatus != http.StatusOK {
					return
				}
				var resp txResponse
				if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
					t.Fatalf("non-JSON: %v", err)
				}
				if resp.ClientTransactionID != wantCT {
					t.Errorf("ClientTransactionID = %d, want %d", resp.ClientTransactionID, wantCT)
				}
				if resp.ServerTransactionID == 0 {
					t.Errorf("ServerTransactionID = 0, want nonzero")
				}
			}
			check("?ClientTransactionID=42", 42, http.StatusOK)
			check("?clienttransactionid=7", 7, http.StatusOK)                   // case-insensitive key
			check("", 0, http.StatusOK)                                         // absent → 0
			check("?ClientTransactionID=4294967295", 4294967295, http.StatusOK) // max uint32
			check("?ClientTransactionID=abc", 0, http.StatusBadRequest)
			check("?ClientTransactionID=", 0, http.StatusBadRequest) // empty
			check("?ClientTransactionID=1&ClientTransactionID=2", 0, http.StatusBadRequest)
		})
	}
}
