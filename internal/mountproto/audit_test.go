package mountproto

import "testing"

// The mount command/response audit events carry their typed details (E202).
// These pure builders are the external audit contract the CSV migration must
// preserve.

func TestCommandDetailsTyped(t *testing.T) {
	lat := 1.5
	d := commandDetails("action", 7, ActionRequest{Action: "goto", Ra: &lat})
	if d.Family != "action" || d.MsgID != 7 || d.Action != "goto" {
		t.Fatalf("bad envelope: %+v", d)
	}
	if d.Ra == nil || *d.Ra != 1.5 {
		t.Fatalf("bad typed request field: %+v", d)
	}
}

func TestCommandDetailsBareFamily(t *testing.T) {
	d := commandDetails("state", 3, nil)
	if d.Family != "state" || d.MsgID != 3 || d.Action != "" || d.Ra != nil {
		t.Fatalf("bare family should carry only the envelope: %+v", d)
	}
}

func TestResponseDetailsTyped(t *testing.T) {
	out := &StateResponse{State: "tracking", Tracking: "sidereal", BootID: 42, RaSteps: 10,
		PositionUncertain: true, Microsteps: 128, GuideTruncated: true}
	d := responseDetails("state", 7, ResultOK, out)
	if !d.OK || d.Error != "" {
		t.Fatalf("bad envelope: %+v", d)
	}
	if d.State == nil || *d.State != "tracking" || d.RaSteps == nil || *d.RaSteps != 10 {
		t.Fatalf("bad typed response field: %+v", d)
	}
	if d.PositionUncertain == nil || !*d.PositionUncertain {
		t.Fatalf("position_uncertain not captured: %+v", d)
	}
	if d.Microsteps == nil || *d.Microsteps != 128 {
		t.Fatalf("microsteps not captured: %+v", d)
	}
	if d.GuideTruncated == nil || !*d.GuideTruncated {
		t.Fatalf("guide_truncated not captured: %+v", d)
	}
}

func TestResponseDetailsError(t *testing.T) {
	d := responseDetails("action", 7, ResultOutOfRange, nil)
	if d.OK || d.Error != "out_of_range" {
		t.Fatalf("bad error envelope: %+v", d)
	}
	if d.State != nil || d.RaSteps != nil {
		t.Fatalf("error response should carry no success fields: %+v", d)
	}
}
