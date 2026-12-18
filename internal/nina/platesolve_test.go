package nina

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func fptr(v float64) *float64 { return &v }

func TestCaptureSolveURL(t *testing.T) {
	got, err := captureSolveURL("http://127.0.0.1:1888", -1)
	if err != nil {
		t.Fatalf("captureSolveURL: %v", err)
	}
	want := "http://127.0.0.1:1888/v2/api/equipment/camera/capture?solve=true&waitForResult=true&omitImage=true&save=false&duration=-1"
	if got != want {
		t.Fatalf("captureSolveURL = %q, want %q", got, want)
	}
}

func TestCaptureSolveURLRejectsEndpoint(t *testing.T) {
	if _, err := captureSolveURL("http://example.com:1888", -1); !errors.Is(err, errEndpoint) {
		t.Fatalf("err = %v, want errEndpoint", err)
	}
}

func TestCaptureSolveDecodesResult(t *testing.T) {
	endpoint := loopbackNINA(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/api/equipment/camera/capture" {
			http.NotFound(w, r)
			return
		}
		writeEnvelopeJSON(w, `{"Image":null,"PlateSolveResult":{`+
			`"Coordinates":{"RA":2.0,"RADegrees":30.0,"Dec":-5.0,"DECDegrees":-5.0,"Epoch":1},`+
			`"PositionAngle":45.0,"Pixscale":1.5,"Radius":0.5,"Flipped":false,"Success":true}}`)
	})

	res, err := CaptureSolve(context.Background(), endpoint, -1)
	if err != nil {
		t.Fatalf("CaptureSolve: %v", err)
	}
	ra, dec, pa, err := res.Solved()
	if err != nil {
		t.Fatalf("Solved: %v", err)
	}
	if ra != 30.0 || dec != -5.0 || pa != 45.0 {
		t.Fatalf("solved = %v/%v/%v, want 30/-5/45", ra, dec, pa)
	}
}

func TestCaptureSolveSurfacesEnvelopeError(t *testing.T) {
	endpoint := loopbackNINA(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Response":"","Error":"Unknown error","StatusCode":500,"Success":false,"Type":"API"}`))
	})

	_, err := CaptureSolve(context.Background(), endpoint, -1)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 500 {
		t.Fatalf("err = %v, want *Error with status 500", err)
	}
}

func TestSolvedRejectsFailedSolve(t *testing.T) {
	r := PlateSolveResult{
		Success:       false,
		Coordinates:   Coordinates{RADegrees: fptr(30), DECDegrees: fptr(-5)},
		PositionAngle: fptr(45),
	}
	if _, _, _, err := r.Solved(); err == nil {
		t.Fatal("Solved() on a failed solve succeeded, want error")
	}
}

func TestSolvedRejectsMissingCoordinates(t *testing.T) {
	r := PlateSolveResult{Success: true, PositionAngle: fptr(45)}
	if _, _, _, err := r.Solved(); err == nil {
		t.Fatal("Solved() with missing coordinates succeeded, want error")
	}
}

func TestSolvedRejectsMissingPositionAngle(t *testing.T) {
	r := PlateSolveResult{
		Success:     true,
		Coordinates: Coordinates{RADegrees: fptr(30), DECDegrees: fptr(-5)},
	}
	if _, _, _, err := r.Solved(); err == nil {
		t.Fatal("Solved() with missing position angle succeeded, want error")
	}
}

func TestSolvedAcceptsExplicitZeros(t *testing.T) {
	r := PlateSolveResult{
		Success:       true,
		Coordinates:   Coordinates{RADegrees: fptr(0), DECDegrees: fptr(0)},
		PositionAngle: fptr(0),
	}
	ra, dec, pa, err := r.Solved()
	if err != nil {
		t.Fatalf("Solved(): %v", err)
	}
	if ra != 0 || dec != 0 || pa != 0 {
		t.Fatalf("solved = %v/%v/%v, want 0/0/0", ra, dec, pa)
	}
}

func TestSolvedRejectsOutOfRange(t *testing.T) {
	r := PlateSolveResult{
		Success:       true,
		Coordinates:   Coordinates{RADegrees: fptr(360), DECDegrees: fptr(-5)},
		PositionAngle: fptr(45),
	}
	if _, _, _, err := r.Solved(); err == nil {
		t.Fatal("Solved() with out-of-range RA succeeded, want error")
	}
}
