package provider

import (
	"context"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

// TestPacketFilteringRefusesOccupiedPriority pins the one behaviour that
// protects the device's own rules: the device would happily replace whatever
// sits at a priority, so the provider has to refuse.
func TestPacketFilteringRefusesOccupiedPriority(t *testing.T) {
	f := newAdvancedFake()
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		Steps: []resource.TestStep{
			{
				// The fake starts with a rule at priority 1.
				Config: `
resource "synclayer_sxep200w" "t" {
  packet_filtering {
    family      = "ipv4"
    priority    = 1
    filter_type = "deny"
    protocol    = "tcp"
  }
}`,
				ExpectError: regexp.MustCompile("is already used"),
			},
		},
	})

	if n := f.eventCount("access_control_create"); n != 0 {
		t.Errorf("a rule was written over an occupied priority: %d create(s)", n)
	}
	if len(f.acRules["ipv4"]) != 1 || f.acRules["ipv4"][0].Dest.StartPort != 137 {
		t.Errorf("the existing rule was disturbed: %+v", f.acRules["ipv4"])
	}
}

func TestPacketFilteringLifecycle(t *testing.T) {
	f := newAdvancedFake()
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	find := func(index int) *struct {
		FilterType string
		StartPort  int
	} {
		for _, r := range f.acRules["ipv4"] {
			if r.Index == index {
				return &struct {
					FilterType string
					StartPort  int
				}{r.FilterType, r.Dest.StartPort}
			}
		}
		return nil
	}

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		CheckDestroy: func(_ *terraform.State) error {
			// The only rule left is the device's own default.
			if len(f.acRules["ipv4"]) != 1 {
				return fmt.Errorf("destroy left rules behind: %+v", f.acRules["ipv4"])
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  packet_filtering {
    family      = "ipv4"
    priority    = 20
    filter_type = "deny"
    protocol    = "udp"
    description = "block the test port"

    src_type       = "any"
    src_ip_address = "0.0.0.0"
    src_start_port = 1
    src_end_port   = 1

    dest_type       = "any"
    dest_ip_address = "0.0.0.0"
    dest_start_port = 59999
    dest_end_port   = 59999
  }
}`,
				Check: func(_ *terraform.State) error {
					got := find(20)
					if got == nil {
						return fmt.Errorf("the rule was not created: %+v", f.acRules["ipv4"])
					}
					if got.FilterType != "deny" || got.StartPort != 59999 {
						return fmt.Errorf("rule 20 = %+v", *got)
					}
					return nil
				},
			},
			{
				// An update stays at its priority: the device updates in place.
				Config: `
resource "synclayer_sxep200w" "t" {
  packet_filtering {
    family      = "ipv4"
    priority    = 20
    filter_type = "allow"
    protocol    = "tcp"
    description = "block the test port"

    src_type       = "any"
    src_ip_address = "0.0.0.0"
    src_start_port = 1
    src_end_port   = 1

    dest_type       = "any"
    dest_ip_address = "0.0.0.0"
    dest_start_port = 59998
    dest_end_port   = 59998
  }
}`,
				Check: func(_ *terraform.State) error {
					got := find(20)
					if got == nil {
						return fmt.Errorf("the rule disappeared on update: %+v", f.acRules["ipv4"])
					}
					if got.FilterType != "allow" || got.StartPort != 59998 {
						return fmt.Errorf("rule 20 after update = %+v", *got)
					}
					if len(f.acRules["ipv4"]) != 2 {
						return fmt.Errorf("the update moved the rule: %+v", f.acRules["ipv4"])
					}
					return nil
				},
			},
			{
				// Removing the block removes the rule this resource manages.
				Config: `
resource "synclayer_sxep200w" "t" {
}`,
				Check: func(_ *terraform.State) error {
					if find(20) != nil {
						return fmt.Errorf("the managed rule was not removed: %+v", f.acRules["ipv4"])
					}
					if len(f.acRules["ipv4"]) != 1 {
						return fmt.Errorf("the device's default rule was disturbed: %+v", f.acRules["ipv4"])
					}
					return nil
				},
			},
		},
	})
}

func TestPortTriggeringLifecycle(t *testing.T) {
	f := newAdvancedFake()
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		CheckDestroy: func(_ *terraform.State) error {
			if len(f.triggers) != 0 {
				return fmt.Errorf("destroy left rules behind: %+v", f.triggers)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  port_triggering {
    description = "game"

    triggered_protocol    = "tcp"
    triggered_start_range = 59998
    triggered_end_range   = 59998

    forwarded_protocol    = "tcp"
    forwarded_start_range = 59997
    forwarded_end_range   = 59997
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.triggers) != 1 {
						return fmt.Errorf("rules = %d, want 1", len(f.triggers))
					}
					got := f.triggers[0]
					if got.Triggered.StartRange != 59998 || got.Forwarded.EndRange != 59997 {
						return fmt.Errorf("rule = %+v", got)
					}
					return nil
				},
			},
			{
				// A disabled rule stays in the device's list, so switching it
				// off is an update and not a delete.
				Config: `
resource "synclayer_sxep200w" "t" {
  port_triggering {
    active      = false
    description = "game"

    triggered_protocol    = "tcp"
    triggered_start_range = 59998
    triggered_end_range   = 59998

    forwarded_protocol    = "tcp"
    forwarded_start_range = 59997
    forwarded_end_range   = 59997
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.triggers) != 1 {
						return fmt.Errorf("the disabled rule was removed: %+v", f.triggers)
					}
					if f.triggers[0].Active {
						return fmt.Errorf("the rule was not disabled")
					}
					return nil
				},
			},
			{
				// Removing the block removes the rule this resource manages.
				Config: `
resource "synclayer_sxep200w" "t" {
}`,
				Check: func(_ *terraform.State) error {
					if len(f.triggers) != 0 {
						return fmt.Errorf("the managed rule was not removed: %+v", f.triggers)
					}
					return nil
				},
			},
		},
	})
}

