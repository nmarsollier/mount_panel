package mountproto

import (
	"testing"

	"github.com/nmarsollier/mount_panel/internal/database"
)

func TestCommandFamily(t *testing.T) {
	cases := map[uint32]string{
		CmdCaps:          "capabilities",
		CmdState:         "state",
		CmdConfigGet:     "config",
		CmdConfigLimits:  "config",
		CmdSlewTo:        "action",
		CmdTracking:      "control",
		CmdTrackingStop:  "control",
		CmdMoveAxis:      "control",
		CmdMoveAxisRenew: "control",
		CmdPulseGuide:    "action",
		CmdStop:          "action",
		CmdSetHome:       "action",
		CmdPark:          "action",
		CmdReset:         "action",
		CmdSelectConfig:  "config",
		CmdPecConfig:     "config",
		CmdPecEnable:     "control",
	}
	for cmd, want := range cases {
		if got := commandFamily[cmd]; got != want {
			t.Fatalf("commandFamily[%d] = %q, want %q", cmd, got, want)
		}
	}
}

func TestCommandDetailsCarriesPayload(t *testing.T) {
	ra := 90.0
	payload := &database.MountCommand{RaDeg: &ra}
	got := commandDetails("action", 7, payload)
	if got.Family != "action" || got.MsgID != 7 || got.RaDeg == nil || *got.RaDeg != 90 {
		t.Fatalf("bad command details: %+v", got)
	}
}

func TestCommandDetailsBareFamily(t *testing.T) {
	d := commandDetails("state", 3, nil)
	if d.Family != "state" || d.MsgID != 3 || d.RaDeg != nil || d.RaAuthID != nil {
		t.Fatalf("bare family should carry only the envelope: %+v", d)
	}
}

func TestCommandDetailsCarriesPolicy(t *testing.T) {
	policy := uint32(1)
	payload := &database.MountCommand{Policy: &policy}
	got := commandDetails("config", 7, payload)
	if got.Family != "config" || got.MsgID != 7 || got.Policy == nil || *got.Policy != 1 {
		t.Fatalf("bad select_config command details: %+v", got)
	}
}

func TestCommandDetailsCarriesPecModel(t *testing.T) {
	gain := 0.5
	count := uint32(1)
	payload := &database.MountCommand{PecGain: &gain, PecCount: &count}
	got := commandDetails("config", 9, payload)
	if got.Family != "config" || got.MsgID != 9 || got.PecGain == nil || *got.PecGain != 0.5 ||
		got.PecCount == nil || *got.PecCount != 1 {
		t.Fatalf("bad pec_config command details: %+v", got)
	}
}

func TestResponseDetailsState(t *testing.T) {
	out := &StateResponse{
		State:              "tracking",
		TrackingMaintained: true,
		OperationID:        42,
		RaDeg:              12.5,
		BootID:             9999,
		SelectedPolicy:     "high",
		ActiveConfig:       "fine",
		RaLimitedDps:       0.004,
		RaExecDps:          0.0035,
		PecActive:          true,
		PecVelocityDps:     0.001,
	}
	got := responseDetails("state", 7, ResultOK, out)
	if !got.OK || got.Error != "" || got.State == nil || *got.State != "tracking" {
		t.Fatalf("bad envelope: %+v", got)
	}
	if got.TrackingMaintained == nil || !*got.TrackingMaintained {
		t.Fatalf("tracking_maintained not captured: %+v", got)
	}
	if got.OperationID == nil || *got.OperationID != 42 {
		t.Fatalf("operation_id not captured: %+v", got)
	}
	if got.SelectedPolicy == nil || *got.SelectedPolicy != "high" {
		t.Fatalf("selected_policy not captured: %+v", got)
	}
	if got.ActiveConfig == nil || *got.ActiveConfig != "fine" {
		t.Fatalf("active_config not captured: %+v", got)
	}
	if got.RaLimitedDps == nil || *got.RaLimitedDps != 0.004 {
		t.Fatalf("ra_limited_dps not captured: %+v", got)
	}
	if got.RaExecDps == nil || *got.RaExecDps != 0.0035 {
		t.Fatalf("ra_exec_dps not captured: %+v", got)
	}
	if got.BootID == nil || *got.BootID != "9999" {
		t.Fatalf("state boot_id not captured: %+v", got)
	}
	if got.PecActive == nil || !*got.PecActive {
		t.Fatalf("pec_active not captured: %+v", got)
	}
	if got.PecVelocityDps == nil || *got.PecVelocityDps != 0.001 {
		t.Fatalf("pec_velocity_dps not captured: %+v", got)
	}
}

func TestResponseDetailsError(t *testing.T) {
	d := responseDetails("action", 7, ResultInvalidState, nil)
	if d.OK || d.Error != "invalid_state" {
		t.Fatalf("bad error envelope: %+v", d)
	}
	if d.State != nil || d.OperationID != nil {
		t.Fatalf("error response should carry no success fields: %+v", d)
	}
}
