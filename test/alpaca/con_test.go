//go:build integration

// CON — Connection, identity and availability.
package alpaca

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestIdentityVersionCapabilities(t *testing.T) {
	c := newTestClient(t)

	if got := mustInt(t, c, "interfaceversion"); got != interfaceVersion {
		t.Errorf("interfaceversion = %d, expected %d", got, interfaceVersion)
	}
	if got := mustInt(t, c, "alignmentmode"); got != 1 && got != 2 {
		t.Errorf("alignmentmode = %d, want algPolar(1) or algGermanPolar(2)", got)
	}
	if got := mustInt(t, c, "equatorialsystem"); got != equatorialSystem {
		t.Errorf("equatorialsystem = %d, expected %d", got, equatorialSystem)
	}

	// required capabilities: true (not skipped via CanX=false)
	for _, prop := range requiredCapabilities {
		if !mustBool(t, c, prop) {
			t.Errorf("required capability %s is false", prop)
		}
	}

	// move axis requires Axis (0/1)
	for _, axis := range []int{0, 1} {
		v, err := c.boolValue("canmoveaxis", url.Values{"Axis": {strconv.Itoa(axis)}})
		if err != nil {
			t.Fatalf("canmoveaxis(Axis=%d): %v", axis, err)
		}
		if !v {
			t.Errorf("canmoveaxis(Axis=%d) false", axis)
		}
	}

	// absent optionals: not advertised as present
	if mustBool(t, c, "canslewaltaz") {
		t.Error("canslewaltaz should be false")
	}
	if !mustBool(t, c, "cansync") {
		t.Error("cansync should be true")
	}
	if mustBool(t, c, "cansetpark") {
		t.Error("cansetpark should be false")
	}
	if mustBool(t, c, "cansetpierside") {
		t.Error("cansetpierside should be false")
	}

	// non-empty identity
	for _, name := range []string{"name", "description", "driverinfo", "driverversion"} {
		if mustString(t, c, name) == "" {
			t.Errorf("%s empty", name)
		}
	}

	if v, err := c.getValue("trackingrates", nil); err != nil {
		t.Fatal(err)
	} else if s := v.([]any); len(s) != 3 || asInt(s[0]) != 0 || asInt(s[1]) != 1 || asInt(s[2]) != 2 {
		t.Errorf("trackingrates = %v, expected [0 1 2]", v)
	}
}

