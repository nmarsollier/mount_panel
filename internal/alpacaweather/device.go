package alpacaweather

import "github.com/nmarsollier/mount_panel/internal/alpaca"

// Devices returns the Alpaca devices exposed by the ambient controller: a
// single ObservingConditions V2 device.
func Devices() []alpaca.DeviceInfo {
	return []alpaca.DeviceInfo{
		{DeviceName: deviceName, DeviceType: "ObservingConditions", DeviceNumber: 0, UniqueID: uniqueID},
	}
}
