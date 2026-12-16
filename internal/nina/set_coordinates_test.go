package nina

import (
	"context"
	"errors"
	"math"
	"net/http"
	"testing"
)

func TestValidateEndpoint(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:1888",
		"http://127.0.0.1:1895",
		"http://localhost:1889",
		"http://[::1]:1890",
	}
	for _, e := range valid {
		if err := validateEndpoint(e); err != nil {
			t.Errorf("validateEndpoint(%q) = %v, want nil", e, err)
		}
	}

	invalid := []string{
		"http://127.0.0.1:1887",     // below range
		"http://127.0.0.1:1896",     // above range
		"http://127.0.0.1:80",       // arbitrary port
		"http://192.168.1.5:1888",   // non-loopback host
		"https://127.0.0.1:1888",    // not http
		"http://127.0.0.1",          // no port
		"127.0.0.1:1888",            // no scheme
		"http://127.0.0.1:1888/p",   // path not allowed
		"http://127.0.0.1:1888?x=1", // query not allowed
		"http://u@127.0.0.1:1888",   // userinfo not allowed
	}
	for _, e := range invalid {
		if err := validateEndpoint(e); !errors.Is(err, errEndpoint) {
			t.Errorf("validateEndpoint(%q) = %v, want errEndpoint", e, err)
		}
	}
}

func TestFramingURL(t *testing.T) {
	got, err := framingURL("http://127.0.0.1:1888", 101.2871667, -16.71611)
	if err != nil {
		t.Fatalf("framingURL: %v", err)
	}
	want := "http://127.0.0.1:1888/v2/api/framing/set-coordinates?RAangle=101.2871667&DECangle=-16.71611&rotation=0"
	if got != want {
		t.Fatalf("framingURL = %q, want %q", got, want)
	}
}

func TestFramingURLRejectsEndpoint(t *testing.T) {
	if _, err := framingURL("http://example.com:1888", 10, 10); !errors.Is(err, errEndpoint) {
		t.Fatalf("err = %v, want errEndpoint", err)
	}
}

func TestFramingURLRejectsCoordinates(t *testing.T) {
	cases := []struct {
		ra, dec float64
		want    error
	}{
		{360, 0, errRA},
		{-1, 0, errRA},
		{math.NaN(), 0, errRA},
		{math.Inf(1), 0, errRA},
		{0, 91, errDEC},
		{0, -91, errDEC},
		{0, math.NaN(), errDEC},
	}
	for _, tc := range cases {
		if _, err := framingURL("http://127.0.0.1:1888", tc.ra, tc.dec); !errors.Is(err, tc.want) {
			t.Errorf("framingURL(ra=%v, dec=%v) err = %v, want %v", tc.ra, tc.dec, err, tc.want)
		}
	}
}

func TestSetCoordinates(t *testing.T) {
	var gotURL string
	endpoint := loopbackNINA(t, func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.RequestURI()
		writeEnvelopeJSON(w, `"Coordinates updated"`)
	})

	if err := SetCoordinates(context.Background(), endpoint, 101.2871667, -16.71611); err != nil {
		t.Fatalf("SetCoordinates: %v", err)
	}
	want := "/v2/api/framing/set-coordinates?RAangle=101.2871667&DECangle=-16.71611&rotation=0"
	if gotURL != want {
		t.Fatalf("request = %q, want %q", gotURL, want)
	}
}

func TestSetCoordinatesSurfacesEnvelopeError(t *testing.T) {
	endpoint := loopbackNINA(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Response":"","Error":"Unknown error","StatusCode":500,"Success":false,"Type":"API"}`))
	})

	err := SetCoordinates(context.Background(), endpoint, 10, 10)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 500 {
		t.Fatalf("err = %v, want *Error with status 500", err)
	}
}

func TestSetCoordinatesRejectsEndpoint(t *testing.T) {
	if err := SetCoordinates(context.Background(), "http://example.com:1888", 10, 10); !errors.Is(err, errEndpoint) {
		t.Fatalf("err = %v, want errEndpoint", err)
	}
}
