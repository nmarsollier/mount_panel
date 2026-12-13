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

func TestResponseDetailsState(t *testing.T) {
	out := &StateResponse{State: "tracking", TrackingMaintained: true, OperationID: 42, RaDeg: 12.5}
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
