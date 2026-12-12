package mount

import "time"

// utcLayout is the ISO-8601 UTC format used for gateway-owned time.
const utcLayout = "2006-01-02T15:04:05Z"

// UTCDate returns the current UTC date as an ISO 8601 string: the manual override
// (as an advancing offset from the host clock) when set, otherwise the host clock.
// The gateway is the time source (D08).
func (m *Mount) UTCDate() string {
	return m.nowUTC().Format(utcLayout)
}

// SetUTCDate stores an explicit clock offset so gateway astronomy tracks the manual
// time while it advances with the host clock (never a frozen instant). It no longer
// writes to the firmware.
func (m *Mount) SetUTCDate(iso string) error {
	t, err := time.Parse(utcLayout, iso)
	if err != nil {
		return invalidValue("invalid UTC " + iso)
	}
	// Serialize the UTC reference change with opMu so the astronomical reference
	// invalidation is atomic with respect to GOTO planning/admission and Sync (R20).
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	m.manualUTCOffset = t.Sub(time.Now().UTC())
	m.sync = nil
	m.astroRev++
	m.mu.Unlock()
	return nil
}

// nowUTC returns the effective UTC instant: the host clock plus any manual offset.
func (m *Mount) nowUTC() time.Time {
	m.mu.RLock()
	offset := m.manualUTCOffset
	m.mu.RUnlock()
	return time.Now().UTC().Add(offset)
}

// unixSeconds returns the fractional unix instant the gateway's astronomy uses:
// the host clock plus any manual offset.
func (m *Mount) unixSeconds() float64 {
	return float64(m.nowUTC().UnixNano()) / 1e9
}
