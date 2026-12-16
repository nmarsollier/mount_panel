package nina

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Fixed defaults for the Advanced API V2 integration. The plugin binds all
// interfaces on port 1888 by default and each additional instance takes the
// nearest free port above it, so a small fixed window covers the realistic
// multi-instance case without runtime configuration.
const (
	defaultPort     = 1888
	probeCount      = 8
	discoverTimeout = time.Second
	sendTimeout     = 2 * time.Second
)

// probePorts is the localhost port window Discover probes, in ascending order.
var probePorts = func() []int {
	ports := make([]int, probeCount)
	for i := range ports {
		ports[i] = defaultPort + i
	}
	return ports
}()

// typeAPI is the envelope Type value of a normal Advanced API V2 HTTP response.
const typeAPI = "API"

// client is the shared HTTP client. Redirects are refused so a request can never
// be silently re-routed away from the validated loopback endpoint; timeouts are
// applied per request through the context.
var client = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return errors.New("nina: redirect refused")
	},
}

// Error is an Advanced API V2 failure (envelope Success=false).
type Error struct {
	StatusCode int
	Message    string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("nina: request failed (status %d)", e.StatusCode)
	}
	return fmt.Sprintf("nina: request failed (%d): %s", e.StatusCode, e.Message)
}

// getJSON issues a GET to url and decodes the common envelope into dst. It
// returns an error when the request fails, the body is not a valid Advanced API
// envelope, or the envelope reports failure.
func getJSON(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("nina: invalid response from %s: %w", url, err)
	}
	if env.Type != typeAPI {
		return fmt.Errorf("nina: unexpected response type %q from %s", env.Type, url)
	}
	if !env.Success {
		return &Error{StatusCode: env.StatusCode, Message: env.Error}
	}
	if dst != nil {
		if err := json.Unmarshal(env.Response, dst); err != nil {
			return fmt.Errorf("nina: invalid payload from %s: %w", url, err)
		}
	}
	return nil
}
