//go:build integration

package cdc

import (
	"testing"

	"github.com/nmarsollier/mount_panel/internal/mountproto"
)

// TestHandshakeCaps verifies the production client's handshake and CAPS decode
// against the live firmware. Detect already performed the handshake; this confirms
// the decoded identity and the mechanical capability contract.
func TestHandshakeCaps(t *testing.T) {
	c := detectMount(t)
	ident := c.Identity()
	if ident.Proto != mountproto.ProtoVersion {
		t.Fatalf("proto = %d, want %d (mountproto.ProtoVersion)", ident.Proto, mountproto.ProtoVersion)
	}
	if ident.DeviceType != 0 {
		t.Fatalf("device_type = %d, want 0 (mount)", ident.DeviceType)
	}
	caps, err := c.Caps()
	if err != nil {
		t.Fatalf("CAPS: %v", err)
	}
	if caps.Name == "" {
		t.Fatal("empty capability name")
	}
	if caps.Caps.MaxSlewDps <= 0 || caps.Caps.MaxContinuousDps <= 0 {
		t.Fatalf("non-positive velocity ceilings: max_slew=%v max_continuous=%v",
			caps.Caps.MaxSlewDps, caps.Caps.MaxContinuousDps)
	}
	// Effective manual capability (CAPS field 15, MOUNT v5). The generic protocol
	// contract permits zero (manual capability unavailable) and bounds the field by
	// the continuous ceiling; the three current physical profiles all report the
	// profile-owned effective ceiling 2.0 deg/s (an independent expectation, not a
	// duplicated production parameter).
	if caps.Caps.MaxManualDps < 0 || caps.Caps.MaxManualDps > caps.Caps.MaxContinuousDps {
		t.Fatalf("inconsistent manual capability: manual=%v continuous=%v",
			caps.Caps.MaxManualDps, caps.Caps.MaxContinuousDps)
	}
	if caps.Caps.MaxManualDps != 2.0 {
		t.Fatalf("max_manual_dps = %v, want 2.0 for the current physical profiles", caps.Caps.MaxManualDps)
	}
	if caps.Caps.RaDefMin >= caps.Caps.RaDefMax || caps.Caps.DecDefMin >= caps.Caps.DecDefMax {
		t.Fatalf("invalid default limits: ra [%v,%v] dec [%v,%v]",
			caps.Caps.RaDefMin, caps.Caps.RaDefMax, caps.Caps.DecDefMin, caps.Caps.DecDefMax)
	}
}

// TestStateConfig verifies a fresh, uncached STATE and CONFIG_GET decode and their
// internal coherence (boot_id matches the handshake; limits are ordered).
func TestStateConfig(t *testing.T) {
	c := detectMount(t)
	s, err := c.State()
	if err != nil {
		t.Fatalf("STATE: %v", err)
	}
	if s.State == "" {
		t.Fatal("empty STATE")
	}
	if s.BootID != c.Identity().BootID {
		t.Fatalf("STATE boot_id %d != handshake boot_id %d", s.BootID, c.Identity().BootID)
	}
	cfg, err := c.ConfigGet()
	if err != nil {
		t.Fatalf("CONFIG_GET: %v", err)
	}
	if cfg.RaMin >= cfg.RaMax || cfg.DecMin >= cfg.DecMax {
		t.Fatalf("invalid limits: ra [%v,%v] dec [%v,%v]", cfg.RaMin, cfg.RaMax, cfg.DecMin, cfg.DecMax)
	}
}

// TestSessionReconnect verifies a DTR disconnect + reconnect re-establishes a
// working direct-client session with the SAME boot identity (a plain reconnect must
// not reboot the firmware). It exercises only the direct client's re-handshake — it
// does NOT establish the gateway mount model's session establishment or
// reconciliation, and is not by itself evidence for E487's gateway portion.
func TestSessionReconnect(t *testing.T) {
	c1 := detectMount(t)
	boot1 := c1.Identity().BootID
	c1.Close()

	c2 := detectMount(t)
	if boot2 := c2.Identity().BootID; boot2 != boot1 {
		t.Fatalf("boot_id changed %d → %d across a plain reconnect (firmware restarted, or a different device)", boot1, boot2)
	}
	if _, err := c2.State(); err != nil {
		t.Fatalf("STATE after reconnect: %v", err)
	}
}
