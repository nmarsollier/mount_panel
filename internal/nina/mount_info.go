package nina

import (
	"context"
	"time"
)

// mountInfoTimeout bounds a mount-info read.
const mountInfoTimeout = 3 * time.Second

// MountInfo is the subset of /equipment/mount/info used for the mount geometry,
// pier side and identity. SideOfPier is the mount's current side ("pierEast",
// "pierWest" or "pierUnknown"); AlignmentMode is the mount geometry ("AltAz",
// "Polar" or "GermanPolar"). Name/DisplayName/DeviceId identify the controlled
// telescope. The API does not expose a destination side of pier.
type MountInfo struct {
	SideOfPier    string `json:"SideOfPier"`
	AlignmentMode string `json:"AlignmentMode"`
	Name          string `json:"Name"`
	DisplayName   string `json:"DisplayName"`
	DeviceId      string `json:"DeviceId"`
}

// GetMountInfo reads the mount geometry and current side of pier from the
// instance at endpoint. It issues a single GET to /equipment/mount/info.
func GetMountInfo(ctx context.Context, endpoint string) (MountInfo, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return MountInfo{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, mountInfoTimeout)
	defer cancel()

	var info MountInfo
	if err := getJSON(ctx, endpoint+"/v2/api/equipment/mount/info", &info); err != nil {
		return MountInfo{}, err
	}
	return info, nil
}
