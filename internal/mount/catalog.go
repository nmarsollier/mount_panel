package mount

// AST06 — fixed bright-star catalog for focusing-target selection.
//
// Coordinates are ICRS J2000.0 (epoch J2000.0), sourced from SIMBAD and
// cross-referenced with the Yale Bright Star Catalogue / Hipparcos. RA is in
// decimal hours, DEC in decimal degrees, mag is apparent V. Proper motion
// (pmRA = mu_alpha*cos(delta), pmDec = mu_delta, in milliarcseconds per year)
// is recorded only for the nearby high-proper-motion stars where it is material
// over the catalogue's lifetime; the remaining stars have proper motion below a
// few hundred mas/yr and are treated as fixed (a sub-arcminute effect).
type catalogStar struct {
	name     string
	raJ2000  float64 // hours
	decJ2000 float64 // degrees
	mag      float64 // apparent V
	pmRA     float64 // mas/yr (mu_alpha*)
	pmDec    float64 // mas/yr
}

// brightStarCatalog is the AST06 catalog: 20 southern + 18 northern stars.
var brightStarCatalog = []catalogStar{
	// Southern celestial hemisphere.
	{"Ankaa", 0.43806944, -42.30600, 2.40, 0, 0},
	{"Diphda", 0.72649167, -17.98661, 2.04, 0, 0},
	{"Achernar", 1.62856944, -57.23675, 0.45, 0, 0},
	{"Rigel", 5.24229722, -8.20164, 0.13, 0, 0},
	{"Canopus", 6.39919722, -52.69567, -0.74, 0, 0},
	{"Sirius", 6.75247778, -16.71611, -1.46, -546.01, -1223.07},
	{"Adhara", 6.97709722, -28.97208, 1.50, 0, 0},
	{"Regor", 8.15888889, -47.33667, 1.83, 0, 0},
	{"Alphard", 9.45978889, -8.65861, 1.98, 0, 0},
	{"Acrux", 12.44330556, -63.09908, 0.76, 0, 0},
	{"Gacrux", 12.51943333, -57.11322, 1.64, 0, 0},
	{"Mimosa", 12.79535278, -59.68878, 1.25, 0, 0},
	{"Spica", 13.41988333, -11.16133, 0.97, 0, 0},
	{"Hadar", 14.06372500, -60.37303, 0.61, 0, 0},
	{"Rigil Kentaurus", 14.66013611, -60.83400, -0.27, -3608.00, 686.00},
	{"Antares", 16.49012778, -26.43200, 1.06, 0, 0},
	{"Shaula", 17.56014444, -37.10383, 1.62, 0, 0},
	{"Kaus Australis", 18.40286667, -34.38461, 1.85, 0, 0},
	{"Peacock", 20.42746111, -56.73508, 1.91, 0, 0},
	{"Fomalhaut", 22.96084722, -29.62225, 1.16, 329.22, -164.67},

	// Northern celestial hemisphere.
	{"Alpheratz", 0.13979444, 29.09044, 2.06, 0, 0},
	{"Hamal", 2.11955833, 23.46242, 2.00, 0, 0},
	{"Mirfak", 3.40538056, 49.86117, 1.79, 0, 0},
	{"Aldebaran", 4.59867778, 16.50931, 0.85, 0, 0},
	{"Capella", 5.27815556, 45.99800, 0.08, 0, 0},
	{"Betelgeuse", 5.91953056, 7.40706, 0.50, 0, 0},
	{"Castor", 7.57662778, 31.88828, 1.58, 0, 0},
	{"Procyon", 7.65503333, 5.22500, 0.34, -714.59, -1036.80},
	{"Pollux", 7.75526389, 28.02619, 1.14, 0, 0},
	{"Regulus", 10.13953056, 11.96719, 1.35, 0, 0},
	{"Dubhe", 11.06213056, 61.75103, 1.79, 0, 0},
	{"Denebola", 11.81766111, 14.57206, 2.14, 0, 0},
	{"Alioth", 12.90048611, 55.95983, 1.77, 0, 0},
	{"Arcturus", 14.26101944, 19.18242, -0.05, -1093.39, -2000.06},
	{"Vega", 18.61565000, 38.78369, 0.03, 200.94, 286.23},
	{"Altair", 19.84638889, 8.86833, 0.76, 536.23, 385.29},
	{"Deneb", 20.69053056, 45.28033, 1.25, 0, 0},
	{"Markab", 23.07934722, 15.20528, 2.49, 0, 0},
}
