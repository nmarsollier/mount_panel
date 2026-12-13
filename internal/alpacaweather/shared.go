package alpacaweather

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/amb"
)

// notImplemented answers NotImplemented for a standard property this driver
// does not expose.
func notImplemented(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Not implemented", cid, stx)
}

// writeEnvironmentError maps an environment read failure to Alpaca: an
// implemented sensor that is temporarily unavailable (absent or faulted) is a
// driver/hardware condition (0x500), never NotImplemented (ALP34) — the
// IObservingConditionsV2 measurement properties raise PropertyNotImplemented,
// NotConnected and DriverException, not InvalidOperation. A lost session,
// transport failure or plain disconnect is NotConnected (1031).
func writeEnvironmentError(c *gin.Context, err error, cid, stx uint32) {
	if errors.Is(err, amb.ErrUnavailable) {
		alpaca.WriteError(c, alpaca.ErrDriverError, err.Error(), cid, stx)
		return
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
}
