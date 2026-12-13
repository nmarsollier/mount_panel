package alpacatelescope

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

func runPut(t *testing.T, h gin.HandlerFunc, body string) *alpaca.Response {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx.Request = req
	h(ctx)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("malformed JSON: %v", err)
	}
	return &r
}

// TestConnectRequiresPhysicalProvider verifies the Telescope Connect/Connected
// handlers reject a connect while the mount is unreachable, and report the
// effective connection as false (ALP20).
func TestConnectRequiresPhysicalProvider(t *testing.T) {
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	t.Cleanup(func() { mount.SetInstance(nil) })

	if r := runPut(t, putConnect, ""); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("connect ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	if r := runPut(t, putConnected, "Connected=true"); r.ErrorNumber != alpaca.ErrNotConnected {
		t.Errorf("connected=true ErrorNumber=%d, want %d", r.ErrorNumber, alpaca.ErrNotConnected)
	}
	// Disconnect always succeeds and clears the intent.
	if r := runPut(t, putDisconnect, ""); r.ErrorNumber != 0 {
		t.Errorf("disconnect ErrorNumber=%d, want 0", r.ErrorNumber)
	}
	// Effective connection reads false with no physical provider.
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	getConnected(ctx)
	var r alpaca.Response
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("malformed JSON: %v", err)
	}
	if string(r.Value) != "false" {
		t.Errorf("connected Value=%s, want false", r.Value)
	}
}

// TestLogicallyDisconnectedBlocksPhysicalOperation verifies the R01 contract: a
// logically disconnected client cannot initiate a physical operation even though
// the physical provider remains available. The physical model stays independent
// (its operations are not gated on the logical intent).
func TestLogicallyDisconnectedBlocksPhysicalOperation(t *testing.T) {
	c := &mountproto.Client{CSVClient: proto.NewCSVClient(newBlockPort(), "fake", time.Second)}
	t.Cleanup(func() { c.Close() })
	m := mount.NewForTest(c, 0, true, nil) // physical up → logically connected by default
	if err := m.SetConnected(false); err != nil {
		t.Fatalf("disconnect: %v", err) // now logically disconnected, physical still up
	}
	mount.SetInstance(m)
	t.Cleanup(func() { mount.SetInstance(nil) })

	for _, h := range []struct {
		name string
		fn   gin.HandlerFunc
		body string
	}{
		{"park", putPark, ""},
		{"slew", putSlewToCoordinatesAsync, "RightAscension=6&Declination=-50"},
		{"moveaxis", putMoveAxis, "Axis=0&Rate=1"},
		{"tracking", putTracking, "Tracking=true"},
		{"findhome", putFindHome, ""},
		{"pulseguide", putPulseGuide, "Direction=0&Duration=100"},
	} {
		t.Run(h.name, func(t *testing.T) {
			r := runPut(t, h.fn, h.body)
			if r.ErrorNumber != alpaca.ErrNotConnected {
				t.Errorf("%s ErrorNumber=%d, want %d (Not Connected)", h.name, r.ErrorNumber, alpaca.ErrNotConnected)
			}
		})
	}

	// The physical model remains independently usable: the physical link is still up
	// even though the effective Alpaca connection is false.
	if !m.IsConnected() {
		t.Error("physical link should remain available while logically disconnected")
	}
	if m.Connected() {
		t.Error("effective connection should read false while logically disconnected")
	}
}