func TestSlewSettleTimeHonest(t *testing.T) {
	c := newTestClient(t)
	r, err := c.put("slewsettletime", url.Values{"SlewSettleTime": {"5"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorNumber == 0 {
		t.Error("SlewSettleTime PUT accepted though unsupported")
	}
}

func TestConnectDisconnect(t *testing.T) {
	c := newTestClient(t)
	c.putOK(t, "connected", url.Values{"Connected": {"true"}}, nil)
	if !mustBool(t, c, "connected") {
		t.Error("connected not true after connect")
	}

	before := currentRadec(t, c)
	c.putOK(t, "connected", url.Values{"Connected": {"false"}}, nil)
	if mustBool(t, c, "connected") {
		t.Error("connected not false after disconnect")
	}

	// After an explicit Disconnect the logical intent is cleared (ALP20/R01):
	// operational reads and physical commands return NotConnected (1031), metadata
	// remains available, and the physical transport is not closed.
	if _, err := c.floatValue("rightascension", nil); err == nil {
		t.Error("rightascension should be rejected after disconnect")
	} else if de, ok := err.(*DeviceError); !ok || de.Number != 1031 {
		t.Errorf("rightascension error = %v, want NotConnected (1031)", err)
	}
	if r, err := c.put("abortslew", nil, nil); err != nil {
		t.Fatalf("abortslew: %v", err)
	} else if r.ErrorNumber != 1031 {
		t.Errorf("abortslew ErrorNumber=%d, want 1031 after disconnect", r.ErrorNumber)
	}
	if mustString(t, c, "name") == "" {
		t.Error("metadata name should remain available after disconnect")
	}

	// Reconnect restores operational access.
	c.putOK(t, "connected", url.Values{"Connected": {"true"}}, nil)
	if !mustBool(t, c, "connected") {
		t.Error("connected not true after reconnect")
	}
	after := currentRadec(t, c)
	if before.slewing || after.slewing {
		t.Error("connect/disconnect started motion")
	}
	if before.tracking || after.tracking {
		t.Error("connect/disconnect started tracking")
	}
}

func TestConnectIdempotent(t *testing.T) {
	c := newTestClient(t)
	for i := 0; i < 5; i++ {
		c.putOK(t, "connected", url.Values{"Connected": {"true"}}, nil)
		if !mustBool(t, c, "connected") {
			t.Fatal("connected not true")
		}
	}
	for i := 0; i < 3; i++ {
		c.putOK(t, "connected", url.Values{"Connected": {"false"}}, nil)
		if mustBool(t, c, "connected") {
			t.Fatal("connected not false")
		}
	}
	c.putOK(t, "connected", url.Values{"Connected": {"true"}}, nil)
	after := currentRadec(t, c)
	if after.slewing || after.tracking {
		t.Error("repeated connection started motion")
	}
}

func TestQueryDuringMotion(t *testing.T) {
	c := newTestClient(t)
	setupSiteTime(t, c)
	c.putOK(t, "slewtocoordinatesasync",
		url.Values{"RightAscension": {"6.0"}, "Declination": {"-60.0"}}, nil)
	waitSlewing(t, c)

	for i := 0; i < 5; i++ {
		if !mustBool(t, c, "slewing") {
			t.Fatal("the query announced a false end of slew")
		}
		if _, err := c.floatValue("rightascension", nil); err != nil {
			t.Fatal(err)
		}
	}
	c.putOK(t, "abortslew", nil, nil)
	waitNotSlewing(t, c)
	if mustBool(t, c, "slewing") {
		t.Error("slewing still true after abortslew")
	}
}

func TestDiscoverFromNewClient(t *testing.T) {
	c := newTestClient(t)

	// baseURL() is http://host:port — strip the scheme and port for discovery.
	hostPort := strings.TrimPrefix(baseURL(), "http://")
	host := hostPort
	expectedPort := 11111
	if i := strings.LastIndex(hostPort, ":"); i >= 0 {
		host = hostPort[:i]
		if p, err := strconv.Atoi(hostPort[i+1:]); err == nil {
			expectedPort = p
		}
	}

	disc := discover(t, host)
	port, ok := disc["AlpacaPort"].(float64)
	if !ok {
		t.Fatalf("discovery without AlpacaPort: %v", disc)
	}
	if int(port) != expectedPort {
		t.Fatalf("unexpected AlpacaPort: %v", port)
	}

	mgmt, err := c.management("configureddevices")
	if err != nil {
		t.Fatal(err)
	}
	devs, ok := mgmt.Value.([]any)
	if !ok || len(devs) != 4 {
		t.Fatalf("expected 4 devices, got %v", mgmt.Value)
	}

	want := map[string]string{
		"Telescope":           "NRM TELESCOPE",
		"Focuser":             "NRM FOCUSER",
		"ObservingConditions": "NRM WEATHER",
		"Switch":              "NRM SWITCH",
	}
	// The final owner-approved logical UniqueIDs (identity amendment, CP3).
	wantUniqueID := map[string]string{
		"Telescope":           "nrm-telescope",
		"Focuser":             "nrm-focuser",
		"ObservingConditions": "nrm-weather",
		"Switch":              "nrm-switch",
	}
	for _, d := range devs {
		dev, ok := d.(map[string]any)
		if !ok {
			t.Fatalf("device is not an object: %v", d)
		}
		typ, _ := dev["DeviceType"].(string)
		if asInt(dev["DeviceNumber"]) != deviceNumber {
			t.Errorf("%s DeviceNumber != %d", typ, deviceNumber)
		}
		if name, _ := dev["DeviceName"].(string); name != want[typ] {
			t.Errorf("%s DeviceName = %q, want %q", typ, name, want[typ])
		}
		if wantID, ok := wantUniqueID[typ]; ok {
			if id, _ := dev["UniqueID"].(string); id != wantID {
				t.Errorf("%s UniqueID = %q, want %q", typ, id, wantID)
			}
		}
	}
	if name, _ := disc["ServerName"].(string); name == "" {
		t.Errorf("discovery ServerName missing or empty: %v", disc["ServerName"])
	}
}

// TestOperationalPropertiesParseable reads every device-derived read-only
// property (state + config) and asserts each answers success with a correctly
// typed value. This is the Alpaca equivalent of the firmware's /api/status
// smoke test: the aggregate devicestate is covered in v4_test.go, and this
// covers the individual properties it omits (site, guide rates, sidereal time,
// UTC date, altitude/azimuth).
func TestOperationalPropertiesParseable(t *testing.T) {
	c := newTestClient(t)

	bools := []string{"slewing", "tracking", "atpark", "athome", "ispulseguiding"}
	floats := []string{
		"rightascension", "declination", "siderealtime",
		"altitude", "azimuth",
		"sitelatitude", "sitelongitude",
		"guideraterightascension", "guideratedeclination",
	}
	ints := []string{"sideofpier", "siteelevation"}
	strings := []string{"utcdate"}

	for _, name := range bools {
		if _, err := c.boolValue(name, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range floats {
		if _, err := c.floatValue(name, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range ints {
		if _, err := c.intValue(name, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range strings {
		if _, err := c.stringValue(name, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
