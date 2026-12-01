package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

// rulesFake is a minimal stand-in for the service endpoints behind the
// collections: port forwarding, IPv4 static routes and DHCP reservations. It
// reproduces the firmware quirks the client works around (port forwarding is
// deleted with POST, a static route update re-creates the route under a new id,
// and a reservation create wraps its body).
type rulesFake struct {
	mu       sync.Mutex
	webKey   string
	token    string
	tokenSeq int
	nextID   int

	portForwards             []synclayer.PortForwardingRule
	routes                   []synclayer.StaticRoute
	reservations             []synclayer.ReservedIP
	upnp                     synclayer.UPnP
	failUPnPWrite            bool
	failPortForwardingCreate bool
	failReservationDeleteID  int
	ddns                     synclayer.DDNS
	ddnsPassword             string

	events []string
}

func newRulesFake() *rulesFake {
	return &rulesFake{webKey: "test-web-key", nextID: 100}
}

func (f *rulesFake) auth(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.token == "" || r.Header.Get("Access-Token") != f.token {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":2003,"type":"invalid_token","message":"Invalid token"}}`))
		return false
	}
	return true
}

func (f *rulesFake) handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/gateway/users/login/auth", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"web_key": f.webKey})
	})

	mux.HandleFunc("/api/v1/gateway/users/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			UserName string `json:"userName"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		f.mu.Lock()
		defer f.mu.Unlock()
		if req.UserName != "admin" || req.Password != synclayer.EncodeLoginPassword("admin", "s3cret", f.webKey) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.tokenSeq++
		f.token = fmt.Sprintf("%016d-access-token", f.tokenSeq)
		_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": f.token, "expiresIn": 1200})
	})
	mux.HandleFunc("/api/v1/service/portForwarding", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"rules": f.portForwards, "active": true, "maxRules": 32})
		case http.MethodPost:
			if f.failPortForwardingCreate {
				http.Error(w, `{"error":{"code":500,"type":"internal_error","message":"simulated port forwarding failure"}}`, http.StatusInternalServerError)
				return
			}
			var rule synclayer.PortForwardingRule
			if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			rule.ID = f.nextID
			f.nextID++
			f.portForwards = append(f.portForwards, rule)
			f.events = append(f.events, "pf_create")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": rule.ID})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/service/portForwarding/", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		id, err := strconv.Atoi(r.URL.Path[len("/api/v1/service/portForwarding/"):])
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}

		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodPut:
			var rule synclayer.PortForwardingRule
			if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			rule.ID = id
			for i := range f.portForwards {
				if f.portForwards[i].ID == id {
					f.portForwards[i] = rule
				}
			}
			f.events = append(f.events, "pf_update")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case http.MethodPost, http.MethodDelete:
			// The firmware exposes deletion as a POST on the rule.
			kept := make([]synclayer.PortForwardingRule, 0, len(f.portForwards))
			for _, rule := range f.portForwards {
				if rule.ID != id {
					kept = append(kept, rule)
				}
			}
			f.portForwards = kept
			f.events = append(f.events, "pf_delete")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/v1/service/staticRoute", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"active": false, "list": f.routes, "maxRules": 32})
		case http.MethodPost:
			var route synclayer.StaticRoute
			if err := json.NewDecoder(r.Body).Decode(&route); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			route.ID = f.nextID
			f.nextID++
			if route.Interface == 0 {
				route.IfName = "br0"
			}
			f.routes = append(f.routes, route)
			f.events = append(f.events, "route_create")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": route.ID})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/service/staticRoute/", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		id, err := strconv.Atoi(r.URL.Path[len("/api/v1/service/staticRoute/"):])
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}

		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodPut:
			// The firmware deletes and re-creates the route under a new id.
			var route synclayer.StaticRoute
			if err := json.NewDecoder(r.Body).Decode(&route); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			kept := make([]synclayer.StaticRoute, 0, len(f.routes))
			for _, r := range f.routes {
				if r.ID != id {
					kept = append(kept, r)
				}
			}
			route.ID = f.nextID
			f.nextID++
			if route.Interface == 0 {
				route.IfName = "br0"
			}
			f.routes = append(kept, route)
			f.events = append(f.events, "route_update")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case http.MethodDelete:
			kept := make([]synclayer.StaticRoute, 0, len(f.routes))
			for _, route := range f.routes {
				if route.ID != id {
					kept = append(kept, route)
				}
			}
			f.routes = kept
			f.events = append(f.events, "route_delete")
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/v1/service/reservedIP", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"rules": f.reservations, "active": true, "maxRules": 32, "subnet": "255.255.255.0"})
		case http.MethodPost:
			var body struct {
				Rule synclayer.ReservedIP `json:"rule"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			rule := body.Rule
			rule.ID = f.nextID
			f.nextID++
			f.reservations = append(f.reservations, rule)
			f.events = append(f.events, "reservation_create")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/service/reservedIP/", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		id, err := strconv.Atoi(r.URL.Path[len("/api/v1/service/reservedIP/"):])
		if err != nil {
			http.Error(w, "invalid id", http.StatusBadRequest)
			return
		}

		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodPut:
			var rule synclayer.ReservedIP
			if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			rule.ID = id
			for i := range f.reservations {
				if f.reservations[i].ID == id {
					f.reservations[i] = rule
				}
			}
			f.events = append(f.events, "reservation_update")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case http.MethodDelete:
			if id == f.failReservationDeleteID {
				http.Error(w, `{"error":{"code":500,"type":"internal_error","message":"simulated delete failure"}}`, http.StatusInternalServerError)
				return
			}
			kept := make([]synclayer.ReservedIP, 0, len(f.reservations))
			for _, rule := range f.reservations {
				if rule.ID != id {
					kept = append(kept, rule)
				}
			}
			f.reservations = kept
			f.events = append(f.events, "reservation_delete")
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/v1/service/upnp", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(f.upnp)
		case http.MethodPut:
			if f.failUPnPWrite {
				http.Error(w, `{"error":{"code":500,"type":"internal_error","message":"simulated UPnP failure"}}`, http.StatusInternalServerError)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&f.upnp); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/service/ddns", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(f.ddns)
		case http.MethodPut:
			var body synclayer.DDNS
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f.ddns.Active = body.Active
			f.ddns.Configuration = body.Configuration
			f.ddns.Result = body.Result
			if body.Configuration.Password != "" {
				plain, err := synclayer.DecodeDDNSPassword(f.token, body.Configuration.Password)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				f.ddnsPassword = plain
			}
			f.events = append(f.events, "ddns_put")
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/v1/gateway/about", func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"modelName": "SXEP200W",
			"serialNo":  "TEST-SERIAL",
			"hardware":  map[string]any{"version": "1.0"},
			"software":  map[string]any{"version": "1.0", "buildTime": "2026-01-01T00:00:00Z"},
		})
	})

	// Any endpoint this fake does not model answers as an empty device.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("null"))
			return
		}
		f.mu.Lock()
		f.events = append(f.events, "unexpected_write "+r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		http.Error(w, "unexpected write: "+r.Method+" "+r.URL.Path, http.StatusInternalServerError)
	})

	return mux
}

func TestPortForwardingLifecycle(t *testing.T) {
	f := newRulesFake()
	// A rule that was never listed must survive every apply.
	f.portForwards = append(f.portForwards, synclayer.PortForwardingRule{
		ID: 1, Active: true, ServiceType: "unmanaged", IPAddress: "192.168.0.2",
		Protocol: "tcp", LocalPort: synclayer.PortRange{Start: 80, End: 80},
		ExternalPort: synclayer.PortRange{Start: 8080, End: 8080},
	})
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
				Config: `
resource "synclayer_sxep200w" "t" {
  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.portForwards) != 2 {
						return fmt.Errorf("rules = %+v, want the created rule plus the unmanaged one", f.portForwards)
					}
					return checkPortForward(f, "192.168.0.10", 2222, true, "SSH")
				},
			},
			{
				// Same identity, different label and destination port: the rule
				// is updated in place.
				Config: `
resource "synclayer_sxep200w" "t" {
  port_forwarding {
    active              = false
    service_type        = "SSH-alt"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 2022
    local_port_end      = 2022
    external_port_start = 2222
    external_port_end   = 2222
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.portForwards) != 2 {
						return fmt.Errorf("rules = %+v, want an in-place update", f.portForwards)
					}
					return checkPortForward(f, "192.168.0.10", 2222, false, "SSH-alt")
				},
			},
			{
				// Removing the block removes the rule this resource owns and
				// leaves the unmanaged one alone.
				Config: `
resource "synclayer_sxep200w" "t" {
}`,
				Check: func(_ *terraform.State) error {
					if len(f.portForwards) != 1 || f.portForwards[0].ServiceType != "unmanaged" {
						return fmt.Errorf("rules = %+v, want only the unmanaged rule", f.portForwards)
					}
					return nil
				},
			},
		},
	})
}

func checkPortForward(f *rulesFake, ip string, external int, active bool, serviceType string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rule := range f.portForwards {
		if rule.IPAddress == ip && rule.ExternalPort.Start == external {
			if rule.Active != active || rule.ServiceType != serviceType {
				return fmt.Errorf("rule = %+v, want active=%v service_type=%q", rule, active, serviceType)
			}
			return nil
		}
	}
	return fmt.Errorf("no rule for %s/%d in %+v", ip, external, f.portForwards)
}

func TestStaticRouteV4Lifecycle(t *testing.T) {
	f := newRulesFake()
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
				Config: `
resource "synclayer_sxep200w" "t" {
  static_route {
    destination_ip = "10.0.0.0"
    subnet         = "255.0.0.0"
    gateway        = "192.168.0.1"
    interface      = "wan"
    interface_name = "veip0.1"
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.routes) != 1 {
						return fmt.Errorf("routes = %+v", f.routes)
					}
					if f.routes[0].Interface != 1 || f.routes[0].IfName != "veip0.1" {
						return fmt.Errorf("route = %+v", f.routes[0])
					}
					return nil
				},
			},
			{
				// A change to another section must not rewrite an unchanged
				// route: the firmware re-creates it under a new id.
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = true
  static_route {
    destination_ip = "10.0.0.0"
    subnet         = "255.0.0.0"
    gateway        = "192.168.0.1"
    interface      = "wan"
    interface_name = "veip0.1"
  }
}`,
				Check: func(_ *terraform.State) error {
					if n := f.eventCount("route_update"); n != 0 {
						return fmt.Errorf("the unchanged route was rewritten: route_update = %d", n)
					}
					return nil
				},
			},
			{
				// Same key, different active flag: update in place (the firmware
				// re-creates it, but there is still one route).
				Config: `
