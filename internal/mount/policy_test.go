package mount

import "testing"

// TestSelectPolicyIssuesSelectConfig verifies SelectPolicy serializes the startup
// policy as the SELECT_CONFIG command (18) and returns success on acknowledgment.
func TestSelectPolicyIssuesSelectConfig(t *testing.T) {
	m, p := newCacheMount(t, "18,1,0\n")
	if err := m.SelectPolicy(PolicyHigh); err != nil {
		t.Fatalf("SelectPolicy: %v", err)
	}
	if got := p.sent(); got != "18,1,1\n" {
		t.Fatalf("wire = %q, want 18,1,1", got)
	}
}

// TestSelectPolicyFine verifies PolicyFine serializes the 0 policy value.
func TestSelectPolicyFine(t *testing.T) {
	m, p := newCacheMount(t, "18,1,0\n")
	if err := m.SelectPolicy(PolicyFine); err != nil {
		t.Fatalf("SelectPolicy: %v", err)
	}
	if got := p.sent(); got != "18,1,0\n" {
		t.Fatalf("wire = %q, want 18,1,0", got)
	}
}

// TestSelectPolicyInvalidPolicy verifies a policy outside 0..1 is rejected locally
// without touching the wire (the firmware never sees the malformed request).
func TestSelectPolicyInvalidPolicy(t *testing.T) {
	m, p := newCacheMount(t)
	if err := m.SelectPolicy(2); err == nil {
		t.Fatal("policy 2 accepted")
	}
	if got := p.sent(); got != "" {
		t.Fatalf("wire = %q, want no command", got)
	}
}
