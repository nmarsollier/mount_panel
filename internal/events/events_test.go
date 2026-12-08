package events

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// TestRecordPersistsTypedDetails exercises the full path: Init, several Record
// calls with typed details, Close (flush) and a fresh Open that reads them back
// from the shared table and the typed detail tables.
func TestRecordPersistsTypedDetails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")

	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	Record(Event{
		Type:          TypeAlpacaCommand,
		Source:        SourceAlpaca,
		Subject:       "/api/v1/telescope/0/slewtocoordinatesasync",
		CorrelationID: "c1",
		Details: AlpacaCommand{
			Method: "PUT",
			Path:   "/api/v1/telescope/0/slewtocoordinatesasync",
		},
	})
	Record(Event{
		Type:          TypeAlpacaResponse,
		Source:        SourceAlpaca,
		Subject:       "/api/v1/telescope/0/slewtocoordinatesasync",
		CorrelationID: "c1",
		Details: AlpacaResponse{
			Status:      200,
			ErrorNumber: 0,
			Value:       json.RawMessage(`true`),
		},
	})
	Record(Event{
		Type:    TypeSensorReading,
		Source:  SourceMount,
		Subject: "status",
		Details: SensorMount{Status: "tracking", Ra: "12:34:56"},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var n int
	if err := db.QueryRow(`SELECT count(*) FROM events`).Scan(&n); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if n != 3 {
		t.Fatalf("want 3 events, got %d", n)
	}

	var method string
	if err := db.QueryRow(
		`SELECT method FROM event_alpaca_command WHERE event_id = 1`,
	).Scan(&method); err != nil {
		t.Fatalf("select command: %v", err)
	}
	if method != "PUT" {
		t.Fatalf("want method PUT, got %s", method)
	}

	var status int
	if err := db.QueryRow(
		`SELECT status FROM event_alpaca_response WHERE event_id = 2`,
	).Scan(&status); err != nil {
		t.Fatalf("select response: %v", err)
	}
	if status != 200 {
		t.Fatalf("want status 200, got %d", status)
	}

	var ra string
	if err := db.QueryRow(
		`SELECT ra FROM event_sensor_mount WHERE event_id = 3`,
	).Scan(&ra); err != nil {
		t.Fatalf("select sensor: %v", err)
	}
	if ra != "12:34:56" {
		t.Fatalf("want ra 12:34:56, got %s", ra)
	}
}

// TestRecordMountResponseTyped exercises the mount.response INSERT path, including
// the MOUNT v3 state columns (position_uncertain, operation_id,
// termination_reason), so a column/value mismatch surfaces as a test failure.
func TestRecordMountResponseTyped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	posUncertain := true
	opID := uint32(42)
	termination := "limit"
	Record(Event{
		Type:          TypeMountResponse,
		Source:        SourceMount,
		Subject:       "state",
		CorrelationID: "7",
		Details: MountResponse{
			Family:            "state",
			MsgID:             7,
			OK:                true,
			PositionUncertain: &posUncertain,
			OperationID:       &opID,
			TerminationReason: &termination,
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var pu, op int
	var term string
	if err := db.QueryRow(
		`SELECT position_uncertain, operation_id, termination_reason FROM event_mount_response WHERE event_id = 1`,
	).Scan(&pu, &op, &term); err != nil {
		t.Fatalf("select mount response: %v", err)
	}
	if pu != 1 || op != 42 || term != "limit" {
		t.Fatalf("bad mount response columns: position_uncertain=%d operation_id=%d termination_reason=%s", pu, op, term)
	}
}

// TestRecordSensorMountTyped exercises the event_sensor_mount INSERT path with the
// MOUNT v3 columns, so a column/value mismatch surfaces as a test failure.
func TestRecordSensorMountTyped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	Record(Event{
		Type:    TypeSensorReading,
		Source:  SourceMount,
		Subject: "status",
		Details: SensorMount{
			Status:      "tracking",
			Power:       true,
			RaAxisDeg:   12.5,
			DecAxisDeg:  -33.0,
			RaSpeed:     0.004,
			DecSpeed:    0.0,
			Guiding:     true,
			LimitsRaMin: -100,
			LimitsRaMax: 100,
			LimitsDecMin: -150,
			LimitsDecMax: 150,
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var status string
	var raAxis, decAxis, raSpeed float64
	var guiding int
	var raMin, raMax float64
	if err := db.QueryRow(
		`SELECT status, ra_axis_deg, dec_axis_deg, ra_speed, guiding, limits_ra_min, limits_ra_max FROM event_sensor_mount WHERE event_id = 1`,
	).Scan(&status, &raAxis, &decAxis, &raSpeed, &guiding, &raMin, &raMax); err != nil {
		t.Fatalf("select sensor: %v", err)
	}
	if status != "tracking" || raAxis != 12.5 || decAxis != -33.0 || raSpeed != 0.004 || guiding != 1 || raMin != -100 || raMax != 100 {
		t.Fatalf("bad sensor columns: status=%s ra_axis_deg=%v dec_axis_deg=%v ra_speed=%v guiding=%d limits=[%v,%v]", status, raAxis, decAxis, raSpeed, guiding, raMin, raMax)
	}
}
