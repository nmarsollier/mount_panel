package eaf

import (
	"github.com/nmarsollier/mount_panel/internal/database"
	"github.com/nmarsollier/mount_panel/internal/eafproto"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// FocuserView is the focuser subset shown in the UI. State is the
// firmware-authoritative motor operational state (ready/busy/disabled/error);
// the frontend must consume it directly rather than reconstructing readiness
// from the other flags. TempC is nil when the firmware reports no valid
// temperature (temp_valid=false), so the frontend can render a valid 0 °C and
// an absent reading differently; SensorFault is the DS18B20 persistent fault,
// independent of the motor state.
type FocuserView struct {
	CounterSteps int64    `json:"counter_steps"`
	CounterValid bool     `json:"counter_valid"`
	State        string   `json:"state"`
	IsMoving     bool     `json:"is_moving"`
	OpStatus     string   `json:"op_status"`
	DriverOK     bool     `json:"driver_ok"`
	Enabled      bool     `json:"enabled"`
	TempC        *float64 `json:"temp_c"`
	SensorFault  bool     `json:"sensor_fault"`
}

// Status is the focuser snapshot: connection state plus the focuser reading.
type Status struct {
	Detected bool        `json:"detected"`
	BootID   string      `json:"boot_id"`
	Power    bool        `json:"power"`
	Health   string      `json:"health"`
	Focuser  FocuserView `json:"focuser"`
}

// healthFor maps the firmware fault enumeration to the owner-approved
// Status.Health string (D2): none → "ok", recoverable (power) → "power",
// latched (driver fault) → "fault". The firmware establishes the latched-over-
// recoverable precedence; the gateway does not recalculate it.
func healthFor(fault uint8) string {
	switch fault {
	case eafproto.FaultNone:
		return "ok"
	case eafproto.FaultRecoverable:
		return "power"
	case eafproto.FaultLatched:
		return "fault"
	default:
		return "unknown"
	}
}

// Status builds the focuser snapshot from a single cached STATE snapshot (800 ms
// freshness). When the controller is not connected it returns a zero snapshot
// with Detected=false. The event is recorded after the snapshot is committed,
// outside the model locks.
func (e *EAF) Status() Status {
	st := Status{Detected: false, Health: "unknown"}

	s, err := e.state(uiFreshness)
	if err != nil {
		return st
	}

	st.Detected = true
	st.BootID = proto.BootIDHex(s.BootID)
	st.Power = s.Power
	st.Health = healthFor(s.Fault)

	var tempC *float64
	if s.TempValid {
		tempC = &s.TempC
	}
	st.Focuser = FocuserView{
		CounterSteps: s.CounterSteps,
		CounterValid: s.CounterValid,
		State:        s.State,
		IsMoving:     s.State == "busy",
		OpStatus:     s.OpStatus,
		DriverOK:     s.DriverOK,
		Enabled:      s.Enabled,
		TempC:        tempC,
		SensorFault:  s.SensorFault,
	}

	database.Record(database.Event{
		Type:    database.TypeSensorReading,
		Source:  database.SourceEAF,
		Subject: "status",
		Details: database.SensorEAF{
			Detected:     st.Detected,
			BootID:       st.BootID,
			Power:        st.Power,
			Health:       st.Health,
			CounterSteps: st.Focuser.CounterSteps,
			IsMoving:     st.Focuser.IsMoving,
			OpStatus:     st.Focuser.OpStatus,
			DriverOK:     st.Focuser.DriverOK,
			Enabled:      st.Focuser.Enabled,
			TempValid:    s.TempValid,
			TempC:        st.Focuser.TempC,
			SensorFault:  s.SensorFault,
		},
	})

	return st
}
