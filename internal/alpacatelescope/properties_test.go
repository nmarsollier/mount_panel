package alpacatelescope

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// propertyHandlers are the read-only handlers that fetch from the device. When
// the serial link is down, each must answer Not Connected (1027) and never a
// silent success with a false/zero value (fix #4).
var propertyHandlers = []struct {
	name  string
	h     gin.HandlerFunc
	query string
}{
	{"slewing", getSlewing, ""},
	{"tracking", getTracking, ""},
	{"atpark", getAtPark, ""},
	{"athome", getAtHome, ""},
	{"ispulseguiding", getIsPulseGuiding, ""},
	{"rightascension", getRightAscension, ""},
	{"declination", getDeclination, ""},
	{"sideofpier", getSideOfPier, ""},
	{"siderealtime", getSiderealTime, ""},
	{"altitude", getAltitude, ""},
	{"azimuth", getAzimuth, ""},
	{"sitelatitude", getSiteLatitude, ""},
	{"sitelongitude", getSiteLongitude, ""},
	{"siteelevation", getSiteElevation, ""},
	{"guideraterightascension", getGuideRateRightAscension, ""},
	{"guideratedeclination", getGuideRateDeclination, ""},
	{"utcdate", getUTCDate, ""},
	{"axisrates", getAxisRates, "Axis=0"},
	{"devicestate", getDeviceState, ""},
}

// TestPropertyHandlersReportNotConnected drives every device read with the
// mount's serial link down and asserts the handler surfaces ErrorNumber=1027
// instead of a zero value. It is fully automatic: the singleton mount is set to
// a disconnected model (nil client), so every read fails immediately.
func TestPropertyHandlersReportNotConnected(t *testing.T) {
	// A nil client keeps the mount disconnected, so every read fails.
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))

	for _, ph := range propertyHandlers {
		t.Run(ph.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("GET", "/?"+ph.query, nil)
			ph.h(c)

			var r alpaca.Response
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
				t.Fatalf("handler wrote non-JSON: %v", err)
			}
			if r.ErrorNumber != alpaca.ErrNotConnected {
				t.Errorf("ErrorNumber=%d, want %d (Not Connected)", r.ErrorNumber, alpaca.ErrNotConnected)
			}
		})
	}
}

// TestOpticalPropertiesNotImplemented verifies the aperture and focal-length
// properties are PropertyNotImplemented (1024), never a fictitious value (ALP18).
func TestOpticalPropertiesNotImplemented(t *testing.T) {
	mount.SetInstance(mount.NewForTest(nil, 0, true, nil))
	for _, h := range []struct {
		name string
		fn   gin.HandlerFunc
	}{
		{"aperturearea", getApertureArea},
		{"aperturediameter", getApertureDiameter},
		{"focallength", getFocalLength},
	} {
		t.Run(h.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("GET", "/", nil)
			h.fn(c)
			var r alpaca.Response
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
				t.Fatalf("non-JSON: %v", err)
			}
			if r.ErrorNumber != alpaca.ErrNotImplemented {
				t.Errorf("ErrorNumber=%d, want %d (Not Implemented)", r.ErrorNumber, alpaca.ErrNotImplemented)
			}
		})
	}
}
