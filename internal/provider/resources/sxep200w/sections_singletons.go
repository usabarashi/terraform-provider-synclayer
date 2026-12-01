package sxep200w

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

func setValues(d *schema.ResourceData, values map[string]interface{}) error {
	for name, value := range values {
		if err := d.Set(name, value); err != nil {
			return fmt.Errorf("setting %s: %w", name, err)
		}
	}
	return nil
}

func applyLAN(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "lan_dhcp_active", "lan_dhcp_start_ip", "lan_dhcp_end_ip", "lan_dhcp_lease_time", "lan_dhcp_wins_server", "lan_dhcp_assignment") {
		return nil
	}
	if !anyConfigured(raw,
		"lan_dhcp_active", "lan_dhcp_start_ip", "lan_dhcp_end_ip",
		"lan_dhcp_lease_time", "lan_dhcp_wins_server", "lan_dhcp_assignment") {
		return nil
	}

	// The device replaces the whole object, so it is read first and only the
	// DHCP fields are changed in it. The LAN address and subnet are never
	// written: changing them moves the address the provider reaches the device
	// on, which would leave an apply unable to finish.
	current, err := client.GetLAN(ctx)
	if err != nil {
		return err
	}

	if set, _ := attrConfigured(raw, "lan_dhcp_active"); set {
		current.IPv4.DHCP.Active = d.Get("lan_dhcp_active").(bool)
	}
	if set, _ := attrConfigured(raw, "lan_dhcp_start_ip"); set {
		current.IPv4.DHCP.StartIP = d.Get("lan_dhcp_start_ip").(string)
	}
	if set, _ := attrConfigured(raw, "lan_dhcp_end_ip"); set {
		current.IPv4.DHCP.EndIP = d.Get("lan_dhcp_end_ip").(string)
	}
	if set, _ := attrConfigured(raw, "lan_dhcp_lease_time"); set {
		current.IPv4.DHCP.LeaseTime = d.Get("lan_dhcp_lease_time").(int)
	}
	if set, _ := attrConfigured(raw, "lan_dhcp_wins_server"); set {
		current.IPv4.DHCP.WinsServer = d.Get("lan_dhcp_wins_server").(string)
	}
	if set, _ := attrConfigured(raw, "lan_dhcp_assignment"); set {
		current.IPv4.DHCP.Assignment = d.Get("lan_dhcp_assignment").(string)
	}

	return client.UpdateLAN(ctx, *current)
}

func readLAN(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	current, err := client.GetLAN(ctx)
	if err != nil {
		return err
	}
	return setValues(d, map[string]interface{}{
		"lan_ip_address":       current.IPv4.IPAddress,
		"lan_subnet":           current.IPv4.Subnet,
		"lan_mac_address":      current.MACAddress,
		"lan_dhcp_active":      current.IPv4.DHCP.Active,
		"lan_dhcp_start_ip":    current.IPv4.DHCP.StartIP,
		"lan_dhcp_end_ip":      current.IPv4.DHCP.EndIP,
		"lan_dhcp_lease_time":  current.IPv4.DHCP.LeaseTime,
		"lan_dhcp_wins_server": current.IPv4.DHCP.WinsServer,
		"lan_dhcp_assignment":  current.IPv4.DHCP.Assignment,
	})
}

