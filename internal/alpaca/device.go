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
