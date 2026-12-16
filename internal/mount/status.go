package mount

import (
	"fmt"
	"math"
	"time"

	"github.com/nmarsollier/mount_panel/internal/database"
)

// Capabilities is the read-only mechanical capability view exposed to the UI:
// the effective Fine/High velocity ceilings, the nominal angular resolutions and
// the symmetric acceleration. The firmware is the single mechanical authority;
// the gateway reports these values verbatim and never computes them.
type Capabilities struct {
	FineVelocityDps      float64 `json:"fine_velocity_dps"`
	HighVelocityDps      float64 `json:"high_velocity_dps"`
	FineResolutionArcsec float64 `json:"fine_resolution_arcsec"`
	HighResolutionArcsec float64 `json:"high_resolution_arcsec"`
	AccelDps2            float64 `json:"accel_dps2"`
}

// Status is a coherent snapshot of the mount formatted for the UI.
type Status struct {
	Name              string `json:"name"`
	Status            string `json:"status"`
	Tracking          string `json:"tracking"`
	Power             bool   `json:"power"`
	Ra                string `json:"ra"`
	Dec               string `json:"dec"`
	Lst               string `json:"lst"`
	PierSide          string `json:"pier_side"`
	Time              string `json:"time"`
	IsHome            bool   `json:"is_home"`
	PositionUncertain bool   `json:"position_uncertain"`
	OperationID       uint32 `json:"operation_id"`
	MoveAxisActive    bool   `json:"move_axis_active"`
	Motion            struct {
		SelectedPolicy string  `json:"selected_policy"`
		ActiveConfig   string  `json:"active_config"`
		RaLimitedDps   float64 `json:"ra_limited_dps"`
		DecLimitedDps  float64 `json:"dec_limited_dps"`
		RaExecDps      float64 `json:"ra_exec_dps"`
		DecExecDps     float64 `json:"dec_exec_dps"`
	} `json:"motion"`
	Capabilities Capabilities `json:"capabilities"`
	Settings     struct {
		Lat          float64 `json:"lat"`
		Lon          float64 `json:"lon"`
		Elevation    float64 `json:"elevation"`
		GuideRateRa  float64 `json:"guide_rate_ra"`  // × sidereal (UI-facing); persisted as deg/s
		GuideRateDec float64 `json:"guide_rate_dec"` // × sidereal (UI-facing); persisted as deg/s
	} `json:"settings"`
	Debug struct {
		RaAxisDeg  float64 `json:"ra_axis_deg"`
		DecAxisDeg float64 `json:"dec_axis_deg"`
		RaSpeed    float64 `json:"ra_speed"`
		DecSpeed   float64 `json:"dec_speed"`
		Guiding    bool    `json:"guiding"`
		Limits     struct {
			RaMin  float64 `json:"ra_min"`
			RaMax  float64 `json:"ra_max"`
			DecMin float64 `json:"dec_min"`
			DecMax float64 `json:"dec_max"`
		} `json:"limits"`
	} `json:"debug"`
}

// trackingModeName maps the ASCOM DriveRate to the tracking-mode vocabulary.
func trackingModeName(rate int) string {
	switch rate {
	case 1:
		return "lunar"
	case 2:
		return "solar"
	default:
		return "sidereal"
	}
}