func applyNetworkOptions(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "network_option_wan_icmpv4_blocking", "network_option_wan_icmpv6_blocking", "network_option_ipsec_passthrough", "network_option_pptp_passthrough", "network_option_l2tp_passthrough", "network_option_nat_tcp_timer", "network_option_nat_udp_timer", "network_option_remote_access_enabled", "network_option_secure_access_enabled", "network_option_management_port", "network_option_multicast", "network_option_alg_enabled") {
		return nil
	}
	optionNames := []string{
		"network_option_wan_icmpv4_blocking", "network_option_wan_icmpv6_blocking",
		"network_option_ipsec_passthrough", "network_option_pptp_passthrough",
		"network_option_l2tp_passthrough", "network_option_nat_tcp_timer",
		"network_option_nat_udp_timer", "network_option_remote_access_enabled",
		"network_option_secure_access_enabled", "network_option_management_port",
		"network_option_multicast",
	}
	algSet, _ := attrConfigured(raw, "network_option_alg_enabled")
	if !anyConfigured(raw, optionNames...) && !algSet {
		return nil
	}

	// The device refuses a partial write, so the object is replayed from what
	// it reports and only the configured fields are changed.
	current, err := client.GetNetworkOption(ctx)
	if err != nil {
		return err
	}

	if set, _ := attrConfigured(raw, "network_option_wan_icmpv4_blocking"); set {
		current.WANBlocking = d.Get("network_option_wan_icmpv4_blocking").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_wan_icmpv6_blocking"); set {
		current.ICMPv6Blocking = d.Get("network_option_wan_icmpv6_blocking").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_ipsec_passthrough"); set {
		current.IPSecPassthrough = d.Get("network_option_ipsec_passthrough").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_pptp_passthrough"); set {
		current.PPTPPassthrough = d.Get("network_option_pptp_passthrough").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_l2tp_passthrough"); set {
		current.L2TPPassthrough = d.Get("network_option_l2tp_passthrough").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_nat_tcp_timer"); set {
		current.NATTCPTimer = d.Get("network_option_nat_tcp_timer").(int)
	}
	if set, _ := attrConfigured(raw, "network_option_nat_udp_timer"); set {
		current.NATUDPTimer = d.Get("network_option_nat_udp_timer").(int)
	}
	if set, _ := attrConfigured(raw, "network_option_remote_access_enabled"); set {
		current.RemoteAccess.Active = d.Get("network_option_remote_access_enabled").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_secure_access_enabled"); set {
		current.SecureAccess.Active = d.Get("network_option_secure_access_enabled").(bool)
	}
	if set, _ := attrConfigured(raw, "network_option_management_port"); set {
		port := d.Get("network_option_management_port").(int)
		current.RemoteAccess.Port = port
		current.SecureAccess.Port = port
	}
	if set, _ := attrConfigured(raw, "network_option_multicast"); set {
		current.Multicast = d.Get("network_option_multicast").(bool)
	}

	if algSet {
		entries, wanted, err := algSelection(ctx, client, d)
		if err != nil {
			return err
		}

		if err := updateNetworkOption(ctx, client, *current); err != nil {
			return err
		}

		// The configured set is the complete set of enabled helpers: the device
		// switches off anything left out, so every entry is written explicitly.
		for i := range entries {
			entries[i].Active = wanted[strings.ToUpper(entries[i].ServiceCode)]
		}
		return client.UpdateALG(ctx, entries)
	}

	return updateNetworkOption(ctx, client, *current)
}

// updateNetworkOption writes the options object, treating a dropped connection
// as success when a fresh read shows the change landed: changing the management
// port restarts the device web service and drops the connection that writes it.
func updateNetworkOption(ctx context.Context, client *synclayer.Client, want synclayer.NetworkOption) error {
	if err := client.UpdateNetworkOption(ctx, want); err != nil {
		after, readErr := client.GetNetworkOption(ctx)
		if readErr != nil || after == nil || *after != want {
			return err
		}
	}
	return nil
}
func algSelection(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) ([]synclayer.ALGEntry, map[string]bool, error) {
	entries, err := client.ListALG(ctx)
	if err != nil {
		return nil, nil, err
	}
	offered := make(map[string]bool, len(entries))
	for _, entry := range entries {
		offered[strings.ToUpper(entry.ServiceCode)] = true
	}
	wanted := make(map[string]bool, len(entries))
	for _, v := range d.Get("network_option_alg_enabled").(*schema.Set).List() {
		code := strings.ToUpper(v.(string))
		// A code the device does not offer would be dropped by the write,
		// leaving a configuration that never converges, so it is refused.
		if !offered[code] {
			return nil, nil, fmt.Errorf("unknown ALG service code %q: this device offers %s", v.(string), algServiceCodes(entries))
		}
		wanted[code] = true
	}
	return entries, wanted, nil
}

