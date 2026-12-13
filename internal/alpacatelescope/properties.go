package alpacatelescope

import (
	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/nmarsollier/mount_panel/internal/mount"
)

func getAlignmentMode(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	// algGermanPolar (2) for a German equatorial (which flips at the meridian),
	// algPolar (1) for a fork.
	mode := 1
	if mount.Get().MeridianFlip() {
		mode = 2
	}
	alpaca.WriteInt(c, mode, cid, stx)
}

func getAltitude(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().Altitude()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

// getApertureArea is not implemented: Mount Panel controls the mount
// independently of the installed optical equipment, so no aperture value is
// known (ALP18). It returns PropertyNotImplemented, never a fictitious zero.
func getApertureArea(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "ApertureArea not implemented", cid, stx)
}

// getApertureDiameter is not implemented (see getApertureArea, ALP18).
func getApertureDiameter(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "ApertureDiameter not implemented", cid, stx)
}

func getAtHome(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().AtHome()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v, cid, stx)
}

func getAtPark(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().AtPark()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v, cid, stx)
}

func getAzimuth(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().Azimuth()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

func getDeclination(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().Declination()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

func getDeclinationRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteFloat(c, 0, cid, stx)
}

func getEquatorialSystem(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, 1, cid, stx)
}

// getFocalLength is not implemented (see getApertureArea, ALP18).
func getFocalLength(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteError(c, alpaca.ErrNotImplemented, "FocalLength not implemented", cid, stx)
}

func getGuideRateDeclination(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	alpaca.WriteFloat(c, mount.Get().GuideRateDec(), cid, stx)
}

func getGuideRateRightAscension(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	alpaca.WriteFloat(c, mount.Get().GuideRateRA(), cid, stx)
}

func getIsPulseGuiding(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().IsPulseGuiding()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v, cid, stx)
}

func getRightAscension(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().RightAscension()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

func getRightAscensionRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteFloat(c, 0, cid, stx)
}

func getSideOfPier(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().SideOfPier()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteInt(c, v, cid, stx)
}

func getSiderealTime(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().SiderealTime()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

func getSiteElevation(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	alpaca.WriteFloat(c, mount.Get().SiteElevation(), cid, stx)
}

func getSiteLatitude(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	alpaca.WriteFloat(c, mount.Get().SiteLatitude(), cid, stx)
}

func getSiteLongitude(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	alpaca.WriteFloat(c, mount.Get().SiteLongitude(), cid, stx)
}

func getSlewing(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().Slewing()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v, cid, stx)
}

func getSlewSettleTime(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, 0, cid, stx)
}

func getTargetDeclination(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	v, err := mount.Get().TargetDec()
	if err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

func getTargetRightAscension(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	v, err := mount.Get().TargetRA()
	if err != nil {
		alpaca.WriteError(c, mountErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteFloat(c, v, cid, stx)
}

func getTracking(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	v, err := mount.Get().Tracking()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteBool(c, v, cid, stx)
}

func getTrackingRate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteInt(c, mount.Get().SelectedTrackingRate(), cid, stx)
}

func getTrackingRates(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteValue(c, alpaca.RawJSON([]int{0, 1, 2}), cid, stx)
}

func getUTCDate(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	if rejectIfDisconnected(c, cid, stx) {
		return
	}
	alpaca.WriteString(c, mount.Get().UTCDate(), cid, stx)
}

func getAxisRates(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	m := mount.Get()

	// Axis 0 (primary) and 1 (secondary) share the firmware-derived range; axis 2
	// (tertiary) is a valid ASCOM axis but unsupported, so it returns an empty
	// collection. An invalid identifier is rejected (R01).
	axis, ok := parseAxis(c, cid, stx)
	if !ok {
		return
	}
	if axis == 2 {
		alpaca.WriteValue(c, []byte(`[]`), cid, stx)
		return
	}

	// Advertise the continuous MoveAxis limit [0, move_max], not the preset
	// ladder (E163).
	hi, err := m.MoveAxisMax()
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	// An empty AxisRates collection means MoveAxis is unsupported (ASCOM IAxisRates):
	// a zero static effective manual capability is unavailable, not a zero-rate stop.
	if hi <= 0 {
		alpaca.WriteValue(c, []byte(`[]`), cid, stx)
		return
	}
	alpaca.WriteValue(c, []byte(`[{"Minimum":0,"Maximum":`+strconv.FormatFloat(hi, 'f', -1, 64)+`}]`), cid, stx)
}

func getDoesRefraction(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()
	alpaca.WriteBool(c, false, cid, stx)
}

func getDestinationSideOfPier(c *gin.Context) {
	cid, stx := alpaca.ClientTransactionID(c), alpaca.NextServerTx()

	ra, okRa := alpaca.ParamFloat(c, "RightAscension")
	dec, okDec := alpaca.ParamFloat(c, "Declination")
	if !okRa || !okDec {
		alpaca.WriteError(c, alpaca.ErrInvalidValue, "Missing RightAscension or Declination", cid, stx)
		return
	}
	pier, err := mount.Get().DestinationSideOfPier(ra, dec)
	if err != nil {
		alpaca.WriteError(c, readErrorNumber(err), err.Error(), cid, stx)
		return
	}
	alpaca.WriteInt(c, pier, cid, stx)
}
