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

// ── EAF DS18B20 temperature persistence + v3→v4 migration (MP15/MP16) ────────

// createV3DB writes a v3-shaped database: the shared events table plus the old
// event_sensor_eaf (without the temperature columns), the mount detail tables (in
// their pre-v5 shape), one historical row, and user_version=3.
func createV3DB(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open v3 db: %v", err)
	}
	defer db.Close()
	for _, s := range []string{
		`CREATE TABLE events (id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, event_type TEXT NOT NULL, source TEXT NOT NULL, subject TEXT, correlation_id TEXT)`,
		`CREATE TABLE event_sensor_eaf (event_id INTEGER PRIMARY KEY REFERENCES events(id), detected INTEGER, boot_id TEXT, power INTEGER, health TEXT, counter_steps INTEGER, is_moving INTEGER, op_status TEXT, driver_ok INTEGER, enabled INTEGER)`,
		`CREATE TABLE event_mount_command (event_id INTEGER PRIMARY KEY REFERENCES events(id), family TEXT NOT NULL, msg_id INTEGER NOT NULL, ra_min REAL, ra_max REAL, dec_min REAL, dec_max REAL, ra_deg REAL, dec_deg REAL, ra_velocity_dps REAL, dec_velocity_dps REAL, axis INTEGER, velocity_dps REAL, duration_ms INTEGER, ra_auth_id INTEGER, dec_auth_id INTEGER)`,
		`CREATE TABLE event_mount_response (event_id INTEGER PRIMARY KEY REFERENCES events(id), family TEXT NOT NULL, msg_id INTEGER NOT NULL, ok INTEGER NOT NULL, error TEXT, boot_id TEXT, proto INTEGER, device_type TEXT, device_id TEXT, name TEXT, firmware_version TEXT, capabilities_json TEXT, state TEXT, ra_deg REAL, dec_deg REAL, tracking_maintained INTEGER, move_axis_ra_active INTEGER, move_axis_dec_active INTEGER, pulse_guide_ra_active INTEGER, pulse_guide_dec_active INTEGER, at_home INTEGER, position_uncertain INTEGER, power INTEGER, operation_id INTEGER, positioning_completed INTEGER, termination_reason TEXT, config_rev INTEGER, ra_velocity_dps REAL, dec_velocity_dps REAL, ra_min REAL, ra_max REAL, dec_min REAL, dec_max REAL)`,
		`INSERT INTO events (id, ts, event_type, source, subject) VALUES (1, 1, 'sensor.reading', 'eaf', 'status')`,
		`INSERT INTO event_sensor_eaf (event_id, detected, boot_id, health, counter_steps) VALUES (1, 1, '00003039', 'ok', 100000)`,
		`PRAGMA user_version = 3`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("seed v3 db: %v", err)
		}
	}
}

func TestMigrateV3toV4PreservesHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	createV3DB(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open (migrate v3→v4): %v", err)
	}
	defer db.Close()

	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}

	// The historical row is preserved; the new columns are NULL.
	var counterSteps int64
	var tempValid, sensorFault sql.NullInt64
	var tempC sql.NullFloat64
	if err := db.QueryRow(
		`SELECT counter_steps, temp_valid, temp_c, sensor_fault FROM event_sensor_eaf WHERE event_id = 1`,
	).Scan(&counterSteps, &tempValid, &tempC, &sensorFault); err != nil {
		t.Fatalf("select migrated row: %v", err)
	}
	if counterSteps != 100000 {
		t.Fatalf("counter_steps = %d, want 100000 (history lost)", counterSteps)
	}
	if tempValid.Valid || tempC.Valid || sensorFault.Valid {
		t.Fatalf("new columns should be NULL historically: valid=%v temp=%v fault=%v",
			tempValid.Valid, tempC.Valid, sensorFault.Valid)
	}
}

func TestMigrateV3toV4SecondOpenNoRepeat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	createV3DB(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	db.Close()

	// A second open of the already-migrated database must not re-run the
	// migration (the ALTER columns already exist) and must succeed.
	db2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open (no re-migration): %v", err)
	}
	defer db2.Close()
}