func readNetworkOptions(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	current, err := client.GetNetworkOption(ctx)
	if err != nil {
		return err
	}

	entries, err := client.ListALG(ctx)
	if err != nil {
		return err
	}
	enabled := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Active {
			enabled = append(enabled, entry.ServiceCode)
		}
	}

	return setValues(d, map[string]interface{}{
		"network_option_wan_icmpv4_blocking":   current.WANBlocking,
		"network_option_wan_icmpv6_blocking":   current.ICMPv6Blocking,
		"network_option_ipsec_passthrough":     current.IPSecPassthrough,
		"network_option_pptp_passthrough":      current.PPTPPassthrough,
		"network_option_l2tp_passthrough":      current.L2TPPassthrough,
		"network_option_nat_tcp_timer":         current.NATTCPTimer,
		"network_option_nat_udp_timer":         current.NATUDPTimer,
		"network_option_remote_access_enabled": current.RemoteAccess.Active,
		"network_option_secure_access_enabled": current.SecureAccess.Active,
		"network_option_management_port":       current.RemoteAccess.Port,
		"network_option_multicast":             current.Multicast,
		"network_option_alg_enabled":           enabled,
	})
}

func algServiceCodes(entries []synclayer.ALGEntry) []string {
	codes := make([]string, 0, len(entries))
	for _, entry := range entries {
		codes = append(codes, entry.ServiceCode)
	}
	sort.Strings(codes)
	return codes
}

func applyFirewall(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "firewall_ipv4_active", "firewall_ipv4_level", "firewall_ipv4_block_fragmented_ip_packets", "firewall_ipv4_block_port_scan_detection", "firewall_ipv4_block_ip_flood", "firewall_ipv4_block_ip_spoofing", "firewall_ipv6_active") {
		return nil
	}
	if !anyConfigured(raw,
		"firewall_ipv4_active", "firewall_ipv4_level",
		"firewall_ipv4_block_fragmented_ip_packets", "firewall_ipv4_block_port_scan_detection",
		"firewall_ipv4_block_ip_flood", "firewall_ipv4_block_ip_spoofing",
		"firewall_ipv6_active") {
		return nil
	}

	current, err := client.GetFirewall(ctx)
	if err != nil {
		return err
	}

	if set, _ := attrConfigured(raw, "firewall_ipv4_active"); set {
		current.IPv4.Active = d.Get("firewall_ipv4_active").(bool)
	}
	if set, _ := attrConfigured(raw, "firewall_ipv4_level"); set {
		current.IPv4.Level = d.Get("firewall_ipv4_level").(string)
	}
	if set, _ := attrConfigured(raw, "firewall_ipv4_block_fragmented_ip_packets"); set {
		current.IPv4.Blocks.FragmentedIPPackets = d.Get("firewall_ipv4_block_fragmented_ip_packets").(bool)
	}
	if set, _ := attrConfigured(raw, "firewall_ipv4_block_port_scan_detection"); set {
		current.IPv4.Blocks.PortScanDetection = d.Get("firewall_ipv4_block_port_scan_detection").(bool)
	}
	if set, _ := attrConfigured(raw, "firewall_ipv4_block_ip_flood"); set {
		current.IPv4.Blocks.IPFlood = d.Get("firewall_ipv4_block_ip_flood").(bool)
	}
	if set, _ := attrConfigured(raw, "firewall_ipv4_block_ip_spoofing"); set {
		current.IPv4.Blocks.IPSpoofing = d.Get("firewall_ipv4_block_ip_spoofing").(bool)
	}
	if set, _ := attrConfigured(raw, "firewall_ipv6_active"); set {
		current.IPv6.Active = d.Get("firewall_ipv6_active").(bool)
	}

	return client.UpdateFirewall(ctx, *current)
}

func readFirewall(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	current, err := client.GetFirewall(ctx)
	if err != nil {
		return err
	}
	return setValues(d, map[string]interface{}{
		"firewall_ipv4_active":                      current.IPv4.Active,
		"firewall_ipv4_level":                       current.IPv4.Level,
		"firewall_ipv4_block_fragmented_ip_packets": current.IPv4.Blocks.FragmentedIPPackets,
		"firewall_ipv4_block_port_scan_detection":   current.IPv4.Blocks.PortScanDetection,
		"firewall_ipv4_block_ip_flood":              current.IPv4.Blocks.IPFlood,
		"firewall_ipv4_block_ip_spoofing":           current.IPv4.Blocks.IPSpoofing,
		"firewall_ipv6_active":                      current.IPv6.Active,
	})
}