// Status builds the UI snapshot from a single state/config read, the gateway-owned
// site/time and the host clock.
func (m *Mount) Status() Status {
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
	st.Settings.Lat = m.SiteLatitude()
	st.Settings.Lon = m.SiteLongitude()
	st.Settings.Elevation = m.SiteElevation()
	// Guide rates are persisted in deg/s but presented to the UI as a multiple of
	// the sidereal rate (0.5 = half sidereal), the conventional guide-speed unit.
	st.Settings.GuideRateRa = m.GuideRateRA() / siderealDps
	st.Settings.GuideRateDec = m.GuideRateDec() / siderealDps
	st.Time = m.UTCDate()

	// Effective capabilities are session-lifetime firmware observations, reported
	// verbatim whenever the mount is connected (read-only, never computed locally).
	if cap.caps != nil {
		st.Capabilities = Capabilities{
			FineVelocityDps:      cap.caps.Caps.FineVelocityDps,
			HighVelocityDps:      cap.caps.Caps.HighVelocityDps,
			FineResolutionArcsec: cap.caps.Caps.FineResolutionArcsec,
			HighResolutionArcsec: cap.caps.Caps.HighResolutionArcsec,
			AccelDps2:            cap.caps.Caps.AccelDps2,
		}
	}

	// LST is gateway-computed from the site + host clock. An unconfigured site shows
	// a placeholder, never a fabricated zero-longitude LST.
	if m.siteConfigured() {
		st.Lst = formatHours(lstHours(m.SiteLongitude(), m.unixSeconds()))
	}

	if cap.c == nil {
		return st
	}

	c := cap.c
	s, _ := m.readState(c, cap.stateCache, uiFreshness)
	cfg, _ := m.readConfig(c, cap.configCache, configFreshness)

	// A session replacement or a terminal transport closure between the two
	// acquisitions discards the aggregate (E280, E289).
	if !m.current(c) || sessionDead(c) {
		return st
	}

	if s != nil {
		st.Status = s.State
		st.Power = s.Power
		st.IsHome = s.AtHome
		st.PositionUncertain = s.PositionUncertain
		st.OperationID = s.OperationID
		st.MoveAxisActive = s.MoveAxisRaActive || s.MoveAxisDecActive
		st.Motion.SelectedPolicy = s.SelectedPolicy
		st.Motion.ActiveConfig = s.ActiveConfig
		st.Motion.RaLimitedDps = s.RaLimitedDps
		st.Motion.DecLimitedDps = s.DecLimitedDps
		st.Motion.RaExecDps = s.RaExecDps
		st.Motion.DecExecDps = s.DecExecDps
		if trackingState(s) {
			st.Tracking = trackingModeName(m.SelectedTrackingRate())
		}
		// One coherent site/time/geometry context for the reconstructed equatorial
		// position (E280). An unconfigured site leaves the astronomical fields as
		// their placeholder, never a fabricated zero-site reading.
		astro := m.captureAstro()
		if astro.conn == c && astro.siteSet {
			// LST is gateway-computed, independent of the mechanical reference.
			st.Lst = formatHours(lstHours(astro.site.lon, astro.site.unixSec))
			// RA/DEC are reconstructed from the mechanical axis; an uncertain
			// reference leaves them as their "--:--:--" placeholder (CP5-R02/R03).
			if cap.caps != nil && !s.PositionUncertain {
				eq := equatorial(cap.caps, astro.site, s, astro.sync)
				st.Ra = formatHours(eq.RaHours)
				st.Dec = formatDec(eq.DecDeg)
			}
		}
		switch sideOfPier(s, cap.meridianFlip) {
		case 1:
			st.PierSide = "West"
		case 0:
			st.PierSide = "East"
		}
		st.Debug.RaAxisDeg = s.RaDeg
		st.Debug.DecAxisDeg = s.DecDeg
		st.Debug.RaSpeed = s.RaVelocityDps
		st.Debug.DecSpeed = s.DecVelocityDps
		st.Debug.Guiding = s.PulseGuideRaActive || s.PulseGuideDecActive
		if cfg != nil {
			st.Debug.Limits.RaMin = cfg.RaMin
			st.Debug.Limits.RaMax = cfg.RaMax
			st.Debug.Limits.DecMin = cfg.DecMin
			st.Debug.Limits.DecMax = cfg.DecMax
		}
	}

	if s != nil {
		m.movementAppend(c, MovementSample{
			TsMs:   time.Now().UnixMilli(),
			Moving: slewingState(s),
		})

		database.Record(database.Event{
			Type:    database.TypeSensorReading,
			Source:  database.SourceMount,
			Subject: "status",
			Details: database.SensorMount{
				Status:            st.Status,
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
				RaSpeed:           st.Debug.RaSpeed,
				DecSpeed:          st.Debug.DecSpeed,
				Guiding:           st.Debug.Guiding,
				LimitsRaMin:       st.Debug.Limits.RaMin,
				LimitsRaMax:       st.Debug.Limits.RaMax,
				LimitsDecMin:      st.Debug.Limits.DecMin,
				LimitsDecMax:      st.Debug.Limits.DecMax,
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
