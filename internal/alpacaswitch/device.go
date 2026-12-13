package alpacaswitch

import "github.com/nmarsollier/mount_panel/internal/alpaca"

// Devices returns the Alpaca devices exposed by the fan controller: a single
// Switch V3 device.
func Devices() []alpaca.DeviceInfo {
	return []alpaca.DeviceInfo{
		{DeviceName: deviceName, DeviceType: "Switch", DeviceNumber: 0, UniqueID: uniqueID},
	}
}