resource "synclayer_sxep200w" "t" {
  static_route {
    active         = false
    destination_ip = "10.0.0.0"
    subnet         = "255.0.0.0"
    gateway        = "192.168.0.1"
    interface      = "wan"
    interface_name = "veip0.1"
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.routes) != 1 || f.routes[0].Active {
						return fmt.Errorf("routes = %+v, want one disabled route", f.routes)
					}
					return nil
				},
			},
			{
				Config: `
resource "synclayer_sxep200w" "t" {
}`,
				Check: func(_ *terraform.State) error {
					if len(f.routes) != 0 {
						return fmt.Errorf("routes left behind: %+v", f.routes)
					}
					return nil
				},
			},
		},
	})
}

func TestReservedIPLifecycle(t *testing.T) {
	f := newRulesFake()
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
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.20"
    device_name = "nas"
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.reservations) != 1 {
						return fmt.Errorf("reservations = %+v", f.reservations)
					}
					got := f.reservations[0]
					if got.IPAddress != "192.168.0.20" || got.DeviceName != "nas" {
						return fmt.Errorf("reservation = %+v", got)
					}
					return nil
				},
			},
			{
				// The MAC is the identity, so changing the address updates the
				// reservation in place.
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.21"
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.reservations) != 1 {
						return fmt.Errorf("reservations = %+v", f.reservations)
					}
					got := f.reservations[0]
					if got.IPAddress != "192.168.0.21" {
						return fmt.Errorf("reservation = %+v", got)
					}
					// The label was not configured, so the device's value is
					// kept.
					if got.DeviceName != "nas" {
						return fmt.Errorf("device name = %q, want %q", got.DeviceName, "nas")
					}
					return nil
				},
			},
			{
				Config: `
resource "synclayer_sxep200w" "t" {
}`,
				Check: func(_ *terraform.State) error {
					if len(f.reservations) != 0 {
						return fmt.Errorf("reservations left behind: %+v", f.reservations)
					}
					return nil
				},
			},
		},
	})
}

