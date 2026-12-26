package database

import (
	"database/sql"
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
// the MOUNT v4 state columns (position_uncertain, operation_id,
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
// MOUNT v4 columns, so a column/value mismatch surfaces as a test failure.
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
			Status:       "tracking",
			Power:        true,
			RaAxisDeg:    12.5,
			DecAxisDeg:   -33.0,
			RaSpeed:      0.004,
			DecSpeed:     0.0,
			Guiding:      true,
			LimitsRaMin:  -100,
			LimitsRaMax:  100,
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

// ── EAF DS18B20 temperature persistence (MP15/MP16) ────────

// TestRecordSensorEAFTemperature exercises the full path (Record → Close →
// Open) for the EAF temperature columns: valid, valid zero, NULL and fault.
func TestRecordSensorEAFTemperature(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	validTemp := 20.50
	Record(Event{
		Type:    TypeSensorReading,
		Source:  SourceEAF,
		Subject: "status",
		Details: SensorEAF{
			Detected:     true,
			Health:       "ok",
			CounterSteps: 100000,
			TempValid:    true,
			TempC:        &validTemp,
			SensorFault:  false,
		},
	})

	zeroTemp := 0.0
	Record(Event{
		Type:    TypeSensorReading,
		Source:  SourceEAF,
		Subject: "status",
		Details: SensorEAF{
			Detected:    true,
			Health:      "ok",
			TempValid:   true,
			TempC:       &zeroTemp,
			SensorFault: false,
		},
	})

	Record(Event{
		Type:    TypeSensorReading,
		Source:  SourceEAF,
		Subject: "status",
		Details: SensorEAF{
			Detected:    true,
			Health:      "ok",
			TempValid:   false, // no valid temperature → TempC nil
			SensorFault: true,  // persistent fault, persisted independently
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var valid, zero sql.NullFloat64
	var validFault, zeroFault sql.NullInt64
	if err := db.QueryRow(
		`SELECT temp_c, sensor_fault FROM event_sensor_eaf WHERE event_id = 1`,
	).Scan(&valid, &validFault); err != nil {
		t.Fatalf("select valid: %v", err)
	}
	if !valid.Valid || valid.Float64 != 20.50 || validFault.Int64 != 0 {
		t.Fatalf("valid temp = %v fault=%v, want 20.50 / 0", valid, validFault)
	}

	if err := db.QueryRow(
		`SELECT temp_c, sensor_fault FROM event_sensor_eaf WHERE event_id = 2`,
	).Scan(&zero, &zeroFault); err != nil {
		t.Fatalf("select zero: %v", err)
	}
	if !zero.Valid || zero.Float64 != 0 || zeroFault.Int64 != 0 {
		t.Fatalf("zero temp = %v fault=%v, want 0 / 0 (valid zero preserved)", zero, zeroFault)
	}

	var absent sql.NullFloat64
	var absentValid, absentFault sql.NullInt64
	if err := db.QueryRow(
		`SELECT temp_valid, temp_c, sensor_fault FROM event_sensor_eaf WHERE event_id = 3`,
	).Scan(&absentValid, &absent, &absentFault); err != nil {
		t.Fatalf("select absent: %v", err)
	}
	if absent.Valid {
		t.Fatalf("invalid temp persisted as %v, want NULL", absent.Float64)
	}
	if absentValid.Int64 != 0 || absentFault.Int64 != 1 {
		t.Fatalf("valid=%v fault=%v, want valid=0 fault=1", absentValid.Int64, absentFault.Int64)
	}
}

// ── MOUNT v6/v7 audit columns ───────────────────

// TestRecordMountResponseV6Fields exercises the mount.response INSERT path for the
// MOUNT v6 STATE columns (selected policy, active configuration, limited/executed
// velocities), so a column/value mismatch surfaces as a test failure.
func TestRecordMountResponseV6Fields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	policy := "high"
	config := "fine"
	limited := 0.004
	executed := 0.0035
	Record(Event{
		Type:          TypeMountResponse,
		Source:        SourceMount,
		Subject:       "state",
		CorrelationID: "7",
		Details: MountResponse{
			Family:         "state",
			MsgID:          7,
			OK:             true,
			SelectedPolicy: &policy,
			ActiveConfig:   &config,
			RaLimitedDps:   &limited,
			RaExecDps:      &executed,
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var sp, ac string
	var rl, re float64
	if err := db.QueryRow(
		`SELECT selected_policy, active_config, ra_limited_dps, ra_exec_dps FROM event_mount_response WHERE event_id = 1`,
	).Scan(&sp, &ac, &rl, &re); err != nil {
		t.Fatalf("select mount response: %v", err)
	}
	if sp != "high" || ac != "fine" || rl != 0.004 || re != 0.0035 {
		t.Fatalf("bad v6 columns: policy=%s config=%s limited=%v exec=%v", sp, ac, rl, re)
	}
}

// TestRebuildsObsoleteSchema verifies a database from a previous schema revision
// is dropped and rebuilt (history discarded) rather than additively migrated: a
// v5-shaped database with one historical row, once opened, is at the current
// version with no historical row and the new PEC columns present.
func TestRebuildsObsoleteSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE events (id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, event_type TEXT NOT NULL, source TEXT NOT NULL, subject TEXT, correlation_id TEXT)`,
		`CREATE TABLE event_mount_response (event_id INTEGER PRIMARY KEY REFERENCES events(id), family TEXT NOT NULL, msg_id INTEGER NOT NULL, ok INTEGER NOT NULL, error TEXT)`,
		`INSERT INTO events (id, ts, event_type, source, subject) VALUES (1, 1, 'mount.response', 'mount', 'state')`,
		`INSERT INTO event_mount_response (event_id, family, msg_id, ok) VALUES (1, 'state', 7, 1)`,
		`PRAGMA user_version = 5`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("seed v5 db: %v", err)
		}
	}
	db.Close()

	opened, err := Open(path)
	if err != nil {
		t.Fatalf("Open (rebuild): %v", err)
	}
	defer opened.Close()

	var version int
	if err := opened.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}

	// History is discarded: the historical row is gone.
	var n int
	if err := opened.QueryRow(`SELECT count(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("events = %d, want 0 (history discarded)", n)
	}

	// The new PEC columns exist.
	var cols int
	if err := opened.QueryRow(
		`SELECT count(*) FROM pragma_table_info('event_mount_response') WHERE name IN ('pec_active', 'pec_velocity_dps')`,
	).Scan(&cols); err != nil {
		t.Fatal(err)
	}
	if cols != 2 {
		t.Fatalf("pec columns present = %d, want 2", cols)
	}
}

// TestRecordMountResponseV7Fields exercises the mount.response INSERT path for the
// MOUNT v7 STATE columns (pec_active, pec_velocity_dps), so a column/value mismatch
// surfaces as a test failure.
func TestRecordMountResponseV7Fields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	pecActive := true
	pecVel := 0.001
	Record(Event{
		Type:          TypeMountResponse,
		Source:        SourceMount,
		Subject:       "state",
		CorrelationID: "7",
		Details: MountResponse{
			Family:         "state",
			MsgID:          7,
			OK:             true,
			PecActive:      &pecActive,
			PecVelocityDps: &pecVel,
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var pa int
	var pv float64
	if err := db.QueryRow(
		`SELECT pec_active, pec_velocity_dps FROM event_mount_response WHERE event_id = 1`,
	).Scan(&pa, &pv); err != nil {
		t.Fatalf("select mount response: %v", err)
	}
	if pa != 1 || pv != 0.001 {
		t.Fatalf("bad v7 columns: pec_active=%d pec_velocity_dps=%v", pa, pv)
	}
}

// TestRecordMountCommandPec exercises the mount.command INSERT path for the
// PEC_CONFIG model columns (gain, count, serialized model) and the PEC_ENABLE
// toggle, so a column/value mismatch surfaces as a test failure.
func TestRecordMountCommandPec(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	gain := 0.5
	count := uint32(1)
	model := json.RawMessage(`[{"amplitude_arcsec":63,"period_deg":3.58,"phase_rad":0}]`)
	Record(Event{
		Type:          TypeMountCommand,
		Source:        SourceMount,
		Subject:       "config",
		CorrelationID: "7",
		Details: MountCommand{
			Family:   "config",
			MsgID:    7,
			PecGain:  &gain,
			PecCount: &count,
			PecModel: model,
		},
	})

	enable := true
	Record(Event{
		Type:          TypeMountCommand,
		Source:        SourceMount,
		Subject:       "control",
		CorrelationID: "8",
		Details: MountCommand{
			Family:    "control",
			MsgID:     8,
			PecEnable: &enable,
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var g float64
	var c int
	var m string
	if err := db.QueryRow(
		`SELECT pec_gain, pec_count, pec_model FROM event_mount_command WHERE event_id = 1`,
	).Scan(&g, &c, &m); err != nil {
		t.Fatalf("select pec_config: %v", err)
	}
	if g != 0.5 || c != 1 || m != `[{"amplitude_arcsec":63,"period_deg":3.58,"phase_rad":0}]` {
		t.Fatalf("bad pec_config columns: gain=%v count=%d model=%s", g, c, m)
	}

	var en int
	if err := db.QueryRow(
		`SELECT pec_enable FROM event_mount_command WHERE event_id = 2`,
	).Scan(&en); err != nil {
		t.Fatalf("select pec_enable: %v", err)
	}
	if en != 1 {
		t.Fatalf("pec_enable = %d, want 1", en)
	}
}

// TestMountResponsePecAuditDistinguishesNullFalseZero verifies the pointer audit
// fields distinguish "absent" (NULL) from "present false" (0) and "present zero"
// (0.0): a STATE that does not carry the PEC fields persists NULL, while a
// disabled PEC persists concrete 0 values.
func TestMountResponsePecAuditDistinguishesNullFalseZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Absent PEC fields (nil) → NULL.
	Record(Event{
		Type:          TypeMountResponse,
		Source:        SourceMount,
		Subject:       "state",
		CorrelationID: "1",
		Details:       MountResponse{Family: "state", MsgID: 1, OK: true},
	})

	// Present disabled PEC: pec_active=false, pec_velocity_dps=0.0.
	pecOff := false
	zero := 0.0
	Record(Event{
		Type:          TypeMountResponse,
		Source:        SourceMount,
		Subject:       "state",
		CorrelationID: "2",
		Details: MountResponse{
			Family:         "state",
			MsgID:          2,
			OK:             true,
			PecActive:      &pecOff,
			PecVelocityDps: &zero,
		},
	})

	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var active1, active2 sql.NullInt64
	var vel1, vel2 sql.NullFloat64
	if err := db.QueryRow(
		`SELECT pec_active, pec_velocity_dps FROM event_mount_response WHERE event_id = 1`,
	).Scan(&active1, &vel1); err != nil {
		t.Fatalf("select null row: %v", err)
	}
	if active1.Valid || vel1.Valid {
		t.Fatalf("absent PEC fields should be NULL: active=%v vel=%v", active1, vel1)
	}
	if err := db.QueryRow(
		`SELECT pec_active, pec_velocity_dps FROM event_mount_response WHERE event_id = 2`,
	).Scan(&active2, &vel2); err != nil {
		t.Fatalf("select zero row: %v", err)
	}
	if !active2.Valid || active2.Int64 != 0 || !vel2.Valid || vel2.Float64 != 0 {
		t.Fatalf("disabled PEC should be present 0: active=%v vel=%v", active2, vel2)
	}
}

// TestReopenCurrentSchemaPreservesEvents verifies reopening a database already at
// the current schema version does not rebuild: its events survive the reopen.
func TestReopenCurrentSchemaPreservesEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}
	Record(Event{
		Type:          TypeMountResponse,
		Source:        SourceMount,
		Subject:       "state",
		CorrelationID: "1",
		Details:       MountResponse{Family: "state", MsgID: 1, OK: true},
	})
	Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var n int
	if err := db.QueryRow(`SELECT count(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("events = %d, want 1 (preserved across reopen)", n)
	}
}
