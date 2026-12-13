package alpaca

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// newTestEngine builds a fresh engine with the shared HTTP admission and error
// setup (the same as Router) so tests exercise the real middleware.
func newTestEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.RedirectTrailingSlash = false
	engine.HandleMethodNotAllowed = true
	engine.Use(gin.Recovery())
	engine.Use(admit())
	engine.Use(Events())
	engine.NoRoute(handleNoRoute)
	engine.NoMethod(handleNoMethod)
	return engine
}

// do issues a request. body, when non-empty, is sent as a URL-encoded form body.
func do(t *testing.T, engine *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

// ── ALP01/R01: parameter source and casing ─────────────────────────────────

func TestLookupParamPresenceAndCasing(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// GET: case-insensitive key, value casing preserved.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/?Name=MyMount", nil)
	if got, present := lookupParam(c, "name"); got != "MyMount" || !present {
		t.Errorf("lookupParam = %q,%v, want MyMount,true", got, present)
	}

	// Present-but-empty is distinct from absent (R03).
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest("GET", "/?Name=", nil)
	if got, present := lookupParam(c2, "Name"); got != "" || !present {
		t.Errorf("present-but-empty = %q,%v, want \"\",true", got, present)
	}

	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest("GET", "/", nil)
	if _, present := lookupParam(c3, "Name"); present {
		t.Errorf("absent key should not be present")
	}
}

func TestParamGetQueryCaseInsensitive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/?ID=5", nil)
	if got := Param(c, "Id"); got != "5" {
		t.Errorf("GET Param(Id) = %q, want 5 (case-insensitive)", got)
	}
}

func TestParamPutBodyCaseSensitive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("PUT", "/", strings.NewReader("Id=5&id=9"))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := Param(c, "Id"); got != "5" {
		t.Errorf("PUT Param(Id) = %q, want 5 (defined casing)", got)
	}
}

// ── ALP05/R05: serialization failure semantics ─────────────────────────────

func TestRawFloatNonFinite(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := RawFloat(v); len(got) != 0 {
			t.Errorf("RawFloat(%v) = %q, want empty", v, got)
		}
	}
	if got := string(RawFloat(1.5)); got != "1.500000" {
		t.Errorf("RawFloat(1.5) = %q, want 1.500000", got)
	}
}

func TestRawJSONMarshalError(t *testing.T) {
	if got := RawJSON(make(chan int)); len(got) != 0 {
		t.Errorf("RawJSON(chan) = %q, want empty", got)
	}
	if got := string(RawJSON([]int{1, 2})); got != "[1,2]" {
		t.Errorf("RawJSON([]int) = %q, want [1,2]", got)
	}
}

func TestWriteValueSerializationFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	WriteValue(c, nil, 0, 1) // empty value (serialization failure)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("empty value status = %d, want 500", w.Code)
	}

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	WriteValue(c2, json.RawMessage("{bad}"), 0, 1) // invalid raw JSON
	if w2.Code != http.StatusInternalServerError {
		t.Errorf("invalid raw status = %d, want 500", w2.Code)
	}
}

func TestWriteFloatNonFinite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	WriteFloat(c, math.NaN(), 0, 1)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("WriteFloat(NaN) status = %d, want 500", w.Code)
	}
}

// ── ALP03/R06: HTTP status ─────────────────────────────────────────────────

func TestHandleNoRouteAndNoMethod(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, h := range map[string]gin.HandlerFunc{
		"noRoute":  handleNoRoute,
		"noMethod": handleNoMethod,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		h(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s status = %d, want 400", name, w.Code)
		}
	}
}

// ── ALP04/R04: transaction validation ─────────────────────────────────────