func TestUnifiedImportReadsSingletonState(t *testing.T) {
	f := newRulesFake()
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
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = true
}`,
				Check: resource.TestCheckResourceAttr("synclayer_sxep200w.t", "upnp_active", "true"),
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

// TestApplyAdoptsMatchingExistingRule covers the import path: after the state is
// detached from the old resources, the first apply sees a device rule that the
// configuration also names. It must be updated in place rather than duplicated,
// while a rule the configuration does not name is left alone.
func TestApplyAdoptsMatchingExistingRule(t *testing.T) {
	f := newRulesFake()
	f.portForwards = []synclayer.PortForwardingRule{
		{
			ID: 5, Active: true, ServiceType: "old-label", IPAddress: "192.168.0.10",
			Protocol: "tcp", LocalPort: synclayer.PortRange{Start: 22, End: 22},
			ExternalPort: synclayer.PortRange{Start: 2222, End: 2222},
		},
		{
			ID: 6, Active: true, ServiceType: "unmanaged", IPAddress: "192.168.0.2",
			Protocol: "tcp", LocalPort: synclayer.PortRange{Start: 80, End: 80},
			ExternalPort: synclayer.PortRange{Start: 8080, End: 8080},
		},
	}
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
				Config: `
resource "synclayer_sxep200w" "t" {
  port_forwarding {
    active              = false
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }
}`,
				Check: func(_ *terraform.State) error {
					if len(f.portForwards) != 2 {
						return fmt.Errorf("rules = %+v, want no duplicate", f.portForwards)
					}
					var adopted, unmanaged *synclayer.PortForwardingRule
					for i := range f.portForwards {
						switch f.portForwards[i].ID {
						case 5:
							adopted = &f.portForwards[i]
						case 6:
							unmanaged = &f.portForwards[i]
						}
					}
					if adopted == nil {
						return fmt.Errorf("the existing rule was not adopted: %+v", f.portForwards)
					}
					if adopted.ServiceType != "SSH" || adopted.Active {
						return fmt.Errorf("the existing rule was not updated: %+v", *adopted)
					}
					if unmanaged == nil || unmanaged.ServiceType != "unmanaged" {
						return fmt.Errorf("the unmanaged rule was disturbed: %+v", f.portForwards)
					}
					return nil
				},
			},
		},
	})
}

// TestAmbiguousDeviceIdentityIsRefused covers the case where the keyed model
// cannot tell two device objects apart. An update or delete would hit a row the
// configuration does not track in state, so the provider must refuse before writing.
func TestAmbiguousDeviceIdentityIsRefused(t *testing.T) {
	f := newRulesFake()
	f.reservations = []synclayer.ReservedIP{
		{ID: 1, MacAddress: "AA:BB:CC:DD:EE:FF", IPAddress: "192.168.0.20"},
		{ID: 2, MacAddress: "aa:bb:cc:dd:ee:ff", IPAddress: "192.168.0.21"},
	}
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
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.30"
  }
}`,
				ExpectError: regexp.MustCompile("more than one DHCP reservation"),
			},
		},
	})

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reservations) != 2 {
		t.Errorf("reservations = %+v, want both rows untouched", f.reservations)
	}
	if f.reservations[0].IPAddress != "192.168.0.20" || f.reservations[1].IPAddress != "192.168.0.21" {
		t.Errorf("a duplicate row was modified: %+v", f.reservations)
	}
	for _, e := range f.events {
		if strings.HasPrefix(e, "reservation_") {
			t.Errorf("a reservation was written despite the ambiguity: %v", f.events)
		}
	}
}