// TestPortTriggeringCreateIgnoresOtherNewRules covers a race on the endpoint:
// a second rule appears between the two reads, so the created rule has to be
// identified by its content rather than by being the only new one.
func TestPortTriggeringCreateIgnoresOtherNewRules(t *testing.T) {
	f := newAdvancedFake()
	f.triggerDecoy = true
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	client, err := synclayer.NewClient(synclayer.Config{BaseURL: srv.URL, Username: "admin", Password: "s3cret"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("Login: %v", err)
	}

	rule := synclayer.PortTriggeringRule{
		Active:      true,
		Description: "mine",
		Triggered:   synclayer.PortTriggeringRange{Protocol: "tcp", StartRange: 59998, EndRange: 59998},
		Forwarded:   synclayer.PortTriggeringRange{Protocol: "tcp", StartRange: 59997, EndRange: 59997},
	}
	id, err := client.CreatePortTriggeringRule(ctx, rule)
	if err != nil {
		t.Fatalf("CreatePortTriggeringRule: %v", err)
	}
	got, err := client.GetPortTriggeringRule(ctx, id)
	if err != nil {
		t.Fatalf("GetPortTriggeringRule: %v", err)
	}
	if got == nil || got.Description != "mine" {
		t.Errorf("resolved id %d to the wrong rule: %+v", id, got)
	}
}

// TestPortTriggeringCreateRetriesIdentification covers the read that can fail
// after the rule already exists: it is retried, so that failure does not leave a
// created rule outside state.
func TestPortTriggeringCreateRetriesIdentification(t *testing.T) {
	f := newAdvancedFake()
	f.triggerFailAfterCreate = true
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	client, err := synclayer.NewClient(synclayer.Config{BaseURL: srv.URL, Username: "admin", Password: "s3cret"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("Login: %v", err)
	}

	rule := synclayer.PortTriggeringRule{
		Active:      true,
		Description: "mine",
		Triggered:   synclayer.PortTriggeringRange{Protocol: "tcp", StartRange: 59998, EndRange: 59998},
		Forwarded:   synclayer.PortTriggeringRange{Protocol: "tcp", StartRange: 59997, EndRange: 59997},
	}
	id, err := client.CreatePortTriggeringRule(ctx, rule)
	if err != nil {
		t.Fatalf("CreatePortTriggeringRule: %v", err)
	}
	if got, err := client.GetPortTriggeringRule(ctx, id); err != nil || got == nil {
		t.Errorf("no rule at id %d (err=%v)", id, err)
	}
}

// TestPortTriggeringCreateReportsUnidentifiedRule covers the case where the id
// can never be read back: the error has to say that the rule may exist.
func TestPortTriggeringCreateReportsUnidentifiedRule(t *testing.T) {
	f := newAdvancedFake()
	f.triggerHideCreated = true
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	client, err := synclayer.NewClient(synclayer.Config{BaseURL: srv.URL, Username: "admin", Password: "s3cret"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()
	if err := client.Login(ctx); err != nil {
		t.Fatalf("Login: %v", err)
	}

	_, err = client.CreatePortTriggeringRule(ctx, synclayer.PortTriggeringRule{
		Active:    true,
		Triggered: synclayer.PortTriggeringRange{Protocol: "tcp", StartRange: 1, EndRange: 1},
		Forwarded: synclayer.PortTriggeringRange{Protocol: "tcp", StartRange: 2, EndRange: 2},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "import") {
		t.Errorf("the error should say the rule may need importing: %v", err)
	}
}

// TestPacketFilteringConflictDoesNotDeleteTheOldRule covers a move to a
// priority that an unmanaged rule already occupies. The conflict has to be
// found before the old managed rule is deleted, or a failed apply would leave
// neither rule in place.
func TestPacketFilteringConflictDoesNotDeleteTheOldRule(t *testing.T) {
	f := newAdvancedFake()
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
			rs, ok := s.RootModule().Resources["synclayer_sxep200w.t"]
			if !ok {
				return fmt.Errorf("the failed update left no resource in state")
			}
			if got := rs.Primary.Attributes["packet_filtering.0.priority"]; got != "10" {
				return fmt.Errorf("state tracks priority %q after the refused move, want 10", got)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  packet_filtering {
    family      = "ipv4"
    priority    = 10
    filter_type = "deny"
    protocol    = "udp"
    description = "managed"
  }
}`,
				Check: func(_ *terraform.State) error {
					for _, rule := range f.acRules["ipv4"] {
						if rule.Index == 10 {
							return nil
						}
					}
					return fmt.Errorf("the managed rule was not created: %+v", f.acRules["ipv4"])
				},
			},
			{
				PreConfig: func() {
					// Another writer takes priority 20 after the first apply.
					f.mu.Lock()
					defer f.mu.Unlock()
					f.acRules["ipv4"] = append(f.acRules["ipv4"], synclayer.AccessControlRule{
						Index: 20, Active: true, Description: "someone else",
						FilterType: "deny", Protocol: "tcp",
					})
				},
				Config: `
data "synclayer_sxep200w_system" "state_guard" {}

resource "synclayer_sxep200w" "t" {
  packet_filtering {
    family      = "ipv4"
    priority    = 20
    filter_type = "deny"
    protocol    = "udp"
    description = "managed"
  }
}`,
				ExpectError: regexp.MustCompile("already used"),
			},
		},
	})

	f.mu.Lock()
	defer f.mu.Unlock()

	var at10, at20 *synclayer.AccessControlRule
	for i := range f.acRules["ipv4"] {
		switch f.acRules["ipv4"][i].Index {
		case 10:
			at10 = &f.acRules["ipv4"][i]
		case 20:
			at20 = &f.acRules["ipv4"][i]
		}
	}
	if at10 == nil {
		t.Errorf("the old managed rule was deleted by the failed move: %+v", f.acRules["ipv4"])
	} else if at10.Description != "managed" {
		t.Errorf("the old managed rule was modified: %+v", *at10)
	}
	if at20 == nil || at20.Description != "someone else" {
		t.Errorf("the unmanaged rule was disturbed: %+v", f.acRules["ipv4"])
	}
	for _, e := range f.events {
		if e == "access_control_update" || e == "access_control_delete" {
			t.Errorf("the failed move wrote a rule: %v", f.events)
		}
	}
}