func TestAdmitTransaction(t *testing.T) {
	engine := newTestEngine()
	engine.GET("/probe", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	cases := []struct {
		name string
		url  string
		want int
	}{
		{"valid ClientTransactionID", "/probe?ClientTransactionID=123", 200},
		{"absent", "/probe", 200},
		{"case-insensitive key", "/probe?clienttransactionid=123", 200},
		{"valid ClientID", "/probe?ClientID=7", 200},
		{"malformed", "/probe?ClientTransactionID=abc", 400},
		{"negative", "/probe?ClientTransactionID=-1", 400},
		{"overflow", "/probe?ClientTransactionID=4294967296", 400},
		{"duplicate", "/probe?ClientTransactionID=1&ClientTransactionID=2", 400},
		{"invalid ClientID", "/probe?ClientID=abc", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, engine, "GET", tc.url, "")
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}

// ── ALP03/R02/R03: ambiguity and malformed requests ────────────────────────

func TestAdmitRejectsAmbiguityAndMalformed(t *testing.T) {
	engine := newTestEngine()
	invoked := 0
	engine.GET("/probe", func(c *gin.Context) { invoked++; c.String(http.StatusOK, "ok") })

	cases := []struct {
		name string
		url  string
		want int
	}{
		{"single value", "/probe?Id=1", 200},
		{"duplicate value", "/probe?Id=1&Id=2", 400},
		{"conflicting casing", "/probe?Id=1&ID=2", 400},
		{"malformed encoding", "/probe?Id=%zz", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			invoked = 0
			w := do(t, engine, "GET", tc.url, "")
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
			if tc.want == 400 && invoked != 0 {
				t.Errorf("rejected request reached the handler")
			}
		})
	}
}

// ── ALP02/R06: routing normalization ───────────────────────────────────────

func TestRouterPathNormalization(t *testing.T) {
	engine := newTestEngine()
	engine.GET("/api/v1/test", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	cases := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"exact lowercase", "GET", "/api/v1/test", 200},
		{"uppercase rejected", "GET", "/API/V1/TEST", 400},
		{"trailing slash not redirected", "GET", "/api/v1/test/", 400},
		{"unknown path", "GET", "/api/v1/unknown", 400},
		{"unsupported method", "POST", "/api/v1/test", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, engine, tc.method, tc.path, "")
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}

// ── R01/R04: PUT transaction validation ────────────────────────────────────

func TestAdmitPutTransaction(t *testing.T) {
	engine := newTestEngine()
	invoked := 0
	engine.PUT("/probe", func(c *gin.Context) { invoked++; c.String(http.StatusOK, "ok") })

	cases := []struct {
		name   string
		target string
		body   string
		want   int
	}{
		{"valid ClientTransactionID", "/probe", "ClientTransactionID=123", 200},
		{"absent", "/probe", "", 200},
		{"empty ClientTransactionID", "/probe", "ClientTransactionID=", 400},
		{"malformed", "/probe", "ClientTransactionID=abc", 400},
		{"negative", "/probe", "ClientTransactionID=-1", 400},
		{"max uint32", "/probe", "ClientTransactionID=4294967295", 200},
		{"overflow", "/probe", "ClientTransactionID=4294967296", 400},
		{"duplicate", "/probe", "ClientTransactionID=1&ClientTransactionID=2", 400},
		{"valid ClientID", "/probe", "ClientID=7", 200},
		{"empty ClientID", "/probe", "ClientID=", 400},
		{"invalid ClientID", "/probe", "ClientID=abc", 400},
		{"wrong casing ignored", "/probe", "clienttransactionid=123", 200},
		{"wrong source (query) ignored", "/probe?ClientTransactionID=123", "", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			invoked = 0
			w := do(t, engine, "PUT", tc.target, tc.body)
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
			if tc.want == 400 && invoked != 0 {
				t.Errorf("rejected request reached the handler")
			}
		})
	}
}

// TestTransactionEcho verifies ClientTransactionID echo from the actual Alpaca
// response envelope for GET (query) and PUT (body).
func TestTransactionEcho(t *testing.T) {
	engine := newTestEngine()
	engine.GET("/echo", func(c *gin.Context) { WriteOK(c, ClientTransactionID(c), NextServerTx()) })
	engine.PUT("/echo", func(c *gin.Context) { WriteOK(c, ClientTransactionID(c), NextServerTx()) })

	var resp Response
	w := do(t, engine, "GET", "/echo?ClientTransactionID=123", "")
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("non-JSON response: %v", err)
	}
	if resp.ClientTransactionID != 123 {
		t.Errorf("GET echo = %d, want 123", resp.ClientTransactionID)
	}

	w = do(t, engine, "GET", "/echo", "")
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.ClientTransactionID != 0 {
		t.Errorf("absent echo = %d, want 0", resp.ClientTransactionID)
	}

	w = do(t, engine, "PUT", "/echo", "ClientTransactionID=456")
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.ClientTransactionID != 456 {
		t.Errorf("PUT echo = %d, want 456", resp.ClientTransactionID)
	}
}

// ── R02 (residual): Content-Type admission ─────────────────────────────────

func TestAdmitContentType(t *testing.T) {
	engine := newTestEngine()
	invoked := 0
	engine.PUT("/probe", func(c *gin.Context) { invoked++; c.String(http.StatusOK, "ok") })

	cases := []struct {
		name string
		ct   string
		body string
		want int
	}{
		{"parameterless PUT", "", "", 200},
		{"form-encoded", "application/x-www-form-urlencoded", "Id=1", 200},
		{"form-encoded with charset", "application/x-www-form-urlencoded; charset=utf-8", "Id=1", 200},
		{"body without content-type", "", "Id=1", 400},
		{"unsupported", "application/json", "Id=1", 400},
		{"invalid media-type suffix", "application/x-www-form-urlencoded; bogus", "Id=1", 400},
		{"malformed", "garbage", "Id=1", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			invoked = 0
			var req *http.Request
			if tc.body != "" {
				req = httptest.NewRequest("PUT", "/probe", strings.NewReader(tc.body))
			} else {
				req = httptest.NewRequest("PUT", "/probe", nil)
			}
			if tc.ct != "" {
				req.Header.Set("Content-Type", tc.ct)
			}
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
			if tc.want == 400 && invoked != 0 {
				t.Errorf("rejected request reached the handler")
			}
		})
	}
}

// TestCommonUnsupportedHandlers verifies the shared unsupported-operation
// handlers return the correct error numbers: the legacy Command* methods return
// NotImplemented (0x400), while the Action method returns ActionNotImplemented
// (0x40C) — its specific exception (ALP12).
func TestCommonUnsupportedHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := newTestEngine()
	engine.PUT("/commandblind", PutCommandBlind)
	engine.PUT("/commandbool", PutCommandBool)
	engine.PUT("/commandstring", PutCommandString)
	engine.PUT("/action", PutAction)

	cases := []struct {
		path string
		want int
	}{
		{"/commandblind", ErrNotImplemented},
		{"/commandbool", ErrNotImplemented},
		{"/commandstring", ErrNotImplemented},
		{"/action", ErrActionNotImplemented},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			w := do(t, engine, http.MethodPut, tc.path, "Action=dummy")
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			var resp Response
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("non-JSON: %v", err)
			}
			if resp.ErrorNumber != tc.want {
				t.Errorf("ErrorNumber = %d, want %d", resp.ErrorNumber, tc.want)
			}
		})
	}
}