// TestDuplicateConfigIdentityIsRefused covers the configuration side of the same
// rule: two blocks that name the same object cannot both be managed.
func TestDuplicateConfigIdentityIsRefused(t *testing.T) {
	f := newRulesFake()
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
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.20"
  }
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.21"
  }
}`,
				ExpectError: regexp.MustCompile("more than once"),
			},
		},
	})

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reservations) != 0 {
		t.Errorf("reservations were created despite the duplicate: %+v", f.reservations)
	}
}

// TestLateCollectionConflictPreventsEarlierWrites checks that identity checks
// for every configured list run before the first write. The ambiguous
// reservation would otherwise be reached only after port forwarding had been
// applied.
func TestLateCollectionConflictPreventsEarlierWrites(t *testing.T) {
	f := newRulesFake()
	f.reservations = []synclayer.ReservedIP{
		{ID: 1, MacAddress: "AA:BB:CC:DD:EE:FF", IPAddress: "192.168.0.20"},
		{ID: 2, MacAddress: "AA:BB:CC:DD:EE:FF", IPAddress: "192.168.0.21"},
	}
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
				Config: `
resource "synclayer_sxep200w" "t" {
  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.30"
  }
}`,
				ExpectError: regexp.MustCompile("more than one DHCP reservation"),
			},
		},
	})

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.portForwards) != 0 {
		t.Errorf("port forwarding was written before the later conflict was found: %+v", f.portForwards)
	}
	for _, e := range f.events {
		if e == "pf_create" || e == "pf_update" || e == "pf_delete" {
			t.Errorf("port forwarding was written before the later conflict was found: %v", f.events)
		}
	}
}

func (f *rulesFake) eventCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.events {
		if e == name {
			n++
		}
	}
	return n
}

func TestDDNSPreservesUnconfiguredFields(t *testing.T) {
	f := newRulesFake()
	f.ddns = synclayer.DDNS{
		Active: false,
		SupportingProvider: []synclayer.DDNSProvider{
			{Name: "DynDNS", URL: "https://members.dyndns.org/nic/update"},
		},
		Configuration: synclayer.DDNSConfiguration{
			CurrentProvider: 0,
			Username:        "user",
			Token:           "token",
			Hostname:        "host.example.test",
			URL:             "https://members.dyndns.org/nic/update",
		},
	}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	check := func(active bool, username string) resource.TestCheckFunc {
		return func(_ *terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			cfg := f.ddns.Configuration
			if f.ddns.Active != active {
				return fmt.Errorf("active = %v, want %v", f.ddns.Active, active)
			}
			if cfg.Username != username || cfg.Token != "token" || cfg.Hostname != "host.example.test" {
				return fmt.Errorf("account fields = %+v, want username %q with token and hostname preserved", cfg, username)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		Steps: []resource.TestStep{
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  ddns_active = true
}`,
				Check: check(true, "user"),
			},
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  ddns_active   = true
  ddns_username = "newuser"
}`,
				Check: check(true, "newuser"),
			},
		},
	})
}

// TestUnmanagedCollectionIsNotReadDuringOtherWrites covers a WPS/UPnP-only
// update on a device whose reservation list happens to contain duplicate
// identities. The resource does not manage that list, so it must not read or
// validate it, let alone fail the update after writing another section.
func TestUnmanagedCollectionIsNotReadDuringOtherWrites(t *testing.T) {
	f := newRulesFake()
	f.reservations = []synclayer.ReservedIP{
		{ID: 1, MacAddress: "AA:BB:CC:DD:EE:FF", IPAddress: "192.168.0.20"},
		{ID: 2, MacAddress: "AA:BB:CC:DD:EE:FF", IPAddress: "192.168.0.21"},
	}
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
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = true
}`,
				Check: resource.TestCheckResourceAttr("synclayer_sxep200w.t", "upnp_active", "true"),
			},
		},
	})

	if len(f.reservations) != 2 {
		t.Errorf("the unmanaged reservations were changed: %+v", f.reservations)
	}
}

