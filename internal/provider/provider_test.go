package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestProviderInternalValidate(t *testing.T) {
	if err := New().InternalValidate(); err != nil {
		t.Fatalf("provider schema is invalid: %v", err)
	}
}

// TestProviderExposesOneManagedResource guards the shape of the provider: the
// device is managed as one resource, and the read-only system view is the only
// data source.
func TestProviderExposesOneManagedResource(t *testing.T) {
	p := New()

	if len(p.ResourcesMap) != 1 {
		names := make([]string, 0, len(p.ResourcesMap))
		for name := range p.ResourcesMap {
			names = append(names, name)
		}
		t.Fatalf("provider exposes %d resources (%v), want exactly one", len(p.ResourcesMap), names)
	}
	if _, ok := p.ResourcesMap["synclayer_sxep200w"]; !ok {
		t.Fatalf("the managed resource is not named synclayer_sxep200w: %v", p.ResourcesMap)
	}
	if len(p.DataSourcesMap) != 1 {
		t.Fatalf("provider exposes %d data sources, want one", len(p.DataSourcesMap))
	}
	if _, ok := p.DataSourcesMap["synclayer_sxep200w_system"]; !ok {
		t.Fatalf("the system data source is missing: %v", p.DataSourcesMap)
	}
}

func TestUnifiedResourceSchema(t *testing.T) {
	r := New().ResourcesMap["synclayer_sxep200w"]

	// Collections are nested blocks: an entry that is no longer written is no
	// longer managed, and the list holds exactly what the configuration names.
	for _, name := range []string{
		"wifi_radio", "wifi_ssid", "port_forwarding", "static_route",
		"static_route_ipv6", "reserved_ip", "packet_filtering", "port_triggering",
	} {
		field, ok := r.Schema[name]
		if !ok {
			t.Errorf("%s is missing", name)
			continue
		}
		if field.Type != schema.TypeList || field.Optional == false || field.Computed {
			t.Errorf("%s must be an optional list block, got type %v optional=%v computed=%v", name, field.Type, field.Optional, field.Computed)
		}
		if _, ok := field.Elem.(*schema.Resource); !ok {
			t.Errorf("%s must be a list of objects", name)
		}
	}

	for _, name := range []string{
		"wifi_global_wps_active", "lan_dhcp_active", "network_option_multicast",
		"firewall_ipv4_active", "upnp_active", "ddns_active", "dmz_active",
		"eco_mode_active", "datetime_ntp_active",
	} {
		if _, ok := r.Schema[name]; !ok {
			t.Errorf("%s is missing", name)
		}
	}
}

// importStateID returns the id the resource holds in state, so an import test
// compares the imported object with the one the previous step created. The
// provider keeps the id it was given, and Create records the device base URL.
func importStateID(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources["synclayer_sxep200w.t"]
	if !ok {
		return "", fmt.Errorf("synclayer_sxep200w.t is not in state")
	}
	return rs.Primary.ID, nil
}

func TestReservedIPMacDiffSuppression(t *testing.T) {
	elem := New().ResourcesMap["synclayer_sxep200w"].Schema["reserved_ip"].Elem.(*schema.Resource)
	suppress := elem.Schema["mac_address"].DiffSuppressFunc
	if suppress == nil {
		t.Fatal("mac_address has no DiffSuppressFunc")
	}
	if !suppress("reserved_ip.0.mac_address", "AA:BB:CC:DD:EE:FF", "aa:bb:cc:dd:ee:ff", nil) {
		t.Fatal("a case-only MAC change should be suppressed")
	}
	if suppress("reserved_ip.0.mac_address", "AA:BB:CC:DD:EE:FF", "AA:BB:CC:DD:EE:00", nil) {
		t.Fatal("a different MAC address must not be suppressed")
	}
}
