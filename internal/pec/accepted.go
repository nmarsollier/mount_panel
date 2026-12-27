package pec

// AcceptedModel is the persisted accepted-model record: the full-gain component
// model plus the fit metadata and the learning identity (device, firmware version
// and boot identity) it was learned against. The component phases are persisted as
// the relative waveform shape (the phase of each harmonic relative to the shared
// fundamental at the reference angle); the runtime mechanical phase reference — the
// mapping of that waveform onto the current axis angle — is intentionally not
// persisted and is re-recovered before activation (CP4.2.3). The recorded identity
// is informational audit context: it does not, on its own, detect a mechanical
// modification to the mount.
type AcceptedModel struct {
	Model           Model   `json:"model"`
	LearnedAtMs     int64   `json:"learned_at_ms"`
	FundamentalDeg  float64 `json:"fundamental_deg"`
	MeanDriftPerDeg float64 `json:"mean_drift_per_deg"`
	Observations    int     `json:"observations"`
	SpanDeg         float64 `json:"span_deg"`
	Cycles          float64 `json:"cycles"`
	TrainingRMS     float64 `json:"training_rms"`
	HeldOutBaseRMS  float64 `json:"held_out_base_rms"`
	HeldOutRMS      float64 `json:"held_out_rms"`
	Improvement     float64 `json:"improvement"`
	Envelope        float64 `json:"envelope"`
	MaxGain         float64 `json:"max_gain"`
	DeviceID        string  `json:"device_id"`
	FirmwareVersion string  `json:"firmware_version,omitempty"`
	BootID          uint32  `json:"boot_id,omitempty"`
}

// AcceptedFrom builds the persisted accepted-model record from a successful fit
// result, the learning identity it was captured under, and the acceptance timestamp.
// The caller guarantees r is Sufficient() before persisting.
func AcceptedFrom(r FitResult, deviceID, firmwareVersion string, bootID uint32, learnedAtMs int64) AcceptedModel {
	return AcceptedModel{
		Model:           r.Model,
		LearnedAtMs:     learnedAtMs,
		FundamentalDeg:  r.FundamentalDeg,
		MeanDriftPerDeg: r.MeanDriftPerDeg,
		Observations:    r.Coverage.Observations,
		SpanDeg:         r.Coverage.SpanDeg,
		Cycles:          r.Coverage.Cycles,
		TrainingRMS:     r.TrainingRMS,
		HeldOutBaseRMS:  r.HeldOutBaseRMS,
		HeldOutRMS:      r.HeldOutRMS,
		Improvement:     r.Improvement,
		Envelope:        r.Envelope,
		MaxGain:         r.MaxGain,
		DeviceID:        deviceID,
		FirmwareVersion: firmwareVersion,
		BootID:          bootID,
	}
}
