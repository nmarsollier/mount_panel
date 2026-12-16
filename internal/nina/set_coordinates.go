package nina

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
)

var (
	errEndpoint = errors.New("nina: endpoint must be a loopback host on the discovery port range")
	errRA       = errors.New("nina: right ascension out of range [0,360)")
	errDEC      = errors.New("nina: declination out of range [-90,90]")
)

// SetCoordinates sends a J2000 target (RA in decimal degrees, DEC in decimal
// degrees) to the Framing Assistant of the Advanced API V2 instance at endpoint.
// It issues a single GET to /framing/set-coordinates with rotation fixed at
// zero; it never moves the telescope, syncs, plate-solves, captures or sequences.
func SetCoordinates(ctx context.Context, endpoint string, raDeg, decDeg float64) error {
	u, err := framingURL(endpoint, raDeg, decDeg)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	var response string
	return getJSON(ctx, u, &response)
}

// framingURL validates the destination endpoint and the J2000 coordinates and
// builds the /framing/set-coordinates request URL.
func framingURL(endpoint string, raDeg, decDeg float64) (string, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return "", err
	}
	if !isFinite(raDeg) || raDeg < 0 || raDeg >= 360 {
		return "", fmt.Errorf("%w: %v", errRA, raDeg)
	}
	if !isFinite(decDeg) || decDeg < -90 || decDeg > 90 {
		return "", fmt.Errorf("%w: %v", errDEC, decDeg)
	}
	return fmt.Sprintf("%s/v2/api/framing/set-coordinates?RAangle=%s&DECangle=%s&rotation=0",
		endpoint, formatFloat(raDeg), formatFloat(decDeg)), nil
}

// validateEndpoint accepts only a bare HTTP endpoint on a loopback host whose
// port lies within the approved discovery range, so a framing request can never
// target a remote host, an arbitrary local port, or carry a path/query.
func validateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("%w: %v", errEndpoint, endpoint)
	}
	if u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: %v", errEndpoint, endpoint)
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("%w: %v", errEndpoint, endpoint)
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return fmt.Errorf("%w: %v", errEndpoint, endpoint)
	}
	port := u.Port()
	if port == "" {
		return fmt.Errorf("%w: %v", errEndpoint, endpoint)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < defaultPort || n > defaultPort+probeCount-1 {
		return fmt.Errorf("%w: %v", errEndpoint, endpoint)
	}
	return nil
}

// formatFloat renders a coordinate as a locale-independent decimal string
// without exponent notation.
func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