func TestMigrateV3toV4RollbackOnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	createV3DB(t, path)

	// Simulate a partially-migrated database: temp_valid already exists, so the
	// first ALTER fails and the whole migration must roll back.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE event_sensor_eaf ADD COLUMN temp_valid INTEGER`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	if _, err := Open(path); err == nil {
		t.Fatal("Open should fail when the migration cannot complete")
	}

	// The failed migration must leave the database at v3 with no temp_c /
	// sensor_fault columns added.
	db2, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	var version int
	if err := db2.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 3 {
		t.Fatalf("user_version = %d, want 3 (rollback)", version)
	}
	var n int
	if err := db2.QueryRow(
		`SELECT count(*) FROM pragma_table_info('event_sensor_eaf') WHERE name = 'temp_c' OR name = 'sensor_fault'`,
	).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("rollback leaked columns: temp_c/sensor_fault present (%d)", n)
	}
}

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

// ── MOUNT v6 audit columns + v4→v5 migration (MA10 CP6.1) ───────────────────

// createV4DB writes a v4-shaped database: the shared events table plus the mount
// detail tables without the MOUNT v6 columns, one historical row, and
// user_version=4.
func createV4DB(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open v4 db: %v", err)
	}
	defer db.Close()
	for _, s := range []string{
		`CREATE TABLE events (id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, event_type TEXT NOT NULL, source TEXT NOT NULL, subject TEXT, correlation_id TEXT)`,
		`CREATE TABLE event_mount_command (event_id INTEGER PRIMARY KEY REFERENCES events(id), family TEXT NOT NULL, msg_id INTEGER NOT NULL, ra_min REAL, ra_max REAL, dec_min REAL, dec_max REAL, ra_deg REAL, dec_deg REAL, ra_velocity_dps REAL, dec_velocity_dps REAL, axis INTEGER, velocity_dps REAL, duration_ms INTEGER, ra_auth_id INTEGER, dec_auth_id INTEGER)`,
		`CREATE TABLE event_mount_response (event_id INTEGER PRIMARY KEY REFERENCES events(id), family TEXT NOT NULL, msg_id INTEGER NOT NULL, ok INTEGER NOT NULL, error TEXT, boot_id TEXT, proto INTEGER, device_type TEXT, device_id TEXT, name TEXT, firmware_version TEXT, capabilities_json TEXT, state TEXT, ra_deg REAL, dec_deg REAL, tracking_maintained INTEGER, move_axis_ra_active INTEGER, move_axis_dec_active INTEGER, pulse_guide_ra_active INTEGER, pulse_guide_dec_active INTEGER, at_home INTEGER, position_uncertain INTEGER, power INTEGER, operation_id INTEGER, positioning_completed INTEGER, termination_reason TEXT, config_rev INTEGER, ra_velocity_dps REAL, dec_velocity_dps REAL, ra_min REAL, ra_max REAL, dec_min REAL, dec_max REAL)`,
		`INSERT INTO events (id, ts, event_type, source, subject) VALUES (1, 1, 'mount.response', 'mount', 'state')`,
		`INSERT INTO event_mount_response (event_id, family, msg_id, ok, state) VALUES (1, 'state', 7, 1, 'ready')`,
		`PRAGMA user_version = 4`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("seed v4 db: %v", err)
		}
	}
}

func TestMigrateV4toV5PreservesHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	createV4DB(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open (migrate v4→v5): %v", err)
	}
	defer db.Close()

	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}

	// The historical row is preserved; the new columns are NULL.
	var state string
	var selectedPolicy, activeConfig sql.NullString
	var raLimited, raExec sql.NullFloat64
	if err := db.QueryRow(
		`SELECT state, selected_policy, active_config, ra_limited_dps, ra_exec_dps FROM event_mount_response WHERE event_id = 1`,
	).Scan(&state, &selectedPolicy, &activeConfig, &raLimited, &raExec); err != nil {
		t.Fatalf("select migrated row: %v", err)
	}
	if state != "ready" {
		t.Fatalf("state = %q, want ready (history lost)", state)
	}
	if selectedPolicy.Valid || activeConfig.Valid || raLimited.Valid || raExec.Valid {
		t.Fatalf("new columns should be NULL historically: policy=%v config=%v limited=%v exec=%v",
			selectedPolicy.Valid, activeConfig.Valid, raLimited.Valid, raExec.Valid)
	}
}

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
