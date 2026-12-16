package nina

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

// portOf returns the port a test server is listening on.
func portOf(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestProbeFindsInstance(t *testing.T) {
	srv := httptest.NewServer(newFakeNINA("2.2.15.0", "cam", "CAM DISPLAY", "Profile", true))
	t.Cleanup(srv.Close)

	inst := probe(context.Background(), portOf(t, srv))
	if inst.Endpoint == "" {
		t.Fatal("expected instance found")
	}
	if inst.CameraName != "CAM DISPLAY" || !inst.Connected {
		t.Fatalf("camera identity = %q (connected %v), want CAM DISPLAY (true)", inst.CameraName, inst.Connected)
	}
	if inst.ProfileName != "Profile" {
		t.Fatalf("profile = %q, want Profile", inst.ProfileName)
	}
}

func TestProbeCameraNameOnlyWhenConnected(t *testing.T) {
	srv := httptest.NewServer(newFakeNINA("2.2.15.0", "cam", "CAM DISPLAY", "Profile", false))
	t.Cleanup(srv.Close)

	inst := probe(context.Background(), portOf(t, srv))
	if inst.CameraName != "" || inst.Connected {
		t.Fatalf("camera identity = %q (connected %v), want empty (false)", inst.CameraName, inst.Connected)
	}
	if inst.ProfileName != "Profile" {
		t.Fatalf("profile = %q, want Profile", inst.ProfileName)
	}
}

func TestProbeDisplayNameFallsBackToName(t *testing.T) {
	srv := httptest.NewServer(newFakeNINA("2.2.15.0", "driver-name", "", "Profile", true))
	t.Cleanup(srv.Close)

	inst := probe(context.Background(), portOf(t, srv))
	if inst.CameraName != "driver-name" {
		t.Fatalf("camera identity = %q, want driver-name (DisplayName→Name fallback)", inst.CameraName)
	}
}

func TestProbeRejectsNonNINA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	if inst := probe(context.Background(), portOf(t, srv)); inst.Endpoint != "" {
		t.Fatalf("expected no instance, got %+v", inst)
	}
}

func TestDiscoverOrdersByPort(t *testing.T) {
	a := loopbackNINA(t, newFakeNINA("2.2.15.0", "camA", "CAM A", "ProfileA", true))
	b := loopbackNINA(t, newFakeNINA("2.2.15.0", "camB", "CAM B", "ProfileB", true))

	instances := Discover(context.Background())
	var found []Instance
	for _, inst := range instances {
		if inst.Endpoint == a || inst.Endpoint == b {
			found = append(found, inst)
		}
	}
	if len(found) != 2 {
		t.Fatalf("expected both fake instances, found %d of 2", len(found))
	}
	if found[0].Endpoint != a || found[1].Endpoint != b {
		t.Fatalf("instances not ordered by port: got [%s, %s], want [%s, %s]",
			found[0].Endpoint, found[1].Endpoint, a, b)
	}
}
