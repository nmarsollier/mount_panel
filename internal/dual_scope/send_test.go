package dual_scope

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/nmarsollier/mount_panel/internal/nina"
)

func writeEnv(w http.ResponseWriter, raw string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"Response":` + raw + `,"Error":"","StatusCode":200,"Success":true,"Type":"API"}`))
}

// ninaFake emulates the Advanced API V2 endpoints Discover needs (version, camera,
// profile) plus the framing set-coordinates endpoint, recording the sent query.
func ninaFake(profileID, profileName, cameraName string, sent *[]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/api/version":
			writeEnv(w, `"2.2.15.0"`)
		case "/v2/api/equipment/camera/info":
			b, _ := json.Marshal(map[string]any{"Connected": true, "Name": cameraName, "DisplayName": cameraName})
			writeEnv(w, string(b))
		case "/v2/api/profile/show":
			b, _ := json.Marshal(map[string]any{"Name": profileName, "Id": profileID})
			writeEnv(w, string(b))
		case "/v2/api/framing/set-coordinates":
			*sent = append(*sent, r.URL.RawQuery)
			writeEnv(w, `"Coordinates updated"`)
		default:
			http.NotFound(w, r)
		}
	}
}

func TestIdentityMatches(t *testing.T) {
	cases := []struct {
		name   string
		stored Instrument
		inst   nina.Instance
		want   bool
	}{
		{"profile id + camera match", Instrument{ProfileID: "a", CameraName: "C1"}, nina.Instance{ProfileID: "a", CameraName: "C1"}, true},
		{"profile id match but camera differs", Instrument{ProfileID: "a", CameraName: "C1"}, nina.Instance{ProfileID: "a", CameraName: "C2"}, false},
		{"profile id mismatch", Instrument{ProfileID: "a", CameraName: "C1"}, nina.Instance{ProfileID: "b", CameraName: "C1"}, false},
		{"stored id but discovered empty", Instrument{ProfileID: "a"}, nina.Instance{}, false},
		{"name+camera fallback match", Instrument{ProfileName: "P", CameraName: "C"}, nina.Instance{ProfileName: "P", CameraName: "C"}, true},
		{"name+camera fallback camera differs", Instrument{ProfileName: "P", CameraName: "C"}, nina.Instance{ProfileName: "P", CameraName: "D"}, false},
		{"stored empty is never a match", Instrument{}, nina.Instance{ProfileID: "a", ProfileName: "P", CameraName: "C"}, false},
	}
	for _, tc := range cases {
		if got := identityMatches(tc.stored, tc.inst); got != tc.want {
			t.Errorf("%s: identityMatches = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSendAdjustedVerifiesIdentity(t *testing.T) {
	var sent []string
	endpoint := rangeServer(t, ninaFake("pid-guide", "Guide Profile", "GuideCam", &sent))

	cal := sampleCalibration() // Guide identity = pid-guide / Guide Profile / GuideCam
	if err := SendAdjusted(context.Background(), cal, endpoint, 30, 0, false); err != nil {
		t.Fatalf("SendAdjusted: %v", err)
	}
	if len(sent) != 1 {
		t.Fatalf("set-coordinates called %d times, want 1", len(sent))
	}
}

func TestSendAdjustedRejectsIdentityMismatch(t *testing.T) {
	var sent []string
	endpoint := rangeServer(t, ninaFake("pid-guide", "Guide Profile", "GuideCam", &sent))

	cal := sampleCalibration()
	cal.Guide = Instrument{ProfileID: "pid-other", ProfileName: "Guide Profile", CameraName: "GuideCam"}
	if err := SendAdjusted(context.Background(), cal, endpoint, 30, 0, false); err == nil {
		t.Fatal("SendAdjusted with an identity mismatch succeeded, want error")
	}
	if len(sent) != 0 {
		t.Fatalf("set-coordinates called %d times on a mismatch, want 0", len(sent))
	}
}

func TestSendAdjustedRejectsDifferentCamera(t *testing.T) {
	var sent []string
	endpoint := rangeServer(t, ninaFake("pid-guide", "Guide Profile", "GuideCam", &sent))

	cal := sampleCalibration()
	cal.Guide = Instrument{ProfileID: "pid-guide", ProfileName: "Guide Profile", CameraName: "OtherCam"}
	if err := SendAdjusted(context.Background(), cal, endpoint, 30, 0, false); err == nil {
		t.Fatal("SendAdjusted with a different camera succeeded, want error")
	}
	if len(sent) != 0 {
		t.Fatalf("set-coordinates called %d times on a camera mismatch, want 0", len(sent))
	}
}
