package nina

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetJSONSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeEnvelopeJSON(w, `"hello"`)
	}))
	t.Cleanup(srv.Close)

	var out string
	if err := getJSON(context.Background(), srv.URL, &out); err != nil {
		t.Fatalf("getJSON: %v", err)
	}
	if out != "hello" {
		t.Fatalf("out = %q, want hello", out)
	}
}

func TestGetJSONErrorEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Response":"","Error":"Unknown error","StatusCode":500,"Success":false,"Type":"API"}`))
	}))
	t.Cleanup(srv.Close)

	err := getJSON(context.Background(), srv.URL, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if apiErr.StatusCode != 500 || apiErr.Message != "Unknown error" {
		t.Fatalf("apiErr = %+v, want status 500 message %q", apiErr, "Unknown error")
	}
}

func TestGetJSONRejectsNonAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Response":"x","Error":"","StatusCode":200,"Success":true,"Type":"Socket"}`))
	}))
	t.Cleanup(srv.Close)

	if err := getJSON(context.Background(), srv.URL, nil); err == nil {
		t.Fatal("expected error for a non-API envelope type")
	}
}

func TestGetJSONInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`not json`))
	}))
	t.Cleanup(srv.Close)

	if err := getJSON(context.Background(), srv.URL, nil); err == nil {
		t.Fatal("expected error for an invalid JSON body")
	}
}

func TestGetJSONRefusesRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/", http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	if err := getJSON(context.Background(), srv.URL, nil); err == nil {
		t.Fatal("expected a redirect to be refused")
	}
}
