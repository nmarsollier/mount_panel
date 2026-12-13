package alpaca

import "encoding/json"

// DeviceInfo identifies one configured Alpaca device, as returned by the
// management configureddevices endpoint.
type DeviceInfo struct {
	DeviceName   string `json:"DeviceName"`
	DeviceType   string `json:"DeviceType"`
	DeviceNumber int    `json:"DeviceNumber"`
	UniqueID     string `json:"UniqueID"`
}

// StateEntry is a single {Name, Value} pair of a DeviceState response.
type StateEntry struct {
	Name  string          `json:"Name"`
	Value json.RawMessage `json:"Value"`
}

// deviceInventory holds the complete logical device inventory, set once at the
// composition point before the server begins serving. It is read-only
// thereafter, so the inventory is stable regardless of physical device
// connection changes.
var deviceInventory []DeviceInfo

// SetConfiguredDevices records the complete logical device inventory. It is
// called once at startup by the composition point; the common infrastructure
// never acquires physical device state to build this list.
func SetConfiguredDevices(devices []DeviceInfo) {
	deviceInventory = devices
}
