package pec

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// ParseCSV parses a capture CSV export (mount.ExportPecSession) into its continuous
// intervals, grouped by the "interval" column and preserving row order. It validates
// the header and every field, returning an error on any malformed row. Each returned
// interval must be fitted independently — discontinuous intervals are never
// concatenated; the pier side and boot identity are validated by Fit.
func ParseCSV(r io.Reader) ([][]Observation, error) {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("capture CSV: no header")
	}
	col := make(map[string]int, len(rows[0]))
	for i, h := range rows[0] {
		col[h] = i
	}
	required := []string{"interval", "elapsed_ms", "phase_deg", "velocity_dps",
		"duration_ms", "pier_side", "boot_id", "tracking", "uncertain"}
	for _, name := range required {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("capture CSV: missing field %q", name)
		}
	}

	var intervals [][]Observation
	var cur []Observation
	var curID string
	first := true
	for r := 1; r < len(rows); r++ {
		row := rows[r]
		if id := row[col["interval"]]; first {
			curID, first = id, false
		} else if id != curID {
			intervals = append(intervals, cur)
			cur = nil
			curID = id
		}
		o, err := parseCSVObservation(row, col, r)
		if err != nil {
			return nil, err
		}
		cur = append(cur, o)
	}
	if len(cur) > 0 {
		intervals = append(intervals, cur)
	}
	return intervals, nil
}

// parseCSVObservation parses one row into an Observation, reporting the one-based row
// and the field on any malformed value.
func parseCSVObservation(row []string, col map[string]int, r int) (Observation, error) {
	o := Observation{}
	var err error
	if o.ElapsedMs, err = strconv.ParseInt(row[col["elapsed_ms"]], 10, 64); err != nil {
		return o, csvRowErr("elapsed_ms", r, err)
	}
	if o.PhaseDeg, err = strconv.ParseFloat(row[col["phase_deg"]], 64); err != nil {
		return o, csvRowErr("phase_deg", r, err)
	}
	if o.VelocityDps, err = strconv.ParseFloat(row[col["velocity_dps"]], 64); err != nil {
		return o, csvRowErr("velocity_dps", r, err)
	}
	var dur uint64
	if dur, err = strconv.ParseUint(row[col["duration_ms"]], 10, 32); err != nil {
		return o, csvRowErr("duration_ms", r, err)
	}
	o.DurationMs = uint32(dur)
	o.PierSide = row[col["pier_side"]]
	var boot uint64
	if boot, err = strconv.ParseUint(row[col["boot_id"]], 10, 32); err != nil {
		return o, csvRowErr("boot_id", r, err)
	}
	o.BootID = uint32(boot)
	if o.Tracking, err = strconv.ParseBool(row[col["tracking"]]); err != nil {
		return o, csvRowErr("tracking", r, err)
	}
	if o.Uncertain, err = strconv.ParseBool(row[col["uncertain"]]); err != nil {
		return o, csvRowErr("uncertain", r, err)
	}
	if i, ok := col["send_wall_clock_ms"]; ok {
		if o.SendWallClockMs, err = strconv.ParseInt(row[i], 10, 64); err != nil {
			return o, csvRowErr("send_wall_clock_ms", r, err)
		}
	}
	if i, ok := col["accept_wall_clock_ms"]; ok {
		if o.AcceptWallClockMs, err = strconv.ParseInt(row[i], 10, 64); err != nil {
			return o, csvRowErr("accept_wall_clock_ms", r, err)
		}
	}
	return o, nil
}

func csvRowErr(field string, row int, err error) error {
	return fmt.Errorf("capture CSV: row %d field %q: %v", row+1, field, err)
}
