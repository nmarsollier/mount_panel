package mount

import (
	"math"
	"sort"
)

// BrightStar is a recommended focusing target for the UI.
type BrightStar struct {
	Name        string  `json:"name"`
	Ra          string  `json:"ra"`           // mean-of-date right ascension, "HH:MM:SS.ss"
	Dec         string  `json:"dec"`          // mean-of-date declination, "±DD:MM:SS.ss"
	Mag         float64 `json:"mag"`          // apparent V magnitude
	Alt         float64 `json:"alt"`          // altitude, degrees
	Side        string  `json:"side"`         // "E" (east of meridian) or "W" (west)
	RaJ2000Deg  float64 `json:"ra_j2000_deg"` // J2000 right ascension, decimal degrees
	DecJ2000Deg float64 `json:"dec_j2000_deg"` // J2000 declination, decimal degrees
}

// brightStarsMinAltitude is the minimum geometric altitude (degrees) a star
// must clear to be recommended.
const brightStarsMinAltitude = 30.0

// precessJ2000ToDate applies proper motion and precession to a J2000 ICRS
// position, returning the mean-of-date equatorial position (RA hours, DEC
// degrees) at the fractional unix instant. The precession is the IAU 1976
// approximation (Meeus, Astronomical Algorithms ch. 21); nutation is omitted
// (a sub-arcminute effect, negligible for target selection).
func precessJ2000ToDate(ra0Hours, dec0Deg, pmRA, pmDec, unixSeconds float64) (float64, float64) {
	T := (julianDate(unixSeconds) - 2451545.0) / 36525.0 // Julian centuries since J2000
	years := T * 100.0

	// Proper motion, milliarcseconds/year -> degrees.
	dec := dec0Deg + pmDec*years/3.6e6
	cosDec := math.Cos(dec0Deg * math.Pi / 180.0)
	ra := ra0Hours*15.0 + pmRA*years/3.6e6/cosDec

	// IAU 1976 precession angles (arcseconds -> radians).
	zeta := (2306.2181*T + 0.30188*T*T + 0.017998*T*T*T) * arcsecToRad
	z := (2306.2181*T + 1.09468*T*T + 0.018203*T*T*T) * arcsecToRad
	theta := (2004.3109*T - 0.42665*T*T - 0.041833*T*T*T) * arcsecToRad

	ra0 := ra * math.Pi / 180.0
	dec0 := dec * math.Pi / 180.0
	a := math.Cos(dec0) * math.Sin(ra0+zeta)
	b := math.Cos(theta)*math.Cos(dec0)*math.Cos(ra0+zeta) - math.Sin(theta)*math.Sin(dec0)
	c := math.Sin(theta)*math.Cos(dec0)*math.Cos(ra0+zeta) + math.Cos(theta)*math.Sin(dec0)

	raDate := math.Atan2(a, b) + z
	decDate := math.Asin(c)
	return normalizeHours(raDate * 180.0 / math.Pi / 15.0), decDate * 180.0 / math.Pi
}

// arcsecToRad converts one arcsecond to radians.
const arcsecToRad = math.Pi / (180.0 * 3600.0)

// signedHourAngle returns the hour angle (LST - RA) normalized to the signed
// interval [-12, 12) hours: negative is east of the meridian, positive is west.
func signedHourAngle(lst, raHours float64) float64 {
	ha := math.Mod(lst-raHours, 24.0)
	if ha >= 12.0 {
		ha -= 24.0
	}
	if ha < -12.0 {
		ha += 24.0
	}
	return ha
}

// polarDistanceDeg is the angular distance (degrees) from a mean-of-date
// declination to the celestial pole of the observer's hemisphere, or to the
// nearest celestial pole at the equator. It is the primary ordering key for the
// polar-alignment focusing workflow (NINA01).
func polarDistanceDeg(latDeg, decDeg float64) float64 {
	if latDeg > 0 {
		return 90.0 - decDeg // north celestial pole
	}
	if latDeg < 0 {
		return 90.0 + decDeg // south celestial pole
	}
	return 90.0 - math.Abs(decDeg) // equator: nearest celestial pole
}

// BrightStars returns the bright-star catalog filtered to the configured site
// and ordered by polar proximity for the polar-alignment focusing workflow
// (NINA01). An unconfigured site returns an error; an empty list means no
// catalog star is currently above the altitude threshold. Selecting a star never
// initiates motion; the list is read-only and derives from the gateway-owned
// site and time authority.
func (m *Mount) BrightStars() ([]BrightStar, error) {
	astro := m.captureAstro()
	if !astro.siteSet {
		return nil, ErrSiteNotConfigured
	}
	return recommendBrightStars(astro.site.lat, astro.site.lon, astro.site.unixSec), nil
}

// recommendBrightStars computes the AST06 recommendations for a site latitude,
// longitude and fractional unix instant. Pure: no Mount state, one time snapshot.
// Ordering (NINA01): polar angular distance ascending, then magnitude ascending,
// then altitude descending, then stable catalog order. The J2000 catalog
// coordinates are carried alongside the mean-of-date strings for the N.I.N.A.
// framing integration.
func recommendBrightStars(lat, lon, unix float64) []BrightStar {
	lst := lstHours(lon, unix)

	type scored struct {
		s        BrightStar
		polar    float64
		mag, alt float64
		order    int
	}

	var out []scored
	for i, st := range brightStarCatalog {
		ra, dec := precessJ2000ToDate(st.raJ2000, st.decJ2000, st.pmRA, st.pmDec, unix)
		alt, _ := horizontal(ra, dec, lat, lst)
		if alt < brightStarsMinAltitude {
			continue
		}
		ha := signedHourAngle(lst, ra)
		side := "W"
		if ha < 0 {
			side = "E"
		}
		out = append(out, scored{
			s: BrightStar{
				Name:        st.name,
				Ra:          formatHours(ra),
				Dec:         formatDec(dec),
				Mag:         st.mag,
				Alt:         alt,
				Side:        side,
				RaJ2000Deg:  st.raJ2000 * 15.0,
				DecJ2000Deg: st.decJ2000,
			},
			polar: polarDistanceDeg(lat, dec),
			mag:   st.mag,
			alt:   alt,
			order: i,
		})
	}

	sort.SliceStable(out, func(a, b int) bool {
		if out[a].polar != out[b].polar {
			return out[a].polar < out[b].polar // nearest the pole first
		}
		if out[a].mag != out[b].mag {
			return out[a].mag < out[b].mag // brighter first
		}
		if out[a].alt != out[b].alt {
			return out[a].alt > out[b].alt // higher first
		}
		return out[a].order < out[b].order
	})

	result := make([]BrightStar, len(out))
	for i := range out {
		result[i] = out[i].s
	}
	return result
}