func applyUPnP(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "upnp_active", "upnp_interval", "upnp_ttl") {
		return nil
	}
	if !anyConfigured(raw, "upnp_active", "upnp_interval", "upnp_ttl") {
		return nil
	}

	// The device requires all three fields on every write (a write carrying
	// only `active` is refused), so the object is read first and the configured
	// fields are changed in it.
	current, err := client.GetUPnP(ctx)
	if err != nil {
		return err
	}
	if set, _ := attrConfigured(raw, "upnp_active"); set {
		current.Active = d.Get("upnp_active").(bool)
	}
	if set, _ := attrConfigured(raw, "upnp_interval"); set {
		current.Interval = d.Get("upnp_interval").(int)
	}
	if set, _ := attrConfigured(raw, "upnp_ttl"); set {
		current.TTL = d.Get("upnp_ttl").(int)
	}
	return client.UpdateUPnP(ctx, *current)
}

func readUPnP(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	current, err := client.GetUPnP(ctx)
	if err != nil {
		return err
	}
	return setValues(d, map[string]interface{}{
		"upnp_active":   current.Active,
		"upnp_interval": current.Interval,
		"upnp_ttl":      current.TTL,
	})
}

func applyDDNS(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) (bool, error) {
	if !sectionChanged(d, "ddns_active", "ddns_provider_name", "ddns_username", "ddns_password", "ddns_token", "ddns_hostname", "ddns_url") {
		return false, nil
	}
	if !anyConfigured(raw, "ddns_active", "ddns_provider_name", "ddns_username",
		"ddns_password", "ddns_token", "ddns_hostname", "ddns_url") {
		return false, nil
	}

	current, err := client.GetDDNS(ctx)
	if err != nil {
		return false, err
	}

	providerName := d.Get("ddns_provider_name").(string)
	index := current.Configuration.CurrentProvider
	if nameSet, _ := attrConfigured(raw, "ddns_provider_name"); nameSet {
		index = -1
		for i, p := range current.SupportingProvider {
			if p.Name == providerName {
				index = i
				break
			}
		}
		if index < 0 {
			return false, fmt.Errorf("unknown DDNS provider %q; the device supports %s", providerName, ddnsProviderNames(current))
		}
	}
	if index < 0 || index >= len(current.SupportingProvider) {
		return false, fmt.Errorf("the device reports DDNS provider index %d, which is outside its provider list", index)
	}

	// url is optional; when omitted the provider default is used. It is never
	// written back to state, so removing it from the configuration cleanly
	// falls back to the default on the next apply.
	url := d.Get("ddns_url").(string)
	if url == "" {
		url = current.SupportingProvider[index].URL
	}

	active := current.Active
	if set, _ := attrConfigured(raw, "ddns_active"); set {
		active = d.Get("ddns_active").(bool)
	}

	cfg := current.Configuration
	cfg.CurrentProvider = index
	cfg.URL = url
	cfg.Password = ""
	if set, _ := attrConfigured(raw, "ddns_username"); set {
		cfg.Username = d.Get("ddns_username").(string)
	}
	if set, _ := attrConfigured(raw, "ddns_token"); set {
		cfg.Token = d.Get("ddns_token").(string)
	}
	if set, _ := attrConfigured(raw, "ddns_hostname"); set {
		cfg.Hostname = d.Get("ddns_hostname").(string)
	}
	passwordConfigured := false
	if set, _ := attrConfigured(raw, "ddns_password"); set {
		cfg.Password = d.Get("ddns_password").(string)
		passwordConfigured = true
	}
	if _, err = client.UpdateDDNS(ctx, active, cfg); err != nil {
		return false, err
	}
	return passwordConfigured, nil
}

