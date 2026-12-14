package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// schemaVersion is bumped whenever the schema changes shape. On Open, a file
// whose user_version differs is reconciled to the current schema:
//
//   - a **v3** database is migrated additively and non-destructively to v4 (the
//     EAF DS18B20 temperature columns are appended to event_sensor_eaf, and every
//     existing table and row is preserved);
//   - any other historical version is treated as obsolete: **all** event tables
//     are dropped and rebuilt from scratch (see eventTables below — this includes
//     the accessory `event_sensor_eaf/fan/amb` and the alpaca tables, not only the
//     mount tables). The log is an audit trail, not durable state worth migrating
//     across those reshapes.
//
// Version 3 reshaped the mount detail tables (event_mount_command,
// event_mount_response, event_sensor_mount) to the MOUNT v3 contract. Opening a
// v2 database at that version drops and rebuilds every table, so **all** audit
// history is lost — mount, accessory and alpaca alike. The accessory *schema* is
// unchanged (same columns), but the accessory *history* is not preserved.
//
// Version 4 adds the focuser DS18B20 temperature columns (temp_valid, temp_c,
// sensor_fault) to event_sensor_eaf. It is the first **additive** migration: a v3
// database keeps its history, and the new columns are NULL for the rows written
// before the migration. No destructive operation is performed on v3 databases.
//
// MOUNT v4 deliberately kept this version instead of bumping it: the v4 wire
// drops max_expected_dps, so that column is retained (never written) to preserve
// the audit history — see the column note in event_mount_command below.
//
// Version 5 adds the MOUNT v6 audit columns: the SELECT_CONFIG policy on
// event_mount_command and the six Fine/High STATE telemetry fields on
// event_mount_response. It is additive (ALTER TABLE ADD COLUMN) so a v4 database
// keeps its history; the new columns are NULL for rows written before the
// migration.
const schemaVersion = 5

// eventTables lists every table owned by this package, in an order that drops
// children before the parent (matters only if foreign keys are ever enforced).
var eventTables = []string{
	"event_sensor_amb",
	"event_sensor_fan",
	"event_sensor_eaf",
	"event_sensor_mount",
	"event_mount_response",
	"event_mount_command",
	"event_alpaca_response",
	"event_alpaca_command",
	"events",
}