// TestFailedDeleteKeepsTheRemainingReservation covers recovery after a partial
// delete: an entry that is still on the device must stay in state, while the
// entry that was deleted must not.
func TestFailedDeleteKeepsTheRemainingReservation(t *testing.T) {
	f := newRulesFake()
	f.failReservationDeleteID = 101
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
				return fmt.Errorf("the failed delete left no resource in state")
			}
			if got := rs.Primary.Attributes["reserved_ip.#"]; got != "1" {
				return fmt.Errorf("state tracks %s reservations, want 1", got)
			}
			if got := rs.Primary.Attributes["reserved_ip.0.mac_address"]; got != "AA:BB:CC:DD:EE:02" {
				return fmt.Errorf("state tracks MAC %q, want the reservation still on the device", got)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:01"
    ip_address  = "192.168.0.20"
  }
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:02"
    ip_address  = "192.168.0.21"
  }
}`,
			},
			{
				Config: `
resource "synclayer_sxep200w" "t" {
}`,
				ExpectError: regexp.MustCompile("simulated delete failure"),
			},
		},
	})
}

func TestUnchangedListEntriesAreNotRewritten(t *testing.T) {
	f := newRulesFake()
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	const lists = `
  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.20"
  }
`

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		Steps: []resource.TestStep{
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = true
` + lists + `}`,
			},
			{
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = false
` + lists + `}`,
				Check: func(_ *terraform.State) error {
					if n := f.eventCount("pf_update"); n != 0 {
						return fmt.Errorf("the unchanged port forwarding rule was rewritten: pf_update = %d", n)
					}
					if n := f.eventCount("reservation_update"); n != 0 {
						return fmt.Errorf("the unchanged reservation was rewritten: reservation_update = %d", n)
					}
					return nil
				},
			},
		},
	})
}

func TestReservedIPMacCaseDoesNotDrift(t *testing.T) {
	f := newRulesFake()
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
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.20"
  }
}`,
			},
			{
				// The device may report a different case; a case-only change
				// must not produce a diff.
				Config: `
resource "synclayer_sxep200w" "t" {
  reserved_ip {
    mac_address = "aa:bb:cc:dd:ee:ff"
    ip_address  = "192.168.0.20"
  }
}`,
				Check: func(_ *terraform.State) error {
					if n := f.eventCount("reservation_update"); n != 0 {
						return fmt.Errorf("a case-only MAC change was written: reservation_update = %d", n)
					}
					return nil
				},
			},
		},
	})
}

