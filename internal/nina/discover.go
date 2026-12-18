package nina

import (
	"context"
	"fmt"
	"sync"
)

// Discover probes the fixed localhost port range the Advanced API V2 plugin
// binds (1888 and the nearest free ports above it) and returns the reachable
// instances in deterministic port order. Discovery is best-effort and inert: it
// never touches the mount and returns an empty list when no instance is present.
func Discover(ctx context.Context) []Instance {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()

	// results is indexed by the ascending probePorts order, so collecting in
	// index order yields deterministic port-ascending output.
	results := make([]Instance, len(probePorts))
	var wg sync.WaitGroup
	for i, port := range probePorts {
		wg.Add(1)
		go func(i, port int) {
			defer wg.Done()
			results[i] = probe(ctx, port)
		}(i, port)
	}
	wg.Wait()

	out := make([]Instance, 0, len(results))
	for _, inst := range results {
		if inst.Endpoint != "" {
			out = append(out, inst)
		}
	}
	return out
}

// probe checks one localhost port for an Advanced API V2 instance and enriches
// it with the connected camera name and the active profile name. A port that is
// not a reachable V2 instance yields the zero Instance.
func probe(ctx context.Context, port int) Instance {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)

	var version string
	if err := getJSON(ctx, endpoint+"/v2/api/version", &version); err != nil || version == "" {
		return Instance{}
	}

	inst := Instance{Endpoint: endpoint}

	// The camera name identifies the instance only when the camera is connected;
	// otherwise the profile name and endpoint are the fallback identifiers.
	var cam cameraInfo
	if err := getJSON(ctx, endpoint+"/v2/api/equipment/camera/info", &cam); err == nil && cam.Connected {
		inst.Connected = true
		inst.CameraName = cam.DisplayName
		if inst.CameraName == "" {
			inst.CameraName = cam.Name
		}
	}

	var prof profileInfo
	if err := getJSON(ctx, endpoint+"/v2/api/profile/show?active=true", &prof); err == nil {
		inst.ProfileName = prof.Name
		inst.ProfileID = prof.Id
	}

	return inst
}
