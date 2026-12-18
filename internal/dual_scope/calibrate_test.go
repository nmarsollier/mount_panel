package dual_scope

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/nina"
)

// rangeServer starts handler on the first free port of the N.I.N.A. discovery
// range and returns its endpoint, so the loopback+range endpoint validation in
// nina.CaptureSolve is exercised end-to-end.
func rangeServer(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	for port := 1888; port <= 1895; port++ {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		srv := httptest.NewUnstartedServer(handler)
		srv.Listener.Close()
		srv.Listener = l
		srv.Start()
		t.Cleanup(srv.Close)
		return "http://127.0.0.1:" + strconv.Itoa(port)
	}
	t.Skip("no free port in the N.I.N.A. discovery range")
	return ""
}

// solveEnvelope builds a successful Advanced API V2 capture response carrying the
// given solved coordinates (RA/Dec in degrees) and position angle.
func solveEnvelope(ra, dec, pa float64, success bool) string {
	res := map[string]any{
		"Image": nil,
		"PlateSolveResult": map[string]any{
			"Coordinates":   map[string]any{"RA": ra / 15.0, "RADegrees": ra, "Dec": dec, "DECDegrees": dec, "Epoch": 1},
			"PositionAngle": pa,
			"Pixscale":      1.0,
			"Radius":        0.5,
			"Flipped":       false,
			"Success":       success,
		},
	}
	b, _ := json.Marshal(res)
	return `{"Response":` + string(b) + `,"Error":"","StatusCode":200,"Success":true,"Type":"API"}`
}

func solveHandler(ra, dec, pa float64, success bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(solveEnvelope(ra, dec, pa, success)))
	}
}

func TestCalibrate(t *testing.T) {
	mainEP := rangeServer(t, solveHandler(83.0, -5.0, 10.0, true))
	guideEP := rangeServer(t, solveHandler(83.05, -5.05, 10.0, true))

	cal, err := Calibrate(context.Background(),
		nina.Instance{Endpoint: mainEP, ProfileID: "pid-m", ProfileName: "M", CameraName: "MCam"},
		nina.Instance{Endpoint: guideEP, ProfileID: "pid-g", ProfileName: "G", CameraName: "GCam"})
	if err != nil {
		t.Fatalf("Calibrate: %v", err)
	}
	if cal.Main.ProfileID != "pid-m" || cal.Guide.ProfileID != "pid-g" {
		t.Fatalf("identities = %+v / %+v", cal.Main, cal.Guide)
	}
	if cal.MainRADeg != 83.0 || cal.GuideRADeg != 83.05 {
		t.Fatalf("centres = %v/%v, want 83/83.05", cal.MainRADeg, cal.GuideRADeg)
	}
	if cal.ThetaM != 10.0 {
		t.Fatalf("ThetaM = %v, want 10", cal.ThetaM)
	}
	if cal.AngularOffsetDeg <= 0 {
		t.Fatalf("AngularOffsetDeg = %v, want > 0", cal.AngularOffsetDeg)
	}
}

func TestCalibrateFailedSolve(t *testing.T) {
	mainEP := rangeServer(t, solveHandler(83.0, -5.0, 10.0, true))
	guideEP := rangeServer(t, solveHandler(0, 0, 0, false))

	if _, err := Calibrate(context.Background(),
		nina.Instance{Endpoint: mainEP},
		nina.Instance{Endpoint: guideEP}); err == nil {
		t.Fatal("Calibrate with a failed guide solve succeeded, want error")
	}
}

func TestCalibrateOutOfRange(t *testing.T) {
	mainEP := rangeServer(t, solveHandler(83.0, -5.0, 10.0, true))
	guideEP := rangeServer(t, solveHandler(400.0, 0, 10.0, true))

	if _, err := Calibrate(context.Background(),
		nina.Instance{Endpoint: mainEP},
		nina.Instance{Endpoint: guideEP}); err == nil {
		t.Fatal("Calibrate with out-of-range guide coordinates succeeded, want error")
	}
}

// solveMountHandler serves both the capture/solve endpoint and the mount-info
// endpoint, so the pier side and mount geometry recorded by Calibrate are tested.
func solveMountHandler(ra, dec, pa float64, success bool, side, alignment string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/api/equipment/camera/capture":
			_, _ = w.Write([]byte(solveEnvelope(ra, dec, pa, success)))
		case "/v2/api/equipment/mount/info":
			b, _ := json.Marshal(map[string]any{"SideOfPier": side, "AlignmentMode": alignment})
			_, _ = w.Write([]byte(`{"Response":` + string(b) + `,"Error":"","StatusCode":200,"Success":true,"Type":"API"}`))
		default:
			http.NotFound(w, r)
		}
	}
}

func TestCalibrateRecordsMountInfo(t *testing.T) {
	mainEP := rangeServer(t, solveMountHandler(83.0, -5.0, 10.0, true, "pierWest", "GermanPolar"))
	guideEP := rangeServer(t, solveHandler(83.05, -5.05, 10.0, true))

	cal, err := Calibrate(context.Background(),
		nina.Instance{Endpoint: mainEP},
		nina.Instance{Endpoint: guideEP})
	if err != nil {
		t.Fatalf("Calibrate: %v", err)
	}
	if cal.SideOfPier != "pierWest" || cal.AlignmentMode != "GermanPolar" {
		t.Fatalf("side/alignment = %q/%q, want pierWest/GermanPolar", cal.SideOfPier, cal.AlignmentMode)
	}
}
