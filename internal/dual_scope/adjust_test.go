package dual_scope

import "testing"

func sampleCalibration() Calibration {
	return Calibration{
		Main:    Instrument{ProfileID: "pid-main", ProfileName: "Main Profile", CameraName: "MainCam"},
		Guide:   Instrument{ProfileID: "pid-guide", ProfileName: "Guide Profile", CameraName: "GuideCam"},
		Offset:  offsetEast(),
		ThetaM:  0,
		GuidePA: 0,
	}
}

func TestAdjustTarget(t *testing.T) {
	adj, err := AdjustTarget(sampleCalibration(), 30, 0, false)
	if err != nil {
		t.Fatalf("AdjustTarget: %v", err)
	}
	almostEqual(t, "adjusted ra", adj.AdjustedRA, 30.1, 1e-3)
	almostEqual(t, "adjusted dec", adj.AdjustedDec, 0, 1e-3)
	if adj.Flipped {
		t.Fatal("Flipped = true, want false")
	}
	if adj.OriginalRA != 30 || adj.OriginalDec != 0 {
		t.Fatalf("original = %v/%v, want 30/0", adj.OriginalRA, adj.OriginalDec)
	}
}

func TestAdjustTargetFlipped(t *testing.T) {
	adj, err := AdjustTarget(sampleCalibration(), 30, 0, true)
	if err != nil {
		t.Fatalf("AdjustTarget: %v", err)
	}
	almostEqual(t, "adjusted ra", adj.AdjustedRA, 29.9, 1e-3)
	if !adj.Flipped {
		t.Fatal("Flipped = false, want true")
	}
}

func TestAdjustTargetOutOfRange(t *testing.T) {
	if _, err := AdjustTarget(sampleCalibration(), 400, 0, false); err == nil {
		t.Fatal("AdjustTarget with out-of-range target succeeded, want error")
	}
}
