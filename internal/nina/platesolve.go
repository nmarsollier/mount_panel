package nina

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// captureSolveTimeout bounds a capture+solve round-trip. Plate solving can take
// tens of seconds; 2 minutes is generous but finite.
const captureSolveTimeout = 2 * time.Minute

// Coordinates is the solved image centre, always J2000 (the plugin transforms the
// native Coordinates to Epoch.J2000 in the PlateSolveResult setter). The solved
// degree fields are pointers so a missing coordinate is distinguished from a
// legitimate zero.
type Coordinates struct {
	RA         float64  `json:"RA"`         // hours
	RADegrees  *float64 `json:"RADegrees"`  // degrees
	Dec        float64  `json:"Dec"`        // degrees
	DECDegrees *float64 `json:"DECDegrees"` // degrees
	Epoch      int      `json:"Epoch"`
}

// PlateSolveResult is the subset of NINA.Platesolving.PlateSolveResult the
// calibration needs. Field names match the native type (Pixscale, not the
// api_spec.yaml "PixelScale").
type PlateSolveResult struct {
	Coordinates   Coordinates `json:"Coordinates"`
	PositionAngle *float64    `json:"PositionAngle"`
	Pixscale      float64     `json:"Pixscale"`
	Radius        float64     `json:"Radius"`
	Flipped       bool        `json:"Flipped"`
	Success       bool        `json:"Success"`
}

// Solved extracts the solved J2000 centre (RA/Dec in degrees) and position angle,
// requiring a successful solve with explicitly present, finite, in-range fields.
// A null/omitted field is an error, not silently treated as zero.
func (r PlateSolveResult) Solved() (raDeg, decDeg, positionAngle float64, err error) {
	if !r.Success {
		return 0, 0, 0, errors.New("nina: plate solve failed")
	}
	if r.Coordinates.RADegrees == nil || r.Coordinates.DECDegrees == nil {
		return 0, 0, 0, errors.New("nina: solved coordinates missing")
	}
	if r.PositionAngle == nil {
		return 0, 0, 0, errors.New("nina: solved position angle missing")
	}
	raDeg, decDeg, positionAngle = *r.Coordinates.RADegrees, *r.Coordinates.DECDegrees, *r.PositionAngle
	if !isFinite(raDeg) || raDeg < 0 || raDeg >= 360 {
		return 0, 0, 0, fmt.Errorf("nina: solved RA out of range: %v", raDeg)
	}
	if !isFinite(decDeg) || decDeg < -90 || decDeg > 90 {
		return 0, 0, 0, fmt.Errorf("nina: solved DEC out of range: %v", decDeg)
	}
	if !isFinite(positionAngle) {
		return 0, 0, 0, errors.New("nina: solved position angle not finite")
	}
	return raDeg, decDeg, positionAngle, nil
}

// captureResponse is the Capture / Platesolve endpoint payload: the image is
// omitted (omitImage=true), leaving the plate-solve result.
type captureResponse struct {
	Image            string           `json:"Image"`
	PlateSolveResult PlateSolveResult `json:"PlateSolveResult"`
}

// CaptureSolve captures and plate-solves one exposure on the instance at endpoint
// and returns the solved result. durationSec < 0 selects the instance's
// configured plate-solve exposure time. It issues a single GET to
// /equipment/camera/capture with solve/waitForResult/omitImage and never moves the
// telescope or syncs.
func CaptureSolve(ctx context.Context, endpoint string, durationSec float64) (PlateSolveResult, error) {
	u, err := captureSolveURL(endpoint, durationSec)
	if err != nil {
		return PlateSolveResult{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, captureSolveTimeout)
	defer cancel()

	var response captureResponse
	if err := getJSON(ctx, u, &response); err != nil {
		return PlateSolveResult{}, err
	}
	return response.PlateSolveResult, nil
}

// captureSolveURL validates the destination and builds the capture/solve request.
func captureSolveURL(endpoint string, durationSec float64) (string, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/v2/api/equipment/camera/capture?solve=true&waitForResult=true&omitImage=true&save=false&duration=%s",
		endpoint, formatFloat(durationSec)), nil
}
