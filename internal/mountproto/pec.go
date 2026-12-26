package mountproto

import (
	"context"
	"encoding/json"

	"github.com/nmarsollier/mount_panel/internal/database"
)

// PecComponent is one RA-only periodic-error component: amplitude in arc-seconds
// (≥ 0), period in output-axis degrees (≥ MOTORS_PEC_MIN_PERIOD_DEG) and phase in
// radians. The gateway validates only the grammar here (non-finite values); the
// domain bounds (gain ∈ [0,1], amplitude ≥ 0, period ≥ 0.01, the aggregate
// envelope) are the firmware's OUT_OF_RANGE admission, never duplicated locally.
type PecComponent struct {
	AmplitudeArcsec float64 `json:"amplitude_arcsec"`
	PeriodDeg       float64 `json:"period_deg"`
	PhaseRad        float64 `json:"phase_rad"`
}

// PecConfig loads the RA-only PEC model (command 19). The fixed-arity request
// carries gain, count, then exactly eight component triplets; components beyond
// the slice are canonical zero padding. The model is inactive until PecEnable
// (true). len(components) > 8 is a local INVALID_REQUEST.
func (c *Client) PecConfig(gain float64, components []PecComponent) error {
	if len(components) > 8 {
		return invalidRequest("pec component count %d > 8", len(components))
	}
	// Normalize to the canonical eight-component model: the active components
	// followed by zero padding. The same array drives the wire serialization and
	// the audit JSON, so an empty model (count=0) records eight zero components,
	// never JSON null (D-PEC4/D-PEC7).
	model := [8]PecComponent{}
	copy(model[:], components)

	gS, err := f64(gain)
	if err != nil {
		return err
	}
	countS, err := u8s(uint8(len(components)))
	if err != nil {
		return err
	}
	fields := make([]string, 0, 26)
	fields = append(fields, gS, countS)
	for _, comp := range model {
		a, err := f64(comp.AmplitudeArcsec)
		if err != nil {
			return err
		}
		p, err := f64(comp.PeriodDeg)
		if err != nil {
			return err
		}
		ph, err := f64(comp.PhaseRad)
		if err != nil {
			return err
		}
		fields = append(fields, a, p, ph)
	}
	payload := &database.MountCommand{
		PecGain:  &gain,
		PecCount: uint32Ptr(uint32(len(components))),
		PecModel: marshalPec(model),
	}
	_, _, err = c.request(context.Background(), CmdPecConfig, fields, payload, nil)
	return err
}

// PecEnable activates (enable = true) or deactivates (enable = false) the loaded
// PEC model (command 20). Deactivation ramps the published offset to zero through
// the existing velocity-publication path; the operation is idempotent.
func (c *Client) PecEnable(enable bool) error {
	v := uint8(0)
	if enable {
		v = 1
	}
	vS, err := u8s(v)
	if err != nil {
		return err
	}
	payload := &database.MountCommand{PecEnable: &enable}
	_, _, err = c.request(context.Background(), CmdPecEnable, []string{vS}, payload, nil)
	return err
}

// marshalPec serializes the canonical eight-component model (including zero
// padding) for the audit pec_model column. The audit records the complete model
// as JSON — an event record of what was commanded, never durable state (the
// durable model persists in config.json, D-PEC7). An empty model serializes as an
// eight-component zero array, never null.
func marshalPec(model [8]PecComponent) json.RawMessage {
	b, _ := json.Marshal(model)
	return b
}
