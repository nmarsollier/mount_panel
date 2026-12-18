package nina

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// loopbackNINA starts handler on the first free port of the approved discovery
// range and returns its endpoint, so the loopback+range endpoint validation is
// exercised end-to-end. It skips when no range port is free.
func loopbackNINA(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	for _, port := range probePorts {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		srv := httptest.NewUnstartedServer(handler)
		srv.Listener.Close() // release the random-port listener
		srv.Listener = l
		srv.Start()
		t.Cleanup(srv.Close)
		return "http://127.0.0.1:" + strconv.Itoa(port)
	}
	t.Skip("no free port in the N.I.N.A. discovery range")
	return ""
}

// newFakeNINA returns a handler emulating the Advanced API V2 discovery
// endpoints (version, camera info, profile) used by probe.
func newFakeNINA(version, name, displayName, profileName string, connected bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/api/version":
			writeEnvelopeJSON(w, strconv.Quote(version))
		case "/v2/api/equipment/camera/info":
			b, _ := json.Marshal(cameraInfo{Connected: connected, Name: name, DisplayName: displayName})
			writeEnvelopeJSON(w, string(b))
		case "/v2/api/profile/show":
			b, _ := json.Marshal(profileInfo{Name: profileName, Id: "id-" + profileName})
			writeEnvelopeJSON(w, string(b))
		default:
			http.NotFound(w, r)
		}
	}
}

// writeEnvelopeJSON writes a successful envelope whose Response field is the
// given raw JSON value.
func writeEnvelopeJSON(w http.ResponseWriter, responseJSON string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"Response":` + responseJSON + `,"Error":"","StatusCode":200,"Success":true,"Type":"API"}`))
}