func readDDNS(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	ddns, err := client.GetDDNS(ctx)
	if err != nil {
		return err
	}

	providerName := ""
	if idx := ddns.Configuration.CurrentProvider; idx >= 0 && idx < len(ddns.SupportingProvider) {
		providerName = ddns.SupportingProvider[idx].Name
	}

	if err := setValues(d, map[string]interface{}{
		"ddns_active":            ddns.Active,
		"ddns_provider_name":     providerName,
		"ddns_username":          ddns.Configuration.Username,
		"ddns_token":             ddns.Configuration.Token,
		"ddns_hostname":          ddns.Configuration.Hostname,
		"ddns_resolved_url":      ddns.Configuration.URL,
		"ddns_connection_status": ddns.Result.ConnectionStatus,
		"ddns_ip_address":        ddns.Result.IPAddress,
	}); err != nil {
		return err
	}

	// The custom url is only authoritative for the "User Define" provider; the
	// built-in providers ignore it and use their own endpoint. Reconcile it so
	// that an out-of-band change is detected as drift and restored on the next
	// apply.
	if providerName == "User Define" {
		if configured := d.Get("ddns_url").(string); configured != "" {
			return d.Set("ddns_url", ddns.Configuration.URL)
		}
	}
	// The password is intentionally not read back: the device returns it
	// encrypted and it is only meaningful on write.
	return nil
}

func ddnsProviderNames(ddns *synclayer.DDNS) string {
	names := make([]string, 0, len(ddns.SupportingProvider))
	for _, p := range ddns.SupportingProvider {
		names = append(names, fmt.Sprintf("%q", p.Name))
	}
	return strings.Join(names, ", ")
}

func applyDMZ(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "dmz_active", "dmz_destination", "dmz_subnet") {
		return nil
	}
	if !anyConfigured(raw, "dmz_active", "dmz_destination", "dmz_subnet") {
		return nil
	}

	current, err := client.GetDMZ(ctx)
	if err != nil {
		return err
	}

	active := current.Active
	if set, _ := attrConfigured(raw, "dmz_active"); set {
		active = d.Get("dmz_active").(bool)
	}
	destination := current.Destination
	if set, _ := attrConfigured(raw, "dmz_destination"); set {
		destination = d.Get("dmz_destination").(string)
	}
	if destination == "" {
		destination = "0.0.0.0"
	}
	subnet := current.Subnet
	if set, _ := attrConfigured(raw, "dmz_subnet"); set {
		subnet = d.Get("dmz_subnet").(string)
	}
	if subnet == "" {
		subnet = "255.255.255.0"
	}

	return client.UpdateDMZ(ctx, synclayer.DMZ{
		Active:      active,
		Destination: destination,
		Subnet:      subnet,
	})
}

func readDMZ(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	dmz, err := client.GetDMZ(ctx)
	if err != nil {
		return err
	}
	if err := d.Set("dmz_active", dmz.Active); err != nil {
		return err
	}
	// A disabled DMZ is reported with destination 0.0.0.0; preserve the
	// configured value so that disabling does not cause perpetual diffs.
	if dmz.Active || d.Get("dmz_destination").(string) == "" {
		if err := d.Set("dmz_destination", dmz.Destination); err != nil {
			return err
		}
	}
	return d.Set("dmz_subnet", dmz.Subnet)
}

func applyEcoMode(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "eco_mode_active", "eco_mode_type", "eco_mode_schedule_enabled", "eco_mode_start_time", "eco_mode_end_time") {
		return nil
	}
	if !anyConfigured(raw, "eco_mode_active", "eco_mode_type", "eco_mode_schedule_enabled",
		"eco_mode_start_time", "eco_mode_end_time") {
		return nil
	}

	// The device replaces the whole object, so it is read first and only the
	// configured fields are changed in it.
	current, err := client.GetEcoMode(ctx)
	if err != nil {
		return err
	}
	if set, _ := attrConfigured(raw, "eco_mode_active"); set {
		current.Active = d.Get("eco_mode_active").(bool)
	}
	if set, _ := attrConfigured(raw, "eco_mode_type"); set {
		current.Type = d.Get("eco_mode_type").(int)
	}
	if set, _ := attrConfigured(raw, "eco_mode_schedule_enabled"); set {
		current.ScheduleEnabled = d.Get("eco_mode_schedule_enabled").(bool)
	}
	if set, _ := attrConfigured(raw, "eco_mode_start_time"); set {
		current.StartTime = d.Get("eco_mode_start_time").(string)
	}
	if set, _ := attrConfigured(raw, "eco_mode_end_time"); set {
		current.EndTime = d.Get("eco_mode_end_time").(string)
	}

	if err := client.UpdateEcoMode(ctx, *current); err != nil {
		return err
	}
	return waitForEcoMode(ctx, client, *current)
}

