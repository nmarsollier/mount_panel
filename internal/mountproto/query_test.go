package mountproto

import (
	"strings"
	"testing"
)

// QUERY_SIDE regression cases, migrated from the JSON protocol to CSV. The
// firmware is the single source of truth for the pier-side prediction.

func TestDestinationSideOfPierEast(t *testing.T) {
	c, _ := newClient(t, "20,2,0,0\n")
	defer c.Close()

	resp, err := c.DestinationSideOfPier(12.5, -35.0)
	if err != nil {
		t.Fatalf("DestinationSideOfPier: %v", err)
	}
	if resp.Side != "east" {
		t.Fatalf("side = %q, want east", resp.Side)
	}
}

func TestDestinationSideOfPierWest(t *testing.T) {
	c, _ := newClient(t, "20,2,0,1\n")
	defer c.Close()

	resp, err := c.DestinationSideOfPier(12.5, -35.0)
	if err != nil {
		t.Fatalf("DestinationSideOfPier: %v", err)
	}
	if resp.Side != "west" {
		t.Fatalf("side = %q, want west", resp.Side)
	}
}

func TestDestinationSideOfPierUnreachable(t *testing.T) {
	c, _ := newClient(t, "20,2,11\n")
	defer c.Close()

	if _, err := c.DestinationSideOfPier(12.5, 60.0); err == nil {
		t.Fatal("expected an error for an unreachable destination")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultTargetUnreachable {
		t.Fatalf("want target_unreachable, got %v", err)
	}
}

func TestDestinationSideOfPierTimeNotSynced(t *testing.T) {
	c, _ := newClient(t, "20,2,10\n")
	defer c.Close()

	if _, err := c.DestinationSideOfPier(12.5, -35.0); err == nil {
		t.Fatal("expected an error without a valid clock")
	} else if pe, ok := err.(*Error); !ok || pe.Code != ResultTimeNotSynced {
		t.Fatalf("want time_not_synced, got %v", err)
	}
}

func TestDestinationSideOfPierMalformedResult(t *testing.T) {
	c, _ := newClient(t, "20,2,x\n")
	defer c.Close()

	if _, err := c.DestinationSideOfPier(12.5, -35.0); err == nil {
		t.Fatal("expected an error for a malformed result field")
	}
}

func TestDestinationSideOfPierUnknownSide(t *testing.T) {
	// QUERY_SIDE success only permits east(0)/west(1); "unknown"(2) is rejected.
	for _, side := range []string{"2", "9"} {
		c, _ := newClient(t, "20,2,0,"+side+"\n")
		if _, err := c.DestinationSideOfPier(12.5, -35.0); err == nil {
			t.Fatalf("unknown side %s accepted", side)
		}
		c.Close()
	}
}

func TestDestinationSideOfPierRequestFrame(t *testing.T) {
	c, p := newClient(t, "20,2,0,0\n")
	defer c.Close()

	if _, err := c.DestinationSideOfPier(12.5, -35.0); err != nil {
		t.Fatalf("DestinationSideOfPier: %v", err)
	}

	// The handshake consumed id 1; the query is the exact line for id 2.
	if got := p.sent(); !strings.HasSuffix(got, "20,2,12.5,-35\n") {
		t.Fatalf("request line %q does not end with the query frame", got)
	}
}