func TestImportNormalizesID(t *testing.T) {
	f := newRulesFake()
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
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = true
}`,
			},
			{
				ResourceName:      "synclayer_sxep200w.t",
				ImportState:       true,
				ImportStateId:     "external-id",
				ImportStateVerify: false,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("imported %d states, want 1", len(states))
					}
					if states[0].ID != srv.URL {
						return fmt.Errorf("imported id = %q, want the device base URL %q", states[0].ID, srv.URL)
					}
					return nil
				},
			},
		},
	})
}

// TestFailedApplyKeepsDDNSPasswordRetryable covers a write-only value when an
// earlier section fails: the planned password must not be recorded, or the
// retry would see no change and never write it.
func TestFailedApplyKeepsDDNSPasswordRetryable(t *testing.T) {
	f := newRulesFake()
	f.ddns = synclayer.DDNS{
		SupportingProvider: []synclayer.DDNSProvider{
			{Name: "DynDNS", URL: "https://members.dyndns.org/nic/update"},
		},
		Configuration: synclayer.DDNSConfiguration{
			CurrentProvider: 0,
			Username:        "user",
			Hostname:        "host.example.test",
			URL:             "https://members.dyndns.org/nic/update",
		},
	}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	t.Setenv("SYNCLAYER_HOST", srv.URL)
	t.Setenv("SYNCLAYER_USERNAME", "admin")
	t.Setenv("SYNCLAYER_PASSWORD", "s3cret")

	step := func(upnp bool, password string) string {
		return `
