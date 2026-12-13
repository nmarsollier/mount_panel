package fan

import (
	"github.com/nmarsollier/mount_panel/internal/database"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// FanView is the fan subset shown in the UI.
type FanView struct {
	Error       *string `json:"error"`
	Mode        string  `json:"mode"`
	Power       bool    `json:"power"`
	Speed       int     `json:"speed"`
	ManualSpeed int     `json:"manual_speed"`
	PowerOK     bool    `json:"power_ok"`
	RPM         *int    `json:"rpm"`
}

// MirrorView is the mirror-temperature subset shown in the UI. A nil field
// means the sensor has no valid reading; the frontend renders it as "—".
type MirrorView struct {
	Error   *string  `json:"error"`
	MirrorC *float64 `json:"mirror_c"`
}

// Status is the fan snapshot: connection state plus the fan and mirror readings.
type Status struct {
	Detected bool       `json:"detected"`
	BootID   string     `json:"boot_id"`
	Power    bool       `json:"power"`
	Health   string     `json:"health"`
	Fan      FanView    `json:"fan"`
	Mirror   MirrorView `json:"mirror"`
}

// Status builds the fan snapshot from a single STATE read. The owner-approved
// AUD03 compatibility policy applies: Status.Power and FanView.PowerOK are
// legacy compatibility placeholders (always false), Status.Health is the
// reconstructed "ok" constant, and FanView.Power is the actual relay state. The
// mirror temperature is reported only when mirror_valid, never as a fabricated
// zero.
func (f *Fan) Status() Status {
	st := Status{Detected: false, Health: "unknown"}

	s, err := f.fetchState()
	if err != nil {
		return st
	}

	st.Detected = true
	st.BootID = proto.BootIDHex(s.BootID)
	st.Power = false // AUD03: historical compatibility placeholder
	st.Health = "ok" // AUD03: reconstructed constant

	rpm := int(s.RPM)
	st.Fan = FanView{
		Error:       nil,
		Mode:        s.Mode,
		Power:       s.Power, // actual relay state
		Speed:       int(s.Speed),
		ManualSpeed: int(s.ManualSpeed),
		PowerOK:     false, // AUD03: historical compatibility placeholder
		RPM:         &rpm,
	}

	var mirrorC *float64
	if s.MirrorValid {
		mirrorC = &s.MirrorC
	}
	st.Mirror = MirrorView{Error: nil, MirrorC: mirrorC}

	if st.Detected {
		database.Record(database.Event{
			Type:    database.TypeSensorReading,
			Source:  database.SourceFan,
			Subject: "status",
			Details: database.SensorFan{
				Detected:       st.Detected,
				BootID:         st.BootID,
				Power:          st.Power,
				Health:         st.Health,
				FanError:       st.Fan.Error,
				FanMode:        st.Fan.Mode,
				FanPower:       st.Fan.Power,
				FanSpeed:       st.Fan.Speed,
				FanManualSpeed: st.Fan.ManualSpeed,
				FanPowerOK:     st.Fan.PowerOK,
				FanRPM:         st.Fan.RPM,
				MirrorError:    st.Mirror.Error,
				MirrorC:        st.Mirror.MirrorC,
			},
		})
	}

	return st
}
