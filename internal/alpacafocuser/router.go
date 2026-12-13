package alpacafocuser

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
)

const focuser = "/api/v1/focuser/0"

// Init registers the Focuser V4 endpoints for device 0.
func Init(engine *gin.Engine) {
	g := engine.Group(focuser)

	// Common device endpoints.
	g.GET("/connected", getConnected)
	g.PUT("/connected", putConnected)
	g.PUT("/connect", putConnect)
	g.PUT("/disconnect", putDisconnect)
	g.GET("/connecting", getConnecting)
	g.GET("/description", getDescription)
	g.GET("/driverinfo", alpaca.GetDriverInfo)
	g.GET("/driverversion", alpaca.GetDriverVersion)
	g.GET("/interfaceversion", getInterfaceVersion)
	g.GET("/name", getName)
	g.GET("/supportedactions", alpaca.GetSupportedActions)
	g.GET("/devicestate", getDeviceState)

	// Focuser properties.
	g.GET("/absolute", getAbsolute)
	g.GET("/ismoving", getIsMoving)
	g.GET("/maxincrement", getMaxIncrement)
	g.GET("/maxstep", getMaxStep)
	g.GET("/position", getPosition)
	g.GET("/stepsize", getStepSize)
	g.GET("/tempcomp", getTempComp)
	g.GET("/tempcompavailable", getTempCompAvailable)
	g.GET("/temperature", getTemperature)

	// Focuser methods.
	g.PUT("/move", putMove)
	g.PUT("/halt", putHalt)
	g.PUT("/tempcomp", putTempComp)

	// Legacy command methods (not supported).
	g.PUT("/commandblind", alpaca.PutCommandBlind)
	g.PUT("/commandbool", alpaca.PutCommandBool)
	g.PUT("/commandstring", alpaca.PutCommandString)
	g.PUT("/action", alpaca.PutAction)
}
