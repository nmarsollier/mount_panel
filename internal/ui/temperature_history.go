package ui

import "time"

// Rolling temperature history for the UI chart. EAFStatus() is polled at 1 Hz
// by the UI; each poll appends one sample carrying the three temperature sensors
// (ambient from the amb module, mirror from the fan module, focuser from the eaf
// module) and prunes anything older than temperatureWindow, mirroring the
// vibration history in internal/amb.

// temperatureWindow is how long a sample stays in the rolling buffer.
const temperatureWindow = 5 * time.Minute

// TemperatureSample is one poll of the three temperature sensors. A field is nil
// when its sensor (or device) is absent or has no valid reading; the frontend
// renders it as a gap.
type TemperatureSample struct {
	TsMs    int64    `json:"ts_ms"`
	Ambient *float64 `json:"ambient_c"`
	Mirror  *float64 `json:"mirror_c"`
	EAFC    *float64 `json:"eaf_c"`
}

// TemperatureHistory is the rolling temperature window for the chart.
type TemperatureHistory struct {
	Samples []TemperatureSample `json:"samples"`
}

// temperatureAppend adds a sample and drops samples older than temperatureWindow.
func (a *App) temperatureAppend(s TemperatureSample) {
	a.mu.Lock()
	defer a.mu.Unlock()

	cutoff := s.TsMs - temperatureWindow.Milliseconds()
	keep := a.temperature[:0]
	for _, old := range a.temperature {
		if old.TsMs >= cutoff {
			keep = append(keep, old)
		}
	}
	keep = append(keep, s)
	a.temperature = keep
}

// TemperatureHistory returns a copy of the rolling temperature window.
func (a *App) TemperatureHistory() TemperatureHistory {
	a.mu.Lock()
	samples := append([]TemperatureSample(nil), a.temperature...)
	a.mu.Unlock()

	return TemperatureHistory{Samples: samples}
}
