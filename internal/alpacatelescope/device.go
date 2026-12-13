package alpacatelescope

import "github.com/nmarsollier/mount_panel/internal/alpaca"

// Devices returns the Alpaca devices exposed by the telescope controller: a
// single Telescope V4 device.
func Devices() []alpaca.DeviceInfo {
	return []alpaca.DeviceInfo{
		{DeviceName: deviceName, DeviceType: deviceType, DeviceNumber: deviceNumber, UniqueID: uniqueID},
	}
}
