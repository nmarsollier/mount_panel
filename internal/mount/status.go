package mount

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/nmarsollier/mount_panel/internal/events"
)

// Status is a coherent snapshot of the mount formatted for the UI, mirroring
// the firmware's GET /api/status shape.
type Status struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Tracking string `json:"tracking"`
	Power    bool   `json:"power"`
	Ra       string `json:"ra"`
	Dec      string `json:"dec"`
	Lst      string `json:"lst"`
	PierSide string `json:"pier_side"`
	Time     string `json:"time"`
	IsHome   bool   `json:"is_home"`
	Settings struct {
		Lat       float64 `json:"lat"`
		Lon       float64 `json:"lon"`
		Elevation int     `json:"elevation"`
	} `json:"settings"`
	Debug struct {
		RaAxisDeg  float64 `json:"ra_axis_deg"`
		DecAxisDeg float64 `json:"dec_axis_deg"`
		RaSteps    int64   `json:"ra_steps"`
		DecSteps   int64   `json:"dec_steps"`
		RaSpeed    float64 `json:"ra_speed"`
		DecSpeed   float64 `json:"dec_speed"`
		Guiding    bool    `json:"guiding"`
		Microsteps int     `json:"microsteps"`
		Limits     struct {
			RaMin  float64 `json:"ra_min"`
			RaMax  float64 `json:"ra_max"`
			DecMin float64 `json:"dec_min"`
			DecMax float64 `json:"dec_max"`
		} `json:"limits"`
		UptimeS uint64 `json:"uptime_s"`
	} `json:"debug"`
}

// Status builds the UI snapshot from a single state/config read and the host
// clock.
func (m *Mount) Status() Status {
	// Capture the session, its cache instances and its metadata together, so the
	// STATE, CONFIG_GET and the interpretation metadata all belong to one session
	// (E280, E287).
	cap := m.captureSession()

	st := Status{
		Status:   "disconnected",
		Tracking: "none",
		Power:    false,
		Ra:       "--:--:--",
		Dec:      "--:--:--",
		Lst:      "--:--:--",
		PierSide: "Unknown",
		Time:     "",
	}
	st.Name = cap.name

	if cap.c == nil {
		// No link: keep a host-clock LST so the header stays meaningful.
		st.Lst = formatHours(lstHours(0, float64(time.Now().UnixNano())/1e9))
		return st
	}

	c := cap.c
	s, sErr := m.readState(c, cap.stateCache, uiFreshness)
	cfg, _ := m.readConfig(c, cap.configCache, configFreshness)

	// A session replacement or a terminal transport closure between the two
	// acquisitions discards the aggregate (E280, E289): a closed client can remain
	// temporarily attached, so identity alone is insufficient.
	if !m.current(c) || sessionDead(c) {
		return st
	}

	if s != nil {
		st.Status = s.State
		st.Tracking = s.Tracking
		st.Power = s.Power
		st.Ra = formatHours(s.Ra)
		st.Dec = formatDec(s.Dec)
		st.IsHome = s.AtHome
		st.Lst = formatHours(s.Lst)
		switch sideOfPier(s, cap.meridianFlip) {
		case 1:
			st.PierSide = "West"
		case 0:
			st.PierSide = "East"
		}
		st.Debug.RaAxisDeg = s.RaAxisDeg
		st.Debug.DecAxisDeg = s.DecAxisDeg
		st.Debug.RaSteps = s.RaSteps
		st.Debug.DecSteps = s.DecSteps
		st.Debug.RaSpeed = s.RaSpeedDps
		st.Debug.DecSpeed = s.DecSpeedDps
		st.Debug.Guiding = s.Guiding
		st.Debug.Microsteps = int(s.Microsteps)
		st.Debug.Limits.RaMin = s.Limits.RaMin
		st.Debug.Limits.RaMax = s.Limits.RaMax
		st.Debug.Limits.DecMin = s.Limits.DecMin
		st.Debug.Limits.DecMax = s.Limits.DecMax
		st.Debug.UptimeS = s.UptimeMs / 1000
	} else if errors.Is(sErr, errNotConnected) {
		// A terminally-closed transport reads as no-link: keep a host-clock LST.
		st.Lst = formatHours(lstHours(0, float64(time.Now().UnixNano())/1e9))
	}

	if cfg != nil {
		st.Settings.Lat = cfg.Config.Lat
		st.Settings.Lon = cfg.Config.Lon
		st.Settings.Elevation = cfg.Config.Elevation
		st.Time = cfg.Utc
	}

	if s != nil {
		// "slewing" is the only reliable movement signal: the firmware reports a
		// nonzero ra/dec speed even while sidereal tracking, which would
		// otherwise mark tracking as movement.
		m.movementAppend(c, MovementSample{
			TsMs:   time.Now().UnixMilli(),
			Moving: slewingState(s),
		})

		events.Record(events.Event{
			Type:    events.TypeSensorReading,
			Source:  events.SourceMount,
			Subject: "status",
			Details: events.SensorMount{
				Status:            st.Status,
				Tracking:          st.Tracking,
				Power:             st.Power,
				Ra:                st.Ra,
				Dec:               st.Dec,
				Lst:               st.Lst,
				PierSide:          st.PierSide,
				Time:              st.Time,
				IsHome:            st.IsHome,
				SettingsLat:       st.Settings.Lat,
				SettingsLon:       st.Settings.Lon,
				SettingsElevation: st.Settings.Elevation,
				RaAxisDeg:         st.Debug.RaAxisDeg,
				DecAxisDeg:        st.Debug.DecAxisDeg,
				RaSteps:           st.Debug.RaSteps,
				DecSteps:          st.Debug.DecSteps,
				RaSpeed:           st.Debug.RaSpeed,
				DecSpeed:          st.Debug.DecSpeed,
				Guiding:           st.Debug.Guiding,
				Microsteps:        st.Debug.Microsteps,
				LimitsRaMin:       st.Debug.Limits.RaMin,
				LimitsRaMax:       st.Debug.Limits.RaMax,
				LimitsDecMin:      st.Debug.Limits.DecMin,
				LimitsDecMax:      st.Debug.Limits.DecMax,
				UptimeS:           st.Debug.UptimeS,
			},
		})
	}

	return st
}

// formatHours renders decimal hours as "HH:MM:SS.ss".
func formatHours(h float64) string {
	total := math.Abs(h)
	hh := int(total)
	rem := (total - float64(hh)) * 60
	mm := int(rem)
	ss := (rem - float64(mm)) * 60
	return fmt.Sprintf("%02d:%02d:%05.2f", hh, mm, ss)
}

// formatDec renders decimal degrees as "±DD:MM:SS.ss".
func formatDec(d float64) string {
	sign := "+"
	if d < 0 {
		sign = "-"
	}
	total := math.Abs(d)
	dd := int(total)
	rem := (total - float64(dd)) * 60
	mm := int(rem)
	ss := (rem - float64(mm)) * 60
	return fmt.Sprintf("%s%02d:%02d:%05.2f", sign, dd, mm, ss)
}
