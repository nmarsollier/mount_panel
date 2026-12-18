package nina

import "encoding/json"

// Instance is one reachable N.I.N.A. Advanced API V2 instance.
type Instance struct {
	Endpoint    string `json:"endpoint"`     // "http://127.0.0.1:1888"
	CameraName  string `json:"camera_name"`  // connected camera label, or ""
	ProfileName string `json:"profile_name"` // active profile name, or ""
	ProfileID   string `json:"profile_id"`   // stable active profile id, or ""
	Connected   bool   `json:"connected"`    // camera connected
}

// envelope is the common Advanced API V2 response wrapper. Response carries the
// endpoint-specific payload (a JSON string or object) and is decoded separately
// per endpoint.
type envelope struct {
	Response   json.RawMessage `json:"Response"`
	Error      string          `json:"Error"`
	StatusCode int             `json:"StatusCode"`
	Success    bool            `json:"Success"`
	Type       string          `json:"Type"`
}

// cameraInfo is the subset of /equipment/camera/info used for instance identity.
type cameraInfo struct {
	Connected   bool   `json:"Connected"`
	Name        string `json:"Name"`
	DisplayName string `json:"DisplayName"`
}

// profileInfo is the subset of /profile/show used for instance identity. Id is
// the stable N.I.N.A. profile identifier, preferred over the editable Name.
type profileInfo struct {
	Name string `json:"Name"`
	Id   string `json:"Id"`
}
