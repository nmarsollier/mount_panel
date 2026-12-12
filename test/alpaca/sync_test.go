//go:build integration

package alpaca

import (
	"net/url"
	"testing"
)

// AST01 — synchronization integration tests (live bridge + mount, owner-executed).
//
// These exercise the full path: HTTP → Alpaca handler → mount model → firmware STATE
// → synchronization establishment → corrected coordinate reporting → corrected GOTO.
// They reuse the existing live client/fixtures from setup_test.go and require a
// configured site and a stationary mount (tracking is disabled by newTestClient).

// TestSyncCapabilitiesLive verifies CanSync is advertised and CanSyncAltAz is not.
func TestSyncCapabilitiesLive(t *testing.T) {
	c := newTestClient(t)
	if !mustBool(t, c, "cansync") {
		t.Fatal("cansync not advertised")
	}
	if mustBool(t, c, "cansyncaltaz") {
		t.Fatal("cansyncaltaz unexpectedly advertised")
	}
}

// TestSyncToCoordinatesLive establishes a reference at a small offset from the
// current reported position and verifies corrected reporting (B01/B03).
func TestSyncToCoordinatesLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	raRef, decRef := smallOffset(ra0, dec0)

	c.putOK(t, "synctocoordinates",
		url.Values{"RightAscension": {fs(raRef)}, "Declination": {fs(decRef)}}, nil)

	ra := mustFloat(t, c, "rightascension")
	dec := mustFloat(t, c, "declination")
	assertAngularClose(t, ra, dec, raRef, decRef, 0.2, "corrected reporting after sync")
}

// TestSyncToTargetLive verifies SyncToTarget after configuring both target
// coordinates (B02/B04).
func TestSyncToTargetLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	raRef, decRef := smallOffset(ra0, dec0)

	c.putOK(t, "targetrightascension", url.Values{"TargetRightAscension": {fs(raRef)}}, nil)
	c.putOK(t, "targetdeclination", url.Values{"TargetDeclination": {fs(decRef)}}, nil)
	c.putOK(t, "synctotarget", nil, nil)

	ra := mustFloat(t, c, "rightascension")
	dec := mustFloat(t, c, "declination")
	assertAngularClose(t, ra, dec, raRef, decRef, 0.2, "synctotarget reporting")
}

// TestSyncReplacesReferenceLive verifies a second sync replaces the first (B05).
func TestSyncReplacesReferenceLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	ra1, dec1 := smallOffset(ra0, dec0)
	ra2 := mathMod(ra0+0.10, 24.0)
	dec2 := dec0 - 0.5
	if dec2 < -90 {
		dec2 = dec0 + 0.5
	}

	c.putOK(t, "synctocoordinates", url.Values{"RightAscension": {fs(ra1)}, "Declination": {fs(dec1)}}, nil)
	c.putOK(t, "synctocoordinates", url.Values{"RightAscension": {fs(ra2)}, "Declination": {fs(dec2)}}, nil)

	ra := mustFloat(t, c, "rightascension")
	dec := mustFloat(t, c, "declination")
	assertAngularClose(t, ra, dec, ra2, dec2, 0.2, "second sync replaces the first")
}

// TestSyncRejectedWhileParkedLive verifies a parked sync returns InvalidWhileParked
// (1032) (C09).
func TestSyncRejectedWhileParkedLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	c.putOK(t, "park", nil, nil)
	waitUntil(t, "parked", operationDeadline, func() (bool, error) { return c.boolValue("atpark", nil) })

	r, err := c.put("synctocoordinates",
		url.Values{"RightAscension": {"6"}, "Declination": {"-50"}}, nil)
	if err != nil {
		t.Fatalf("parked sync: %v", err)
	}
	if r.ErrorNumber != 1032 {
		t.Fatalf("parked sync ErrorNumber=%d, want 1032", r.ErrorNumber)
	}
}

// TestSyncPreservesTrackingLive verifies a sync during maintained tracking succeeds
// and tracking is not interrupted (C02/C03).
func TestSyncPreservesTrackingLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	c.putOK(t, "tracking", url.Values{"Tracking": {"true"}}, nil)
	waitTracking(t, c, true)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	raRef, decRef := smallOffset(ra0, dec0)

	c.putOK(t, "synctocoordinates",
		url.Values{"RightAscension": {fs(raRef)}, "Declination": {fs(decRef)}}, nil)

	if !mustBool(t, c, "tracking") {
		t.Fatal("sync interrupted maintained tracking")
	}
}

// smallOffset returns a reference a few arcminutes from the current position, kept in
// range, so the sync correction is small and never antipodal.
func smallOffset(ra0, dec0 float64) (raRef, decRef float64) {
	raRef = mathMod(ra0+0.05, 24.0)
	decRef = dec0 + 0.5
	if decRef > 90 {
		decRef = dec0 - 0.5
	}
	return raRef, decRef
}

// TestSyncCorrectedGotoLive verifies a GOTO to the synchronized reference arrives at
// the reference (the inverse correction cancels, so no net movement) (Priority 1).
func TestSyncCorrectedGotoLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	raRef, decRef := smallOffset(ra0, dec0)

	c.putOK(t, "synctocoordinates",
		url.Values{"RightAscension": {fs(raRef)}, "Declination": {fs(decRef)}}, nil)

	// GOTO to the synchronized reference.
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {fs(raRef)}, "Declination": {fs(decRef)}}, nil)
	waitNotSlewing(t, c)

	ra := mustFloat(t, c, "rightascension")
	dec := mustFloat(t, c, "declination")
	assertAngularClose(t, ra, dec, raRef, decRef, 0.5, "corrected goto to reference")
}

// TestSyncCorrectedGotoDifferentTargetLive verifies a GOTO to a different nearby
// target arrives at that target under an active correction (Priority 1).
func TestSyncCorrectedGotoDifferentTargetLive(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)

	ra0 := mustFloat(t, c, "rightascension")
	dec0 := mustFloat(t, c, "declination")
	raRef, decRef := smallOffset(ra0, dec0)
	// A nearby but different target.
	raTarget := mathMod(ra0+0.10, 24.0)
	decTarget := dec0 + 1.0
	if decTarget > 90 {
		decTarget = dec0 - 1.0
	}

	c.putOK(t, "synctocoordinates",
		url.Values{"RightAscension": {fs(raRef)}, "Declination": {fs(decRef)}}, nil)

	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {fs(raTarget)}, "Declination": {fs(decTarget)}}, nil)
	final := waitNotSlewing(t, c)
	assertAngularClose(t, final.ra, final.dec, raTarget, decTarget, 0.5, "corrected goto to different target")
}
