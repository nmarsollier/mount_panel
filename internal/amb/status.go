package amb

import (
	"time"

	"github.com/nmarsollier/mount_panel/internal/ambproto"
	"github.com/nmarsollier/mount_panel/internal/events"
	"github.com/nmarsollier/mount_panel/internal/proto"
	"github.com/nmarsollier/mount_panel/internal/tools/logx"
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

// Status aggregates the device, environment, vibration and orientation
// readings. The whole read cycle is serialised by opMu so that STATE_VIBRATION
// — a read-and-reset command — has exactly one reader per logical poll and a
// concurrent invocation queues behind and observes a fresh (possibly empty)
// window rather than splitting it (AUD04).
//
// Session invalidation (AMB-G01): a HANDSHAKE_REQUIRED from any stage
// invalidates the session and stops the operation — no further command is
// transmitted and no snapshot is published. A recoverable error at a later
// stage leaves that stage empty and continues with a partial snapshot; a sensor
// absence/fault is reported inside a successful STATE response, never as a
// disconnection. A changed boot_id invalidates the session and clears history.
//
// Obsolete-client isolation (AMB-G02): the snapshot is published only when the
// client is still current, atomically with the history append, so a disconnect
// or replacement during any request cannot publish stale data, append a stale
// sample, or emit a stale event as current.
func (t *Amb) Status() Status {
	t.opMu.Lock()
	defer t.opMu.Unlock()

	c, err := t.getConn()
	if err != nil {
		return zeroStatus()
	}

	// STATE_DEVICE — restart detection and device health (AMB spec §13.5).
	dev, err := c.StateDevice()
	if err != nil {
		t.onSessionError(c, err)
		logx.Warn(ambCtx(), "state/device: "+err.Error())
		return zeroStatus()
	}
	t.mu.Lock()
	if t.conn != c {
		t.mu.Unlock()
		return zeroStatus()
	}
	restarted := t.bootIDSet && dev.BootID != t.bootID
	if restarted {
		t.detachLocked(c)
	}
	t.mu.Unlock()
	if restarted {
		c.Close()
		return zeroStatus()
	}

	// STATE_ENVIRONMENT / STATE_VIBRATION / STATE_ORIENTATION.
	var (
		env *ambproto.EnvironmentResponse
		vib *ambproto.VibrationResponse
		ori *ambproto.OrientationResponse
	)
	if r, e := c.StateEnvironment(); e != nil {
		if !t.stageError(c, e, "state/environment") {
			return zeroStatus()
		}
	} else {
		env = r
	}
	if r, e := c.StateVibration(); e != nil {
		if !t.stageError(c, e, "state/vibration") {
			return zeroStatus()
		}
	} else {
		vib = r
	}
	if r, e := c.StateOrientation(); e != nil {
		if !t.stageError(c, e, "state/orientation") {
			return zeroStatus()
		}
	} else {
		ori = r
	}

	// Assemble the snapshot.
	st := Status{
		Detected:     true,
		BootID:       proto.BootIDHex(dev.BootID),
		Health:       dev.Health,
		SensorHealth: dev.SensorHealth,
	}
	if env != nil {
		st.Environment = EnvironmentView{
			Error:       env.Error,
			AmbientC:    env.AmbientC,
			HumidityPct: env.HumidityPct,
			DewPointC:   env.DewPointC,
		}
	}
	var sample *VibrationSample
	if vib != nil {
		st.Vibration = VibrationView{
			Error:          vib.Error,
			RmsTotal:       vib.RmsTotal,
			AccelPeakTotal: vib.AccelPeakTotal,
			VelRmsTotal:    umPerSToMmPerS(vib.VelRmsTotal),
			VelPeakTotal:   umPerSToMmPerS(vib.VelPeakTotal),
			IsoZone:        vib.IsoZone,
		}
		if st.Vibration.VelRmsTotal != nil {
			s := VibrationSample{
				TsMs:   time.Now().UnixMilli(),
				VelRms: *st.Vibration.VelRmsTotal,
			}
			sample = &s
		}
	}
	if ori != nil {
		st.Orientation = OrientationView{
			Error:    ori.Error,
			PitchDeg: ori.PitchDeg,
			RollDeg:  ori.RollDeg,
			AxG:      ori.AxG,
			AyG:      ori.AyG,
			AzG:      ori.AzG,
		}
	}

	// Acquisition publication point (AMB-G02-B): this critical section is where a
	// snapshot becomes current — the client identity check and the history append
	// happen atomically under mu, so a concurrent disconnect or replacement either
	// runs before it (and this snapshot is discarded) or after it (and this
	// snapshot is a legitimate historical measurement of the pre-disconnect
	// session, carrying its own boot identity). The subsequent events.Record is a
	// best-effort asynchronous audit of that already-committed snapshot; it never
	// rewrites session identity and never touches the replacement session.
	t.mu.Lock()
	if t.conn != c {
		t.mu.Unlock()
		return zeroStatus()
	}
	if sample != nil {
		t.history = appendSample(t.history, *sample)
	}
	t.mu.Unlock()

	events.Record(events.Event{
		Type:    events.TypeSensorReading,
		Source:  events.SourceAmb,
		Subject: "status",
		Details: events.SensorAmb{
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

// stageError applies the session-invalidation policy to a Status sub-read error
// and reports whether the operation may continue. HANDSHAKE_REQUIRED invalidates
// the session (the caller stops and publishes nothing); a recoverable error
// leaves the session current (the caller continues with a partial snapshot).
func (t *Amb) stageError(c *ambproto.Client, err error, stage string) bool {
	t.onSessionError(c, err)
	logx.Warn(ambCtx(), stage+": "+err.Error())
	return t.current(c)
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