// schema is the shared events table (header facts only) plus one typed detail
// table per event type. Each detail row maps to its parent one-to-(zero-or-one)
// through event_id; the typed columns hold the event data instead of JSON.
const schema = `
CREATE TABLE IF NOT EXISTS events (
    id             INTEGER PRIMARY KEY,
    ts             INTEGER NOT NULL,
    event_type     TEXT    NOT NULL,
    source         TEXT    NOT NULL,
    subject        TEXT,
    correlation_id TEXT
);
CREATE INDEX IF NOT EXISTS idx_events_ts_type ON events (ts, event_type);

CREATE TABLE IF NOT EXISTS event_alpaca_command (
    event_id INTEGER PRIMARY KEY REFERENCES events(id),
    method   TEXT NOT NULL,
    path     TEXT NOT NULL,
    query    TEXT
);

CREATE TABLE IF NOT EXISTS event_alpaca_response (
    event_id              INTEGER PRIMARY KEY REFERENCES events(id),
    status                INTEGER NOT NULL,
    error_number          INTEGER NOT NULL,
    error_message         TEXT,
    client_transaction_id INTEGER,
    server_transaction_id INTEGER,
    value                 TEXT
);

CREATE TABLE IF NOT EXISTS event_mount_command (
    event_id         INTEGER PRIMARY KEY REFERENCES events(id),
    family           TEXT    NOT NULL,
    msg_id           INTEGER NOT NULL,
    ra_min           REAL,
    ra_max           REAL,
    dec_min          REAL,
    dec_max          REAL,
    ra_deg           REAL,
    dec_deg          REAL,
    ra_velocity_dps  REAL,
    dec_velocity_dps REAL,
    -- max_expected_dps is retained in the table (never written) so the MOUNT v4
    -- migration does not bump schemaVersion and drop the audit history; the v4
    -- commands no longer carry it, so the INSERT omits it and the column stays NULL.
    max_expected_dps REAL,
    axis             INTEGER,
    velocity_dps     REAL,
    duration_ms      INTEGER,
    ra_auth_id       INTEGER,
    dec_auth_id      INTEGER,
    policy           INTEGER
);

CREATE TABLE IF NOT EXISTS event_mount_response (
    event_id              INTEGER PRIMARY KEY REFERENCES events(id),
    family                TEXT    NOT NULL,
    msg_id                INTEGER NOT NULL,
    ok                    INTEGER NOT NULL,
    error                 TEXT,
    boot_id               TEXT,
    proto                 INTEGER,
    device_type           TEXT,
    device_id             TEXT,
    name                  TEXT,
    firmware_version      TEXT,
    capabilities_json     TEXT,
    state                 TEXT,
    ra_deg                REAL,
    dec_deg               REAL,
    tracking_maintained   INTEGER,
    move_axis_ra_active   INTEGER,
    move_axis_dec_active  INTEGER,
    pulse_guide_ra_active INTEGER,
    pulse_guide_dec_active INTEGER,
    at_home               INTEGER,
    position_uncertain    INTEGER,
    power                 INTEGER,
    operation_id          INTEGER,
    positioning_completed INTEGER,
    termination_reason    TEXT,
    config_rev            INTEGER,
    ra_velocity_dps       REAL,
    dec_velocity_dps      REAL,
    selected_policy       TEXT,
    active_config         TEXT,
    ra_limited_dps        REAL,
    dec_limited_dps       REAL,
    ra_exec_dps           REAL,
    dec_exec_dps          REAL,
    ra_min                REAL,
    ra_max                REAL,
    dec_min               REAL,
    dec_max               REAL
);

CREATE TABLE IF NOT EXISTS event_sensor_mount (
    event_id           INTEGER PRIMARY KEY REFERENCES events(id),
    status             TEXT,
    power              INTEGER,
    ra                 TEXT,
    dec                TEXT,
    lst                TEXT,
    pier_side          TEXT,
    time               TEXT,
    is_home            INTEGER,
    settings_lat       REAL,
    settings_lon       REAL,
    settings_elevation INTEGER,
    ra_axis_deg        REAL,
    dec_axis_deg       REAL,
    ra_speed           REAL,
    dec_speed          REAL,
    guiding            INTEGER,
    limits_ra_min      REAL,
    limits_ra_max      REAL,
    limits_dec_min     REAL,
    limits_dec_max     REAL
);

CREATE TABLE IF NOT EXISTS event_sensor_eaf (
    event_id      INTEGER PRIMARY KEY REFERENCES events(id),
    detected      INTEGER,
    boot_id       TEXT,
    power         INTEGER,
    health        TEXT,
    counter_steps INTEGER,
    is_moving     INTEGER,
    op_status     TEXT,
    driver_ok     INTEGER,
    enabled       INTEGER,
    temp_valid    INTEGER,
    temp_c        REAL,
    sensor_fault  INTEGER
);

CREATE TABLE IF NOT EXISTS event_sensor_fan (
    event_id         INTEGER PRIMARY KEY REFERENCES events(id),
    detected         INTEGER,
    boot_id          TEXT,
    power            INTEGER,
    health           TEXT,
    fan_error        TEXT,
    fan_mode         TEXT,
    fan_power        INTEGER,
    fan_speed        INTEGER,
    fan_manual_speed INTEGER,
    fan_power_ok     INTEGER,
    fan_rpm          INTEGER,
    mirror_error     TEXT,
    mirror_c         REAL
);

CREATE TABLE IF NOT EXISTS event_sensor_amb (
    event_id         INTEGER PRIMARY KEY REFERENCES events(id),
    detected         INTEGER,
    boot_id          TEXT,
    health           TEXT,
    sensor_health    TEXT,
    env_error        TEXT,
    ambient_c        REAL,
    humidity_pct     REAL,
    dew_point_c      REAL,
    vib_error        TEXT,
    rms_total        REAL,
    accel_peak_total REAL,
    vel_rms_total    REAL,
    vel_peak_total   REAL,
    iso_zone         TEXT,
    ori_error        TEXT,
    pitch_deg        REAL,
    roll_deg         REAL,
    ax_g             REAL,
    ay_g             REAL,
    az_g             REAL
);
`

const insertEventSQL = `INSERT INTO events (ts, event_type, source, subject, correlation_id) VALUES (?, ?, ?, ?, ?)`

const insertAlpacaCommandSQL = `INSERT INTO event_alpaca_command (event_id, method, path, query) VALUES (?, ?, ?, ?)`

const insertAlpacaResponseSQL = `INSERT INTO event_alpaca_response (event_id, status, error_number, error_message, client_transaction_id, server_transaction_id, value) VALUES (?, ?, ?, ?, ?, ?, ?)`

