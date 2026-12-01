package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func wifiSSIDElement(t *testing.T) *schema.Resource {
	t.Helper()
	elem, ok := New().ResourcesMap["synclayer_sxep200w"].Schema["wifi_ssid"].Elem.(*schema.Resource)
	if !ok {
		t.Fatal("wifi_ssid is not a list of objects")
	}
	return elem
}

func TestWifiSSIDIndexSchemaValidation(t *testing.T) {
	validate := wifiSSIDElement(t).Schema["index"].ValidateFunc
	if validate == nil {
		t.Fatal("index has no ValidateFunc")
	}

	for _, index := range []int{0, 1} {
		if _, errs := validate(index, "index"); len(errs) > 0 {
			t.Errorf("index %d should be accepted: %v", index, errs)
		}
	}
	if _, errs := validate(2, "index"); len(errs) == 0 {
		t.Error("index 2 should be refused by the schema")
	}
}

func TestWifiSSIDBandSchemaValidation(t *testing.T) {
	validate := wifiSSIDElement(t).Schema["band"].ValidateFunc
	if validate == nil {
		t.Fatal("band has no ValidateFunc")
	}
	for _, band := range []string{"2.4g", "5g"} {
		if _, errs := validate(band, "band"); len(errs) > 0 {
			t.Errorf("band %q should be accepted: %v", band, errs)
		}
	}
	for _, band := range []string{"6g", "2.4", "5GHz"} {
		if _, errs := validate(band, "band"); len(errs) == 0 {
			t.Errorf("band %q should be refused by the schema", band)
		}
	}
}

func TestWifiSSIDAccessControlRulesSchema(t *testing.T) {
	rules := wifiSSIDElement(t).Schema["access_control_rules"]

	// Addresses are hashed case-insensitively, so a lower-case configuration
	// matches the upper-case form the device reports.
	set := rules.Set
	if set == nil {
		t.Fatal("access_control_rules has no Set function")
	}
	if set("aa:bb:cc:dd:ee:01") != set("AA:BB:CC:DD:EE:01") {
		t.Error("MAC addresses should hash case-insensitively")
	}

	validate := rules.Elem.(*schema.Schema).ValidateFunc
	if validate == nil {
		t.Fatal("access_control_rules has no ValidateFunc")
	}
	for _, mac := range []string{"aa:bb:cc:dd:ee:01", "AA:BB:CC:DD:EE:01"} {
		if _, errs := validate(mac, "access_control_rules"); len(errs) > 0 {
			t.Errorf("%s should be accepted: %v", mac, errs)
		}
	}
	for _, mac := range []string{"nonsense", "aa:bb:cc:dd:ee", "aa:bb:cc:dd:ee:01:02"} {
		if _, errs := validate(mac, "access_control_rules"); len(errs) == 0 {
			t.Errorf("%s should be refused by the schema", mac)
		}
	}
}