// waitForEcoMode gives an accepted write a few chances to become visible: the
// device answers 202 before it has applied the change, so a read straight
// afterwards can still show the old settings, and recording those would leave
// the state describing something the device never applied. The wait is bounded,
// and a write that never becomes visible is reported rather than passed off as
// done.
func waitForEcoMode(ctx context.Context, client *synclayer.Client, want synclayer.EcoMode) error {
	var last synclayer.EcoMode
	for attempt := 0; attempt < 5; attempt++ {
		read, err := client.GetEcoMode(ctx)
		if err != nil {
			return err
		}
		last = *read
		if last == want {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return fmt.Errorf("the device accepted the eco mode write but does not report it as applied: asked for %+v, the device reports %+v", want, last)
}

func readEcoMode(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	current, err := client.GetEcoMode(ctx)
	if err != nil {
		return err
	}
	return setValues(d, map[string]interface{}{
		"eco_mode_active":           current.Active,
		"eco_mode_type":             current.Type,
		"eco_mode_schedule_enabled": current.ScheduleEnabled,
		"eco_mode_start_time":       current.StartTime,
		"eco_mode_end_time":         current.EndTime,
	})
}

func applyDateTime(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "datetime_ntp_active", "datetime_ntp_servers", "datetime_time_zone", "datetime_daylight_saving_active", "datetime_daylight_saving_start", "datetime_daylight_saving_end") {
		return nil
	}
	if !anyConfigured(raw, "datetime_ntp_active", "datetime_ntp_servers", "datetime_time_zone",
		"datetime_daylight_saving_active", "datetime_daylight_saving_start", "datetime_daylight_saving_end") {
		return nil
	}

	// The write replaces the whole object, so it starts from what the device
	// reports and only changes what is configured.
	current, err := client.GetDateTime(ctx)
	if err != nil {
		return err
	}

	if set, _ := attrConfigured(raw, "datetime_ntp_active"); set {
		current.NTP.Active = d.Get("datetime_ntp_active").(bool)
	}
	if set, _ := attrConfigured(raw, "datetime_ntp_servers"); set {
		current.NTP.Servers = expandStringList(d.Get("datetime_ntp_servers").([]interface{}))
	}
	if set, _ := attrConfigured(raw, "datetime_time_zone"); set {
		current.TimeZone = d.Get("datetime_time_zone").(int)
	}
	if set, _ := attrConfigured(raw, "datetime_daylight_saving_active"); set {
		current.DaylightSaving.Active = d.Get("datetime_daylight_saving_active").(bool)
	}
	if set, _ := attrConfigured(raw, "datetime_daylight_saving_start"); set {
		current.DaylightSaving.StartDate = d.Get("datetime_daylight_saving_start").(string)
	}
	if set, _ := attrConfigured(raw, "datetime_daylight_saving_end"); set {
		current.DaylightSaving.EndDate = d.Get("datetime_daylight_saving_end").(string)
	}

	return client.UpdateDateTime(ctx, *current)
}

func readDateTime(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	current, err := client.GetDateTime(ctx)
	if err != nil {
		return err
	}
	return setValues(d, map[string]interface{}{
		"datetime_ntp_active":             current.NTP.Active,
		"datetime_ntp_servers":            current.NTP.Servers,
		"datetime_time_zone":              current.TimeZone,
		"datetime_time_zone_name":         current.TimeZoneName,
		"datetime_daylight_saving_active": current.DaylightSaving.Active,
		"datetime_daylight_saving_start":  current.DaylightSaving.StartDate,
		"datetime_daylight_saving_end":    current.DaylightSaving.EndDate,
	})
}

func expandStringList(raw []interface{}) []string {
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, v.(string))
	}
	return out
}
