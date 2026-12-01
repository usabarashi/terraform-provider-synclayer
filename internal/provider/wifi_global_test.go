package provider

import (
	"fmt"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestWifiGlobalMeshModeSchemaValidation(t *testing.T) {
	validate := New().ResourcesMap["synclayer_sxep200w"].Schema["wifi_global_mesh_mode"].ValidateFunc
	if validate == nil {
		t.Fatal("wifi_global_mesh_mode has no ValidateFunc")
	}

	for _, mode := range []int{0, 2, 3} {
		if _, errs := validate(mode, "wifi_global_mesh_mode"); len(errs) > 0 {
			t.Errorf("mesh mode %d should be accepted: %v", mode, errs)
		}
	}
	for _, mode := range []int{1, 4} {
		if _, errs := validate(mode, "wifi_global_mesh_mode"); len(errs) == 0 {
			t.Errorf("mesh mode %d should be refused by the schema", mode)
		}
	}
}

func TestWifiGlobalLifecycle(t *testing.T) {
	f := newWifiFake()
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	checkGlobal := func(wpsActive bool, meshMode int, meshBand string) resource.TestCheckFunc {
		return func(_ *terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.wpsActive != wpsActive {
				return fmt.Errorf("device WPS active = %v, want %v", f.wpsActive, wpsActive)
			}
			if f.meshMode != meshMode {
				return fmt.Errorf("device mesh mode = %d, want %d", f.meshMode, meshMode)
			}
			if f.meshBand != meshBand {
				return fmt.Errorf("device mesh backhaul band = %q, want %q", f.meshBand, meshBand)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		CheckDestroy: func(_ *terraform.State) error {
			// Neither setting can be removed, and destroy does not write.
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.wpsActive {
				return fmt.Errorf("destroy disabled WPS")
			}
			if f.meshMode != 3 {
				return fmt.Errorf("mesh mode = %d after destroy, want 3", f.meshMode)
			}
			if f.wpsPIN != "00000000" {
				return fmt.Errorf("WPS PIN changed on destroy: %q", f.wpsPIN)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// Only WPS is declared: mesh keeps its device value.
				Config: `
resource "synclayer_sxep200w" "t" {
  wifi_global_wps_active = false
}`,
				Check: checkGlobal(false, 0, ""),
			},
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  wifi_global_wps_active         = true
  wifi_global_mesh_mode          = 3
  wifi_global_mesh_backhaul_band = "6"
}`,
				Check: checkGlobal(true, 3, "6"),
			},
			{
				ResourceName:      "synclayer_sxep200w.t",
				ImportState:       true,
				ImportStateIdFunc: importStateID,
				ImportStateVerify: true,
			},
		},
	})
}

func TestWifiGlobalPartialFailureKeepsState(t *testing.T) {
	// A failed second write must keep the resource in state so the first setting
	// is not orphaned.
	f := newWifiFake()
	f.wpsActive = false
	f.failMeshWrite = true
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		CheckDestroy: func(s *terraform.State) error {
			if _, ok := s.RootModule().Resources["synclayer_sxep200w.t"]; !ok {
				return fmt.Errorf("the failed create did not retain the resource in state")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: `
data "synclayer_sxep200w_system" "state_guard" {}

resource "synclayer_sxep200w" "t" {
  wifi_global_wps_active = true
  wifi_global_mesh_mode  = 3
}`,
				ExpectError: regexp.MustCompile("simulated failure"),
			},
		},
	})

	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.wpsActive {
		t.Error("WPS was switched off by the teardown: destroy must not write")
	}
}
