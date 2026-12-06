package ambaplaca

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

// writeEnvironmentError maps an environment read failure to Alpaca: an absent
// sensor is 1024 (not implemented), a broken serial link is 1027 (not
// connected).
func writeEnvironmentError(c *gin.Context, err error, cid, stx uint32) {
	if errors.Is(err, amb.ErrUnavailable) {
		alpaca.WriteError(c, alpaca.ErrNotImplemented, err.Error(), cid, stx)
		return
	}
	alpaca.WriteError(c, alpaca.ErrNotConnected, err.Error(), cid, stx)
}
