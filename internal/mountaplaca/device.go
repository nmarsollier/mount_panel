package mountaplaca

import (
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/ambaplaca"
	"github.com/nmarsollier/mount_panel/internal/eafaplaca"
	"github.com/nmarsollier/mount_panel/internal/fanaplaca"
)

// configuredDevices returns the devices exposed by the server: the telescope
// plus the accessory controllers' devices (focuser, observing conditions,
// switch).
func configuredDevices() []alpaca.DeviceInfo {
	devices := []alpaca.DeviceInfo{
		{DeviceName: deviceName, DeviceType: deviceType, DeviceNumber: deviceNumber, UniqueID: uniqueID},
	}
	devices = append(devices, eafaplaca.Devices()...)
	devices = append(devices, ambaplaca.Devices()...)
	return append(devices, fanaplaca.Devices()...)
}
