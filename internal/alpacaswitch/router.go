package alpacaswitch

import (
	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
)

const switchDevice = "/api/v1/switch/0"

// Init registers the Switch V3 endpoints for device 0.
func Init(engine *gin.Engine) {
	g := engine.Group(switchDevice)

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
	g.PUT("/commandblind", alpaca.PutCommandBlind)
	g.PUT("/commandbool", alpaca.PutCommandBool)
	g.PUT("/commandstring", alpaca.PutCommandString)
	g.PUT("/action", alpaca.PutAction)

	// Switch endpoints.
	g.GET("/maxswitch", getMaxSwitch)
	g.GET("/canwrite", getCanWrite)
	g.GET("/getswitch", getSwitch)
	g.GET("/getswitchdescription", getSwitchDescription)
	g.GET("/getswitchname", getSwitchName)
	g.PUT("/setswitchname", setSwitchName)
	g.GET("/getswitchvalue", getSwitchValue)
	g.GET("/minswitchvalue", getMinSwitchValue)
	g.GET("/maxswitchvalue", getMaxSwitchValue)
	g.GET("/switchstep", getSwitchStep)
	g.PUT("/setswitch", setSwitch)
	g.PUT("/setswitchvalue", setSwitchValue)
	g.GET("/canasync", getCanAsync)
	g.PUT("/setasync", setAsync)
	g.PUT("/setasyncvalue", setAsyncValue)
	g.GET("/statechangecomplete", getStateChangeComplete)
	g.PUT("/cancelasync", cancelAsync)
}
