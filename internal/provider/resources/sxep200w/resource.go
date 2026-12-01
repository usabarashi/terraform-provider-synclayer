package sxep200w

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

// ResourceTypeName is the resource's full type name.
const ResourceTypeName = "synclayer_sxep200w"

// NewResource returns the single resource that manages an SXEP200W gateway.
//
// The device exposes every setting over the same local REST API under one
// authenticated session, so the provider models the gateway as one Terraform
// resource rather than one resource per settings page. Attribute groups are
// prefixed by the page they belong to (`wifi_`, `lan_`, `network_option_`, ...).
// Attributes that are not configured are left alone, and a list is exactly the
// set of entries the resource owns.
func NewResource() *schema.Resource {
	return &schema.Resource{
		Description: "Manages a SyncLayer SXEP200W gateway as a single resource.\n\n" +
			"Every managed setting lives on the one device and is reached over the same " +
			"session, so the provider exposes one resource rather than one per settings " +
			"page. Attributes are grouped with a prefix that names the page (`lan_`, " +
			"`wifi_`, `firewall_`, ...). Configure only what you want to manage: an " +
			"unconfigured attribute keeps the value the device reports, and an " +
			"entry the configuration never names is left alone.\n\n" +
			"Lists (`wifi_radio`, `wifi_ssid`, `port_forwarding`, `static_route`, " +
			"`static_route_ipv6`, `reserved_ip`, `packet_filtering`, " +
			"`port_triggering`) are entries this resource owns. Removing an entry " +
			"removes the device object it describes, while objects that were never " +
			"listed are left untouched. WiFi radios and SSID slots cannot be deleted, " +
			"so removing one only stops managing it.\n\n" +
			"Destroying the resource removes it from Terraform state and does not " +
			"change the device: a whole-device resource has no neutral value to write " +
			"back, and resetting settings on destroy is not something a single " +
			"configuration should do by accident.",

		CreateContext: resourceCreate,
		ReadContext:   resourceRead,
		UpdateContext: resourceUpdate,
		DeleteContext: resourceDelete,

		CustomizeDiff: customizeDiff,

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: deviceSchema(),
	}
}

func resourceCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client, diags := clientFromMeta(meta)
	if diags != nil {
		return diags
	}

	// Record the resource before the first write: applying touches many
	// endpoints, and a failure part way through would otherwise leave changes
	// that Terraform cannot track.
	d.SetId(client.BaseURL())

	if err := applyConfigured(ctx, client, d); err != nil {
		return diag.FromErr(err)
	}
	if err := readDevice(ctx, client, d); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client, diags := clientFromMeta(meta)
	if diags != nil {
		return diags
	}

	if err := readDevice(ctx, client, d); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceUpdate(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client, diags := clientFromMeta(meta)
	if diags != nil {
		return diags
	}

	if err := applyConfigured(ctx, client, d); err != nil {
		return diag.FromErr(err)
	}
	if err := readDevice(ctx, client, d); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

func resourceDelete(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
	// A single whole-device resource has no neutral value to write back.
	// Destroying it stops managing the device; it does not reset it.
	d.SetId("")
	return nil
}

// applyConfigured writes every section that the configuration names.
//
// The raw configuration is used rather than the planned state so that an
// attribute the user left out is not mistaken for one the device happens to
// report: absent attributes keep the device value, and a list holds exactly the
// entries the configuration names.
func applyConfigured(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	raw := d.GetRawConfig()

	// Validate every configured list before the first write. A conflict found
	// after one section has been applied would leave the device partly
	// changed, and the caller would have no way to tell which half went
	// through.
	if err := preflightConfigured(ctx, client, d, raw); err != nil {
		return err
	}

	// WiFi first: it is the section most likely to be reached while a
	// management-port change is still settling (the port is written last).
	if err := applyWifi(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying WiFi settings: %w", err)
	}
	if err := applyLAN(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying LAN settings: %w", err)
	}
	if err := applyFirewall(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying firewall settings: %w", err)
	}
	if err := applyUPnP(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying UPnP settings: %w", err)
	}
	if err := applyDDNS(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying DDNS settings: %w", err)
	}
	if err := applyDMZ(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying DMZ settings: %w", err)
	}
	if err := applyEcoMode(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying eco mode settings: %w", err)
	}
	if err := applyDateTime(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying date and time settings: %w", err)
	}
	if err := applyPortForwarding(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying port forwarding rules: %w", err)
	}
	if err := applyStaticRoutes(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying static routes: %w", err)
	}
	if err := applyStaticRoutesIPv6(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying IPv6 static routes: %w", err)
	}
	if err := applyReservedIPs(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying reserved IP addresses: %w", err)
	}
	if err := applyPacketFiltering(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying packet filter rules: %w", err)
	}
	if err := applyPortTriggering(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying port triggering rules: %w", err)
	}

	// Network options last: changing the management port restarts the device
	// web service and drops the connection that is writing it, so every other
	// write has already landed by then.
	if err := applyNetworkOptions(ctx, client, d, raw); err != nil {
		return fmt.Errorf("applying network options: %w", err)
	}
	return nil
}

// readDevice refreshes every section from the device.
func readDevice(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	if err := readWifi(ctx, client, d); err != nil {
		return fmt.Errorf("reading WiFi settings: %w", err)
	}
	if err := readLAN(ctx, client, d); err != nil {
		return fmt.Errorf("reading LAN settings: %w", err)
	}
	if err := readNetworkOptions(ctx, client, d); err != nil {
		return fmt.Errorf("reading network options: %w", err)
	}
	if err := readFirewall(ctx, client, d); err != nil {
		return fmt.Errorf("reading firewall settings: %w", err)
	}
	if err := readUPnP(ctx, client, d); err != nil {
		return fmt.Errorf("reading UPnP settings: %w", err)
	}
	if err := readDDNS(ctx, client, d); err != nil {
		return fmt.Errorf("reading DDNS settings: %w", err)
	}
	if err := readDMZ(ctx, client, d); err != nil {
		return fmt.Errorf("reading DMZ settings: %w", err)
	}
	if err := readEcoMode(ctx, client, d); err != nil {
		return fmt.Errorf("reading eco mode settings: %w", err)
	}
	if err := readDateTime(ctx, client, d); err != nil {
		return fmt.Errorf("reading date and time settings: %w", err)
	}
	if err := readPortForwarding(ctx, client, d); err != nil {
		return fmt.Errorf("reading port forwarding rules: %w", err)
	}
	if err := readStaticRoutes(ctx, client, d); err != nil {
		return fmt.Errorf("reading static routes: %w", err)
	}
	if err := readStaticRoutesIPv6(ctx, client, d); err != nil {
		return fmt.Errorf("reading IPv6 static routes: %w", err)
	}
	if err := readReservedIPs(ctx, client, d); err != nil {
		return fmt.Errorf("reading reserved IP addresses: %w", err)
	}
	if err := readPacketFiltering(ctx, client, d); err != nil {
		return fmt.Errorf("reading packet filter rules: %w", err)
	}
	if err := readPortTriggering(ctx, client, d); err != nil {
		return fmt.Errorf("reading port triggering rules: %w", err)
	}
	return nil
}

// customizeDiff keeps the plan consistent with the normalisation performed on
// read for static routes: interface_name is always empty for LAN routes and is
// mandatory for WAN routes.
func customizeDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	for _, name := range []string{"static_route", "static_route_ipv6"} {
		if !d.NewValueKnown(name) {
			continue
		}
		list, _ := d.Get(name).([]interface{})
		for i, item := range list {
			block, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			iface, _ := block["interface"].(string)
			ifName, _ := block["interface_name"].(string)
			if iface == "" {
				iface = "lan"
			}
			if iface == "lan" {
				if ifName != "" {
					return fmt.Errorf("%s[%d].interface_name is only valid when interface is \"wan\"", name, i)
				}
				continue
			}
			if ifName == "" {
				return fmt.Errorf("%s[%d].interface_name is required when interface is \"wan\"", name, i)
			}
		}
	}
	return nil
}
