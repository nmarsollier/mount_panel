package alpaca

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Management endpoints echo the ClientTransactionID from the request and allocate
// a ServerTransactionID from the shared counter, like every other endpoint.

type apiVersionsResponse struct {
	Value               []int  `json:"Value"`
	ErrorNumber         int    `json:"ErrorNumber"`
	ErrorMessage        string `json:"ErrorMessage"`
	ClientTransactionID uint32 `json:"ClientTransactionID"`
	ServerTransactionID uint32 `json:"ServerTransactionID"`
}

type descriptionValue struct {
	ServerName          string `json:"ServerName"`
	Manufacturer        string `json:"Manufacturer"`
	ManufacturerVersion string `json:"ManufacturerVersion"`
	Location            string `json:"Location"`
}

type descriptionResponse struct {
	Value               descriptionValue `json:"Value"`
	ErrorNumber         int              `json:"ErrorNumber"`
	ErrorMessage        string           `json:"ErrorMessage"`
	ClientTransactionID uint32           `json:"ClientTransactionID"`
	ServerTransactionID uint32           `json:"ServerTransactionID"`
}

type configuredDevicesResponse struct {
	Value               []DeviceInfo `json:"Value"`
	ErrorNumber         int          `json:"ErrorNumber"`
	ErrorMessage        string       `json:"ErrorMessage"`
	ClientTransactionID uint32       `json:"ClientTransactionID"`
	ServerTransactionID uint32       `json:"ServerTransactionID"`
}

// InitManagement registers the management (discovery) endpoints at both the
// versioned and unversioned paths.
func InitManagement(engine *gin.Engine) {
	engine.GET("/management/apiversions", getAPIVersions)
	engine.GET("/management/v1/apiversions", getAPIVersions)
	engine.GET("/management/description", getManagementDescription)
	engine.GET("/management/v1/description", getManagementDescription)
	engine.GET("/management/configureddevices", getConfiguredDevices)
	engine.GET("/management/v1/configureddevices", getConfiguredDevices)
}

// getAPIVersions returns the list of Alpaca API versions supported.
func getAPIVersions(c *gin.Context) {
	c.JSON(http.StatusOK, apiVersionsResponse{
		Value:               []int{1},
		ClientTransactionID: ClientTransactionID(c),
		ServerTransactionID: NextServerTx(),
	})
}

// getManagementDescription returns server metadata.
func getManagementDescription(c *gin.Context) {
	c.JSON(http.StatusOK, descriptionResponse{
		Value: descriptionValue{
			ServerName:          ServerName,
			Manufacturer:        ServerName,
			ManufacturerVersion: DriverVersion,
			Location:            "Embedded",
		},
		ClientTransactionID: ClientTransactionID(c),
		ServerTransactionID: NextServerTx(),
	})
}

// getConfiguredDevices returns the list of devices exposed by the server. It
// reads the inventory assembled once at the composition point, never the
// physical device state, so the inventory is stable regardless of which physical
// firmwares are connected.
func getConfiguredDevices(c *gin.Context) {
	c.JSON(http.StatusOK, configuredDevicesResponse{
		Value:               deviceInventory,
		ClientTransactionID: ClientTransactionID(c),
		ServerTransactionID: NextServerTx(),
	})
}
