package alpacatelescope

import (
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"math"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

// putTracking enables (sidereal) or disables tracking.
func putTracking(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	enabled, ok := alpaca.ParamBool(c, "Tracking")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid Tracking", cid, stx)
		return
	}
	if err := mount.Get().SetTracking(enabled); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putTrackingRate sets the tracking rate (0 sidereal, 1 lunar, 2 solar).
func putTrackingRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	rate, ok := alpaca.ParamInt(c, "TrackingRate")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing TrackingRate", cid, stx)
		return
	}
	// Supported DriveRates are 0 (sidereal), 1 (lunar) and 2 (solar); an invalid
	// value must never silently select sidereal (ALP14).
	if rate < 0 || rate > 2 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "TrackingRate out of range (0-2)", cid, stx)
		return
	}
	if err := mount.Get().SetTrackingRate(rate); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putUTCDate sets the mount clock from an ISO 8601 string.
func putUTCDate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	val := alpaca.Param(c, "UTCDate")
	if val == "" {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing UTCDate", cid, stx)
		return
	}
	if err := mount.Get().SetUTCDate(val); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSiteLatitude updates and persists the site latitude.
func putSiteLatitude(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	v, ok := alpaca.ParamFloat(c, "SiteLatitude")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing SiteLatitude", cid, stx)
		return
	}
	if err := mount.Get().SetSiteLatitude(v); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSiteLongitude updates and persists the site longitude.
func putSiteLongitude(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	v, ok := alpaca.ParamFloat(c, "SiteLongitude")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing SiteLongitude", cid, stx)
		return
	}
	if err := mount.Get().SetSiteLongitude(v); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSiteElevation updates and persists the site elevation (metres, real-valued).
func putSiteElevation(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	v, ok := alpaca.ParamFloat(c, "SiteElevation")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing SiteElevation", cid, stx)
		return
	}
	if err := mount.Get().SetSiteElevation(v); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putTargetRightAscension stores the target right ascension for later slew.
func putTargetRightAscension(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	v, ok := alpaca.ParamFloat(c, "TargetRightAscension")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing TargetRightAscension", cid, stx)
		return
	}
	if err := mount.Get().SetTargetRA(v); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putTargetDeclination stores the target declination for later slew.
func putTargetDeclination(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	v, ok := alpaca.ParamFloat(c, "TargetDeclination")
	if !ok {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing TargetDeclination", cid, stx)
		return
	}
	if err := mount.Get().SetTargetDec(v); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putSideOfPier is read-only on this mount.
func putSideOfPier(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "SideOfPier is read-only", cid, stx)
}

// putSlewSettleTime is not supported on this mount.
func putSlewSettleTime(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "SlewSettleTime is not supported", cid, stx)
}

// putDeclinationRate is managed internally.
func putDeclinationRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Not implemented", cid, stx)
}

// putRightAscensionRate is managed internally.
func putRightAscensionRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "Not implemented", cid, stx)
}

// putGuideRateDeclination sets the DEC guide rate in deg/s (0-1).
func putGuideRateDeclination(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	val, present := alpaca.ParamRaw(c, "GuideRateDeclination")
	if !present {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing GuideRateDeclination", cid, stx)
		return
	}
	rate, err := strconv.ParseFloat(val, 64)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid GuideRateDeclination", cid, stx)
		return
	}
	if rate < 0 || rate > 1 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "GuideRateDeclination out of range (0-1 deg/s)", cid, stx)
		return
	}
	if err := mount.Get().SetGuideRateDec(rate); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}

// putGuideRateRightAscension sets the RA guide rate in deg/s (0-1).
func putGuideRateRightAscension(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}

	val, present := alpaca.ParamRaw(c, "GuideRateRightAscension")
	if !present {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing GuideRateRightAscension", cid, stx)
		return
	}
	rate, err := strconv.ParseFloat(val, 64)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Invalid GuideRateRightAscension", cid, stx)
		return
	}
	if rate < 0 || rate > 1 {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "GuideRateRightAscension out of range (0-1 deg/s)", cid, stx)
		return
	}
	if err := mount.Get().SetGuideRateRA(rate); err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteOK(c, cid, stx)
}
