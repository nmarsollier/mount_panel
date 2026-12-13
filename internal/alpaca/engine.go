package alpaca

import "github.com/gin-gonic/gin"

var engine *gin.Engine

// NewRouter builds a fresh Alpaca engine with the shared request-admission,
// event-recording and error-handling middleware. It does not mutate global GIN
// mode state. Router returns the process singleton built from it; tests build
// isolated engines with NewRouter to exercise the production routing and
// admission path without sharing the singleton.
func NewRouter() *gin.Engine {
	e := gin.New()
	// ALP02: paths are matched case-sensitively (RedirectFixedPath is false by
	// default, as the ASCOM spec requires lowercase paths); trailing-slash
	// redirects are disabled so a hardware-changing PUT is never redirected.
	e.RedirectTrailingSlash = false
	// ALP03: unsupported HTTP methods are reported distinctly instead of 404.
	e.HandleMethodNotAllowed = true
	e.Use(gin.Recovery())
	e.Use(admit())
	e.Use(Events())
	e.NoRoute(handleNoRoute)
	e.NoMethod(handleNoMethod)
	return e
}

// Router returns the singleton GIN engine. GIN's request logger and debug
// output are disabled; only Recovery (which logs panics) is kept.
func Router() *gin.Engine {
	if engine != nil {
		return engine
	}

	gin.SetMode(gin.ReleaseMode)
	engine = NewRouter()
	return engine
}
