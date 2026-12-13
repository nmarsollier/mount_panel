package amb

import (
	"context"

	"github.com/nmarsollier/mount_panel/internal/ambproto"
	"github.com/nmarsollier/mount_panel/internal/database"
	"github.com/nmarsollier/mount_panel/internal/proto"
)

// EnvironmentView is the ambient environment subset shown in the UI. The mirror
// fields are nil for this module (the mirror sensor lives in the fan).
type EnvironmentView struct {
	Error       *string  `json:"error"`
	AmbientC    *float64 `json:"ambient_c"`
	HumidityPct *float64 `json:"humidity_pct"`
	DewPointC   *float64 `json:"dew_point_c"`
}

// VibrationView is the vibration subset shown in the UI: acceleration RMS/peak
// (milli-g) and velocity RMS/peak (mm/s, converted from the firmware's µm/s),
// plus the ISO 10816 zone. A field is nil when the accelerometer is absent; the
// frontend renders it as "—".
type VibrationView struct {
	Error          *string  `json:"error"`
	RmsTotal       *float64 `json:"rms_total"`
	AccelPeakTotal *float64 `json:"accel_peak_total"`
	VelRmsTotal    *float64 `json:"vel_rms_total"`
	VelPeakTotal   *float64 `json:"vel_peak_total"`
	IsoZone        *string  `json:"iso_zone"`
}

// OrientationView is the tilt subset shown in the UI: pitch/roll tilt angles
// (degrees) and the gravity vector (g).
type OrientationView struct {
	Error    *string  `json:"error"`
	PitchDeg *float64 `json:"pitch_deg"`
	RollDeg  *float64 `json:"roll_deg"`
	AxG      *float64 `json:"ax_g"`
	AyG      *float64 `json:"ay_g"`
	AzG      *float64 `json:"az_g"`
}

// Status is the ambient/vibration snapshot: connection state plus the
// ambient, vibration and orientation readings.
type Status struct {
	Detected     bool            `json:"detected"`
	BootID       string          `json:"boot_id"`
	Health       string          `json:"health"`
	SensorHealth string          `json:"sensor_health"`
	Environment  EnvironmentView `json:"environment"`
	Vibration    VibrationView   `json:"vibration"`
	Orientation  OrientationView `json:"orientation"`
}

// zeroStatus is the snapshot published when the module is down or its session
// has just been invalidated.
func zeroStatus() Status {
	return Status{Detected: false, Health: "unknown", SensorHealth: "unknown"}
}

// Status aggregates the device, environment, vibration and orientation readings
// through the four shared STATE caches. Each cache loader is serialised by opMu
// and owns its own session check; the vibration history publication is owned by
// the STATE_VIBRATION loader (E247), not here. A session loss discards the whole
// snapshot; a recoverable error leaves that stage empty and continues with a
// partial snapshot.
func (t *Amb) Status() Status {
	// Capture the session and its cache instances together under t.mu, so the
	// whole aggregate — and each acquisition — belongs to one session and an
	// obsolete consumer is isolated from a replacement (E261/E265/E266/E268).
	t.mu.RLock()
	c := t.conn
	devCache := t.stateDevice
	envCache := t.stateEnvironment
	vibCache := t.stateVibration
	oriCache := t.stateOrientation
	t.mu.RUnlock()
	if c == nil {
		return zeroStatus()
	}

	devSnap, devErr := devCache.Get(context.Background(), fixedFreshness, func(_ context.Context) (*ambproto.DeviceResponse, error) {
		return t.loadDevice(c)
	})
	if devErr != nil {
		return zeroStatus()
	}

	envSnap, envErr := envCache.Get(context.Background(), fixedFreshness, func(_ context.Context) (*ambproto.EnvironmentResponse, error) {
		return t.loadEnvironment(c)
	})
	if sessionError(envErr) {
		return zeroStatus()
	}
	vibSnap, vibErr := vibCache.Get(context.Background(), fixedFreshness, func(_ context.Context) (*ambproto.VibrationResponse, error) {
		return t.loadVibration(c)
	})
	if sessionError(vibErr) {
		return zeroStatus()
	}
	oriSnap, oriErr := oriCache.Get(context.Background(), fixedFreshness, func(_ context.Context) (*ambproto.OrientationResponse, error) {
		return t.loadOrientation(c)
	})
	if sessionError(oriErr) {
		return zeroStatus()
	}

	// The aggregate must still belong to the captured session (E261).
	if !t.current(c) {
		return zeroStatus()
	}

	dev := devSnap.Value
	st := Status{
		Detected:     true,
		BootID:       proto.BootIDHex(dev.BootID),
		Health:       dev.Health,
		SensorHealth: dev.SensorHealth,
	}

	if env := envSnap.Value; env != nil {
		st.Environment = EnvironmentView{
			Error:       env.Error,
			AmbientC:    env.AmbientC,
			HumidityPct: env.HumidityPct,
			DewPointC:   env.DewPointC,
		}
	}
	if vib := vibSnap.Value; vib != nil {
		st.Vibration = VibrationView{
			Error:          vib.Error,
			RmsTotal:       vib.RmsTotal,
			AccelPeakTotal: vib.AccelPeakTotal,
			VelRmsTotal:    umPerSToMmPerS(vib.VelRmsTotal),
			VelPeakTotal:   umPerSToMmPerS(vib.VelPeakTotal),
			IsoZone:        vib.IsoZone,
		}
	}
	if ori := oriSnap.Value; ori != nil {
		st.Orientation = OrientationView{
			Error:    ori.Error,
			PitchDeg: ori.PitchDeg,
			RollDeg:  ori.RollDeg,
			AxG:      ori.AxG,
			AyG:      ori.AyG,
			AzG:      ori.AzG,
		}
	}

	database.Record(database.Event{
		Type:    database.TypeSensorReading,
		Source:  database.SourceAmb,
		Subject: "status",
		Details: database.SensorAmb{
			Detected:       st.Detected,
			BootID:         st.BootID,
			Health:         st.Health,
			SensorHealth:   st.SensorHealth,
			EnvError:       st.Environment.Error,
			AmbientC:       st.Environment.AmbientC,
			HumidityPct:    st.Environment.HumidityPct,
			DewPointC:      st.Environment.DewPointC,
			VibError:       st.Vibration.Error,
			RmsTotal:       st.Vibration.RmsTotal,
			AccelPeakTotal: st.Vibration.AccelPeakTotal,
			VelRmsTotal:    st.Vibration.VelRmsTotal,
			VelPeakTotal:   st.Vibration.VelPeakTotal,
			IsoZone:        st.Vibration.IsoZone,
			OriError:       st.Orientation.Error,
			PitchDeg:       st.Orientation.PitchDeg,
			RollDeg:        st.Orientation.RollDeg,
			AxG:            st.Orientation.AxG,
			AyG:            st.Orientation.AyG,
			AzG:            st.Orientation.AzG,
		},
	})

	return st
}

// umPerSToMmPerS converts the firmware's µm/s velocity to mm/s for display. A
// nil value (sensor absent) is passed through.
func umPerSToMmPerS(v *float64) *float64 {
	if v == nil {
		return nil
	}
	m := *v / 1000.0
	return &m
}