resource "synclayer_sxep200w" "t" {
  upnp_active        = ` + strconv.FormatBool(upnp) + `
  ddns_active        = true
  ddns_provider_name = "DynDNS"
  ddns_username      = "user"
  ddns_password      = "` + password + `"
}`
	}

	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"synclayer": func() (*schema.Provider, error) { return New(), nil },
		},
		Steps: []resource.TestStep{
			{
				Config: step(true, "A"),
				Check: func(_ *terraform.State) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					if f.ddnsPassword != "A" {
						return fmt.Errorf("DDNS password = %q, want A", f.ddnsPassword)
					}
					return nil
				},
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					f.failUPnPWrite = true
					f.mu.Unlock()
				},
				Config:      step(false, "B"),
				ExpectError: regexp.MustCompile("simulated UPnP failure"),
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					f.failUPnPWrite = false
					f.mu.Unlock()
				},
				Config: step(false, "B"),
				Check: func(_ *terraform.State) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					if f.ddnsPassword != "B" {
						return fmt.Errorf("retry did not write the new DDNS password: %q", f.ddnsPassword)
					}
					if n := f.eventCountLocked("ddns_put"); n != 2 {
						return fmt.Errorf("ddns_put = %d, want the initial write and the retry", n)
					}
					return nil
				},
			},
		},
	})
}

func (f *rulesFake) eventCountLocked(name string) int {
	n := 0
	for _, e := range f.events {
		if e == name {
			n++
		}
	}
	return n
}

// TestSuccessfulDDNSWriteSurvivesLaterFailure keeps the confirmed password in
// state: if the user then reverts the configuration, the old value must still
// be written, because the device holds the new one.
func TestSuccessfulDDNSWriteSurvivesLaterFailure(t *testing.T) {
	f := newRulesFake()
	f.ddns = synclayer.DDNS{
		SupportingProvider: []synclayer.DDNSProvider{
			{Name: "DynDNS", URL: "https://members.dyndns.org/nic/update"},
		},
		Configuration: synclayer.DDNSConfiguration{
			CurrentProvider: 0,
			Username:        "user",
			Hostname:        "host.example.test",
			URL:             "https://members.dyndns.org/nic/update",
		},
	}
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
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active        = true
  ddns_active        = true
  ddns_provider_name = "DynDNS"
  ddns_username      = "user"
  ddns_password      = "A"
}`,
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					f.failPortForwardingCreate = true
					f.mu.Unlock()
				},
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active        = true
  ddns_active        = true
  ddns_provider_name = "DynDNS"
  ddns_username      = "user"
  ddns_password      = "B"
  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }
}`,
				ExpectError: regexp.MustCompile("simulated port forwarding failure"),
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					f.failPortForwardingCreate = false
					f.mu.Unlock()
				},
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active        = true
  ddns_active        = true
  ddns_provider_name = "DynDNS"
  ddns_username      = "user"
  ddns_password      = "A"
}`,
				Check: func(_ *terraform.State) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					if f.ddnsPassword != "A" {
						return fmt.Errorf("reverting the configuration did not write A: %q", f.ddnsPassword)
					}
					if n := f.eventCountLocked("ddns_put"); n != 3 {
						return fmt.Errorf("ddns_put = %d, want A, B, then A", n)
					}
					return nil
				},
			},
		},
	})
}

// TestUnreachedListIsNotAdoptedDuringRecovery covers an existing object whose
// key matches a newly configured block when an earlier section fails. The
// apply never reached the list, so recovery must not take ownership; removing
// the block on retry must not delete the object.
func TestUnreachedListIsNotAdoptedDuringRecovery(t *testing.T) {
	f := newRulesFake()
	f.portForwards = []synclayer.PortForwardingRule{{
		ID: 1, Active: true, ServiceType: "unmanaged", IPAddress: "192.168.0.10",
		Protocol: "tcp", LocalPort: synclayer.PortRange{Start: 22, End: 22},
		ExternalPort: synclayer.PortRange{Start: 2222, End: 2222},
	}}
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
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = true
}`,
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					f.failUPnPWrite = true
					f.mu.Unlock()
				},
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = false
  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }
}`,
				ExpectError: regexp.MustCompile("simulated UPnP failure"),
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					f.failUPnPWrite = false
					f.mu.Unlock()
				},
				Config: `
resource "synclayer_sxep200w" "t" {
  upnp_active = false
}`,
				Check: func(_ *terraform.State) error {
					if len(f.portForwards) != 1 || f.portForwards[0].ServiceType != "unmanaged" {
						return fmt.Errorf("the unmanaged rule was adopted or deleted: %+v", f.portForwards)
					}
					return nil
				},
			},
		},
	})
}
