package sxep200w

import (
	"testing"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

func TestValidatePacketFilterOwnership(t *testing.T) {
	desired := []map[string]interface{}{{"family": "ipv4", "priority": 20}}
	existing := map[string]*synclayer.AccessControlRule{
		"ipv4/20": {Index: 20, Description: "someone else"},
	}

	if err := validatePacketFilterOwnership(desired, existing, map[string]bool{"ipv4/10": true}); err == nil {
		t.Error("a non-prior occupied priority must be refused")
	}
	if err := validatePacketFilterOwnership(desired, existing, map[string]bool{"ipv4/20": true}); err != nil {
		t.Errorf("a prior-owned priority must be accepted: %v", err)
	}
}
