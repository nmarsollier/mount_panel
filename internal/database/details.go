package database

import "encoding/json"

// This file defines the typed detail payloads, one per event type (and one per
// sensor source). Each maps to the columns of the matching detail table: the
// writer turns a detail into the ordered values of that table's INSERT. A
// pointer field means "this family did not carry it", and is written as NULL.

// AlpacaCommand is the detail of an alpaca.command event: the HTTP request the
// client sent, split into typed columns.
type AlpacaCommand struct {
	Method string
	Path   string
	Query  string
}

// AlpacaResponse is the detail of an alpaca.response event: the Alpaca Response
// envelope as columns. Value keeps the endpoint-specific result as raw JSON; it
// is the only non-scalar column of this table.
type AlpacaResponse struct {
	Status              int
	ErrorNumber         int
	ErrorMessage        string
	ClientTransactionID uint32
	ServerTransactionID uint32
	Value               json.RawMessage
}

// MountCommand is the detail of a mount.command event: the request envelope
// (family + message id) plus the union of the MOUNT v4 command arguments. A
// pointer field is nil when the command did not carry it.
type MountCommand struct {
	Family string
	MsgID  uint32
	// config (CONFIG_LIMITS)
	RaMin  *float64
	RaMax  *float64
	DecMin *float64
	DecMax *float64
	// config (SELECT_CONFIG)
	Policy *uint32
	// config (PEC_CONFIG)
	PecGain  *float64
	PecCount *uint32
	PecModel json.RawMessage
	// control (PEC_ENABLE)
	PecEnable *bool
	// destination (SLEW_TO / SLEW_AND_TRACK)
	RaDeg  *float64
	DecDeg *float64
	// tracking (TRACKING / SLEW_AND_TRACK)
	RaVelocityDps  *float64
	DecVelocityDps *float64
	// single-axis (MOVE_AXIS / PULSE_GUIDE)
	Axis        *uint32
	VelocityDps *float64
	DurationMs  *uint32
	// renewal (MOVE_AXIS_RENEW)
	RaAuthID  *uint32
	DecAuthID *uint32
}

// MountResponse is the detail of a mount.response event: the response envelope
// (family, message id, ok, error) plus the union of the MOUNT v4 response fields.
// A pointer field is nil for responses that do not carry it.
type MountResponse struct {
	Family string
	MsgID  uint32
	OK     bool
	Error  string
	// identity (caps)
	BootID          *string
	Proto           *int
	DeviceType      *string
	DeviceID        *string
	Name            *string
	FirmwareVersion *string
	Capabilities    json.RawMessage
	// state
	State                *string
	RaDeg                *float64
	DecDeg               *float64
	TrackingMaintained   *bool
	MoveAxisRaActive     *bool
	MoveAxisDecActive    *bool
	PulseGuideRaActive   *bool
	PulseGuideDecActive  *bool
	AtHome               *bool
	PositionUncertain    *bool
	Power                *bool
	OperationID          *uint32
	PositioningCompleted *bool
	TerminationReason    *string
	ConfigRev            *uint32
	RaVelocityDps        *float64
	DecVelocityDps       *float64
	SelectedPolicy       *string
	ActiveConfig         *string
	RaLimitedDps         *float64
	DecLimitedDps        *float64
	RaExecDps            *float64
	DecExecDps           *float64
	PecActive            *bool
	PecVelocityDps       *float64
	// config
	RaMin  *float64
	RaMax  *float64
	DecMin *float64
	DecMax *float64
}

// SensorMount is the detail of a sensor.reading event from the mount, mirroring
// the mount status snapshot shown in the UI. Mechanical axis position/speed and
// the limits come from STATE / CONFIG_GET; steps, microsteps and uptime are
// no longer reported by the firmware and are absent.
type SensorMount struct {
	Status            string
	Power             bool
	Ra                string
	Dec               string
	Lst               string
	PierSide          string
	Time              string
	IsHome            bool
	SettingsLat       float64
	SettingsLon       float64
	SettingsElevation float64
	RaAxisDeg         float64
	DecAxisDeg        float64
	RaSpeed           float64
	DecSpeed          float64
	Guiding           bool
	LimitsRaMin       float64
	LimitsRaMax       float64
	LimitsDecMin      float64
	LimitsDecMax      float64
}

// SensorEAF is the detail of a sensor.reading event from the focuser. TempC is
// nil when the firmware reports no valid temperature (temp_valid=false), so a
// valid 0 °C is persisted as 0.0 and an unavailable reading as NULL; the
// validity and fault flags are persisted independently.
type SensorEAF struct {
	Detected     bool
	BootID       string
	Power        bool
	Health       string
	CounterSteps int64
	IsMoving     bool
	OpStatus     string
	DriverOK     bool
	Enabled      bool
	TempValid    bool
	TempC        *float64
	SensorFault  bool
}

// SensorFan is the detail of a sensor.reading event from the fan controller.
type SensorFan struct {
	Detected       bool
	BootID         string
	Power          bool
	Health         string
	FanError       *string
	FanMode        string
	FanPower       bool
	FanSpeed       int
	FanManualSpeed int
	FanPowerOK     bool
	FanRPM         *int
	MirrorError    *string
	MirrorC        *float64
}

// SensorAmb is the detail of a sensor.reading event from the ambient controller.
type SensorAmb struct {
	Detected       bool
	BootID         string
	Health         string
	SensorHealth   string
	EnvError       *string
	AmbientC       *float64
	HumidityPct    *float64
	DewPointC      *float64
	VibError       *string
	RmsTotal       *float64
	AccelPeakTotal *float64
	VelRmsTotal    *float64
	VelPeakTotal   *float64
	IsoZone        *string
	OriError       *string
	PitchDeg       *float64
	RollDeg        *float64
	AxG            *float64
	AyG            *float64
	AzG            *float64
}
