package sxep200w

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

const ResourceTypeName = "synclayer_sxep200w"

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
			"so removing one disables it.\n\n" +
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

	if err := preflightSections(ctx, client, d); err != nil {
		restoreLists(d)
		return diag.FromErr(err)
	}
	outcome, err := applySections(ctx, client, d)
	if err != nil {
		recoverState(ctx, client, d, outcome)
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

	d.SetId(client.BaseURL())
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

	if err := preflightSections(ctx, client, d); err != nil {
		restoreState(d)
		return diag.FromErr(err)
	}
	outcome, err := applySections(ctx, client, d)
	if err != nil {
		recoverState(ctx, client, d, outcome)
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

// applySections writes the sections the raw configuration names, so an
// attribute the user left out is not mistaken for one the device happens to
// report: absent attributes keep the device value, and a list holds exactly the
// entries the configuration names.
type applyOutcome struct {
	ddnsPasswordWritten bool
	reconciled          map[string]bool
}

func applySections(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) (*applyOutcome, error) {
	outcome := &applyOutcome{reconciled: map[string]bool{}}
	raw := d.GetRawConfig()

	// WiFi first: it is the section most likely to be reached while a
	// management-port change is still settling (the port is written last).
	if err := applyWifi(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying WiFi settings: %w", err)
	}
	if err := applyLAN(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying LAN settings: %w", err)
	}
	if err := applyFirewall(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying firewall settings: %w", err)
	}
	if err := applyUPnP(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying UPnP settings: %w", err)
	}
	ddnsPasswordWritten, err := applyDDNS(ctx, client, d, raw)
	if err != nil {
		return outcome, fmt.Errorf("applying DDNS settings: %w", err)
	}
	outcome.ddnsPasswordWritten = ddnsPasswordWritten
	if err := applyDMZ(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying DMZ settings: %w", err)
	}
	if err := applyEcoMode(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying eco mode settings: %w", err)
	}
	if err := applyDateTime(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying date and time settings: %w", err)
	}
	if err := applyPortForwarding(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying port forwarding rules: %w", err)
	}
	if err := applyStaticRoutes(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying static routes: %w", err)
	}
	if err := applyStaticRoutesIPv6(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying IPv6 static routes: %w", err)
	}
	if err := applyReservedIPs(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying reserved IP addresses: %w", err)
	}
	if err := applyPacketFiltering(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying packet filter rules: %w", err)
	}
	if err := applyPortTriggering(ctx, client, d, raw, outcome.reconciled); err != nil {
		return outcome, fmt.Errorf("applying port triggering rules: %w", err)
	}

	// Network options last: changing the management port restarts the device
	// web service and drops the connection that is writing it, so every other
	// write has already landed by then.
	if err := applyNetworkOptions(ctx, client, d, raw); err != nil {
		return outcome, fmt.Errorf("applying network options: %w", err)
	}
	return outcome, nil
}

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
	raw := d.GetRawConfig()
	for _, name := range []string{"static_route", "static_route_ipv6"} {
		elems, _, known := rawList(raw, name)
		if !known {
			continue
		}
		for i, elem := range elems {
			if !elem.IsKnown() || elem.IsNull() {
				continue
			}
			iface, _, ifaceKnown := rawString(elem, "interface")
			if !ifaceKnown {
				continue
			}
			ifName, _, nameKnown := rawString(elem, "interface_name")
			if !nameKnown {
				continue
			}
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

var managedListNames = []string{
	"wifi_radio", "wifi_ssid", "port_forwarding", "static_route",
	"static_route_ipv6", "reserved_ip", "packet_filtering", "port_triggering",
}

func preflightSections(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	return preflightConfigured(ctx, client, d, d.GetRawConfig())
}

// restoreLists puts the ownership lists back to their prior state. A preflight
// refusal or a failed apply must not leave the planned list in state: the next
// refresh would treat entries that were never written as owned and overwrite
// them on retry.
func restoreLists(d *schema.ResourceData) {
	for _, name := range managedListNames {
		old, _ := d.GetChange(name)
		if old == nil {
			old = []interface{}{}
		}
		_ = d.Set(name, old)
	}
}

// restoreState puts every managed attribute back to its prior value. It is used
// when preflight refuses an update: no write ran, so none of the planned values
// may be recorded as applied.
func restoreState(d *schema.ResourceData) {
	for name := range deviceSchema() {
		old, _ := d.GetChange(name)
		if old == nil {
			continue
		}
		_ = d.Set(name, old)
	}
}

// recoverState records what the device actually holds after a write fails part
// way through. If the device cannot be read, the prior lists are restored
// rather than leaving the planned entries behind as owned.
func recoverState(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, outcome *applyOutcome) {
	mergeForRecovery(d, outcome)
	if err := readDevice(ctx, client, d); err != nil {
		restoreLists(d)
	}
	if outcome == nil || !outcome.ddnsPasswordWritten {
		// The password is write-only, so an unconfirmed write must not leave the
		// planned value in state; restoring the prior value makes the next plan
		// retry it.
		old, _ := d.GetChange("ddns_password")
		if old == nil {
			old = ""
		}
		_ = d.Set("ddns_password", old)
	}
}

func mergeForRecovery(d *schema.ResourceData, outcome *applyOutcome) {
	reconciled := map[string]bool{}
	if outcome != nil {
		reconciled = outcome.reconciled
	}
	for _, name := range managedListNames {
		prior := priorItems(d, name)
		desired := mapsOf(d.Get(name))
		merged := make([]interface{}, 0, len(prior)+len(desired))
		seen := make(map[string]bool, len(prior)+len(desired))
		for _, item := range prior {
			key := listKey(name, item)
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, item)
		}
		for _, item := range desired {
			key := listKey(name, item)
			if seen[key] {
				continue
			}
			if !reconciled[recoveryKey(name, key)] {
				continue
			}
			seen[key] = true
			merged = append(merged, item)
		}
		_ = d.Set(name, merged)
	}
}

func listKey(name string, block map[string]interface{}) string {
	switch name {
	case "port_forwarding":
		return portForwardKeyOf(block).String()
	case "static_route":
		return staticRouteKeyOf(block)
	case "static_route_ipv6":
		return staticRouteIPv6KeyOf(block)
	case "reserved_ip":
		return reservedIPKeyOf(block)
	case "packet_filtering":
		return packetFilterKeyOf(block)
	case "port_triggering":
		return portTriggeringKeyOf(portTriggeringFrom(block, cty.NullVal(cty.EmptyObject), nil))
	case "wifi_radio":
		return stringField(block, "band")
	case "wifi_ssid":
		return fmt.Sprintf("%s/%d", stringField(block, "band"), intField(block, "index"))
	default:
		return fmt.Sprintf("%v", block)
	}
}

func recoveryKey(name, key string) string {
	return name + "\x00" + key
}

func markReconciled(reconciled map[string]bool, name, key string) {
	if reconciled != nil {
		reconciled[recoveryKey(name, key)] = true
	}
}