const insertMountCommandSQL = `INSERT INTO event_mount_command (event_id, family, msg_id, ra_min, ra_max, dec_min, dec_max, ra_deg, dec_deg, ra_velocity_dps, dec_velocity_dps, axis, velocity_dps, duration_ms, ra_auth_id, dec_auth_id, policy) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const insertMountResponseSQL = `INSERT INTO event_mount_response (event_id, family, msg_id, ok, error, boot_id, proto, device_type, device_id, name, firmware_version, capabilities_json, state, ra_deg, dec_deg, tracking_maintained, move_axis_ra_active, move_axis_dec_active, pulse_guide_ra_active, pulse_guide_dec_active, at_home, position_uncertain, power, operation_id, positioning_completed, termination_reason, config_rev, ra_velocity_dps, dec_velocity_dps, selected_policy, active_config, ra_limited_dps, dec_limited_dps, ra_exec_dps, dec_exec_dps, ra_min, ra_max, dec_min, dec_max) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const insertSensorMountSQL = `INSERT INTO event_sensor_mount (event_id, status, power, ra, dec, lst, pier_side, time, is_home, settings_lat, settings_lon, settings_elevation, ra_axis_deg, dec_axis_deg, ra_speed, dec_speed, guiding, limits_ra_min, limits_ra_max, limits_dec_min, limits_dec_max) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const insertSensorEafSQL = `INSERT INTO event_sensor_eaf (event_id, detected, boot_id, power, health, counter_steps, is_moving, op_status, driver_ok, enabled, temp_valid, temp_c, sensor_fault) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const insertSensorFanSQL = `INSERT INTO event_sensor_fan (event_id, detected, boot_id, power, health, fan_error, fan_mode, fan_power, fan_speed, fan_manual_speed, fan_power_ok, fan_rpm, mirror_error, mirror_c) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const insertSensorAmbSQL = `INSERT INTO event_sensor_amb (event_id, detected, boot_id, health, sensor_health, env_error, ambient_c, humidity_pct, dew_point_c, vib_error, rms_total, accel_peak_total, vel_rms_total, vel_peak_total, iso_zone, ori_error, pitch_deg, roll_deg, ax_g, ay_g, az_g) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Open opens (or creates) the event database at path and applies the schema.
// The connection is configured for WAL journaling and a busy timeout so an
// external SQLite client can read the file while the app writes. A single
// connection is used: the writer is the only internal writer, and one
// connection keeps the pragmas coherent and avoids self-contention.
func Open(path string) (*sql.DB, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	for _, p := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA synchronous=NORMAL",
	} {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, err
		}
	}

	if err := applySchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// applySchema reconciles the on-disk schema with the current one. A v3 database
// is migrated additively (migrateV3toV4, then migrateV4toV5); a v4 database is
// migrated additively (migrateV4toV5); any other mismatching version is dropped
// and rebuilt from scratch before the current schema is applied. The user_version
// is only updated after the schema is successfully applied.
func applySchema(db *sql.DB) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}

	if version != schemaVersion {
		switch version {
		case 3:
			// Additive, non-destructive migrations in order.
			if err := migrateV3toV4(db); err != nil {
				return err
			}
			if err := migrateV4toV5(db); err != nil {
				return err
			}
		case 4:
			// Additive, non-destructive migration to v5 (MOUNT v6 audit columns).
			if err := migrateV4toV5(db); err != nil {
				return err
			}
		default:
			for _, table := range eventTables {
				if _, err := db.Exec("DROP TABLE IF EXISTS " + table); err != nil {
					return err
				}
			}
		}
	}

	if _, err := db.Exec(schema); err != nil {
		return err
	}
	_, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
	return err
}

// migrateV3toV4 appends the three DS18B20 temperature columns to
// event_sensor_eaf inside one transaction, preserving every existing table and
// row. The pre-existing rows keep NULL for the new columns (no temperature was
// recorded historically). The user_version is bumped within the same transaction
// so a second open never re-runs the migration; a failed statement rolls the
// whole migration back and leaves the database untouched at v3.
func migrateV3toV4(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		"ALTER TABLE event_sensor_eaf ADD COLUMN temp_valid INTEGER",
		"ALTER TABLE event_sensor_eaf ADD COLUMN temp_c REAL",
		"ALTER TABLE event_sensor_eaf ADD COLUMN sensor_fault INTEGER",
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("PRAGMA user_version = 4"); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateV4toV5 appends the MOUNT v6 audit columns — the SELECT_CONFIG policy on
// event_mount_command and the six Fine/High STATE telemetry fields on
// event_mount_response — inside one transaction, preserving every existing table
// and row. Pre-existing rows keep NULL for the new columns. The user_version is
// bumped within the same transaction; a failed statement rolls the whole
// migration back and leaves the database untouched at v4.
func migrateV4toV5(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		"ALTER TABLE event_mount_command ADD COLUMN policy INTEGER",
		"ALTER TABLE event_mount_response ADD COLUMN selected_policy TEXT",
		"ALTER TABLE event_mount_response ADD COLUMN active_config TEXT",
		"ALTER TABLE event_mount_response ADD COLUMN ra_limited_dps REAL",
		"ALTER TABLE event_mount_response ADD COLUMN dec_limited_dps REAL",
		"ALTER TABLE event_mount_response ADD COLUMN ra_exec_dps REAL",
		"ALTER TABLE event_mount_response ADD COLUMN dec_exec_dps REAL",
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}
