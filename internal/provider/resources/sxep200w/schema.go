package sxep200w

import (
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var (
	macAddressRegexp = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
	timeOfDayRegexp  = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

func optString(description string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Optional:    true,
		Computed:    true,
		Description: description,
	}
}

func optBool(description string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeBool,
		Optional:    true,
		Computed:    true,
		Description: description,
	}
}

func optInt(description string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeInt,
		Optional:    true,
		Computed:    true,
		Description: description,
	}
}

func computedString(description string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeString,
		Computed:    true,
		Description: description,
	}
}

// managedList is a list of objects that the resource manages explicitly.
//
// The list is Optional but not Computed: it is exactly the set of entries the
// configuration names. Removing a block therefore removes the device object it
// describes (or stops managing a fixed slot), which is what a list in the
// configuration means. Entries the configuration never named are not touched.
func managedList(description string, elem *schema.Resource) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		Description: description,
		Elem:        elem,
	}
}

func deviceSchema() map[string]*schema.Schema {
	s := map[string]*schema.Schema{
		// ---------------------------------------------------------------
		// WiFi (device-wide)
		// ---------------------------------------------------------------
		"wifi_global_wps_active": optBool("Whether Wi-Fi Protected Setup (WPS) is enabled."),
		"wifi_global_wps_pin": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "WPS PIN held by the device. The device generates it and keeps it when a write omits it, so it is never configurable.",
		},
		"wifi_global_mesh_mode": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IntInSlice([]int{0, 2, 3}),
			Description:  "Mesh mode: `0` off, `2` mesh agent, `3` mesh controller.",
		},
		"wifi_global_mesh_backhaul_band": optString("Band used for the mesh backhaul (the device's `bhBand`)."),

		// ---------------------------------------------------------------
		// LAN
		// ---------------------------------------------------------------
		"lan_ip_address": {
			Type:     schema.TypeString,
			Computed: true,
			Description: "LAN address of the device. Read-only: change it in the device " +
				"web UI, where the change is made deliberately along with whatever " +
				"else depends on it.",
		},
		"lan_subnet": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "LAN subnet mask. Read-only, like `lan_ip_address`.",
		},
		"lan_mac_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "MAC address of the LAN interface.",
		},
		"lan_dhcp_active":   optBool("Whether the DHCP server is enabled."),
		"lan_dhcp_start_ip": optString("First address of the DHCP pool."),
		"lan_dhcp_end_ip":   optString("Last address of the DHCP pool."),
		"lan_dhcp_lease_time": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IntAtLeast(1),
			Description:  "DHCP lease time in seconds (the web UI shows hours).",
		},
		"lan_dhcp_wins_server": optString("WINS server handed to DHCP clients."),
		"lan_dhcp_assignment":  optString("How addresses are assigned (`manual` selects from the registered addresses)."),

		// ---------------------------------------------------------------
		// Advanced > Network options, ALG
		// ---------------------------------------------------------------
		"network_option_wan_icmpv4_blocking":   optBool("Block ICMPv4 (ping) from the WAN side."),
		"network_option_wan_icmpv6_blocking":   optBool("Block ICMPv6 from the WAN side."),
		"network_option_ipsec_passthrough":     optBool("Let IPsec traffic pass through to clients."),
		"network_option_pptp_passthrough":      optBool("Let PPTP traffic pass through to clients."),
		"network_option_l2tp_passthrough":      optBool("Let L2TP traffic pass through to clients."),
		"network_option_nat_tcp_timer":         optInt("TCP session timeout of the NAT/SPI table, in seconds."),
		"network_option_nat_udp_timer":         optInt("UDP session timeout of the NAT/SPI table, in seconds."),
		"network_option_remote_access_enabled": optBool("Offer management from the WAN side. Enable deliberately: it exposes the device web UI beyond the LAN."),
		"network_option_secure_access_enabled": optBool("Offer secure (HTTPS) management from the WAN side."),
		"network_option_management_port": {
			Type:     schema.TypeInt,
			Optional: true,
			Computed: true,
			// The device clamps rather than rejects: a write of 65536 came
			// back as 65535 (verified on VER-01.06.05-EA), so out-of-range
			// values are refused here instead of being silently changed.
			ValidateFunc: validation.IntBetween(1, 65535),
			Description: "Port the device offers WAN-side management on. It keeps one " +
				"port for both the remote and the secure service, and changing it " +
				"restarts the device web service, which drops the connection that is " +
				"writing it.",
		},
		"network_option_multicast": optBool("Allow multicast through the device."),
		"network_option_alg_enabled": {
			Type:     schema.TypeSet,
			Optional: true,
			Computed: true,
			Set: func(v interface{}) int {
				return schema.HashString(strings.ToUpper(v.(string)))
			},
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringIsNotEmpty,
			},
			// The device replaces the whole helper list on every write: an
			// entry left out is switched off, so this is the complete set of
			// enabled helpers rather than a set of additions (verified on
			// VER-01.06.05-EA).
			Description: "Application-layer gateway helpers to leave enabled, by service " +
				"code (`ftp`, `sip`, ...). This is the complete set: a helper the " +
				"device offers but this list omits is switched off, which shows up " +
				"as a difference on the next plan.",
		},

		// ---------------------------------------------------------------
		// Firewall
		// ---------------------------------------------------------------
		"firewall_ipv4_active": optBool("Whether the IPv4 firewall is enabled."),
		"firewall_ipv4_level": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.StringInSlice([]string{"low", "medium", "high"}, false),
			Description:  "IPv4 firewall level, which selects a bank of preset rules: `low`, `medium` or `high`.",
		},
		"firewall_ipv4_block_fragmented_ip_packets": optBool("Drop fragmented IPv4 packets."),
		"firewall_ipv4_block_port_scan_detection":   optBool("Detect and drop IPv4 port scans."),
		"firewall_ipv4_block_ip_flood":              optBool("Drop IPv4 flood traffic."),
		"firewall_ipv4_block_ip_spoofing":           optBool("Drop IPv4 packets with a spoofed source address."),
		"firewall_ipv6_active":                      optBool("Whether the IPv6 firewall is enabled."),

		// ---------------------------------------------------------------
		// UPnP
		// ---------------------------------------------------------------
		"upnp_active": optBool("Whether UPnP is enabled."),
		"upnp_interval": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IntAtLeast(1),
			Description:  "Announcement interval in seconds.",
		},
		"upnp_ttl": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IntAtLeast(1),
			Description:  "Time to live, in hops, of UPnP announcements.",
		},

		// ---------------------------------------------------------------
		// DDNS
		// ---------------------------------------------------------------
		"ddns_active":        optBool("Whether the DDNS client is enabled."),
		"ddns_provider_name": optString("DDNS provider name as reported by the device, e.g. `DynDNS`, `NoIP` or `User Define`."),
		"ddns_username":      optString("Account username (or token, depending on the provider)."),
		"ddns_password": {
			Type:        schema.TypeString,
			Optional:    true,
			Sensitive:   true,
			Description: "Account password. Write-only: it is never read back from the device.",
		},
		"ddns_token": {
			Type:        schema.TypeString,
			Optional:    true,
			Sensitive:   true,
			Description: "Account token, when the provider uses token authentication.",
		},
		"ddns_hostname": optString("Hostname to register with the provider."),
		"ddns_url": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Update URL to request. When omitted, the URL advertised by the selected provider is used. " +
				"This value is authoritative for the `User Define` provider (drift is detected and restored). " +
				"The built-in DynDNS/NoIP providers ignore it and use their own endpoint; observe `ddns_resolved_url` " +
				"for the effective value.",
		},
		"ddns_resolved_url":      computedString("Effective update URL in use on the device (the configured `ddns_url` or the provider default)."),
		"ddns_connection_status": computedString("Last connection status reported by the device."),
		"ddns_ip_address":        computedString("Last IP address reported by the device."),

		// ---------------------------------------------------------------
		// DMZ
		// ---------------------------------------------------------------
		"dmz_active": optBool("Whether the DMZ host is enabled."),
		"dmz_destination": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IsIPv4Address,
			Description: "LAN IPv4 address that receives all unsolicited inbound traffic. " +
				"Meaningful when `dmz_active` is true; the device reports `0.0.0.0` while disabled.",
		},
		"dmz_subnet": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.IsIPv4Address,
			Description:  "Subnet mask associated with the DMZ destination.",
		},

		// ---------------------------------------------------------------
		// Eco mode
		// ---------------------------------------------------------------
		"eco_mode_active":           optBool("Whether eco mode is enabled."),
		"eco_mode_type":             optInt("Eco mode type, as the device reports it."),
		"eco_mode_schedule_enabled": optBool("Whether eco mode follows its own schedule."),
		"eco_mode_start_time": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.StringMatch(timeOfDayRegexp, "must be a time of day such as 21:00"),
			Description:  "Start of the schedule, as `HH:MM`.",
		},
		"eco_mode_end_time": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ValidateFunc: validation.StringMatch(timeOfDayRegexp, "must be a time of day such as 06:00"),
			Description:  "End of the schedule, as `HH:MM`.",
		},

		// ---------------------------------------------------------------
		// Date and time
		// ---------------------------------------------------------------
		"datetime_ntp_active": optBool("Whether the device takes its time from NTP."),
		"datetime_ntp_servers": {
			Type:        schema.TypeList,
			Optional:    true,
			Computed:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "NTP servers, in the order the device should use them.",
		},
		"datetime_time_zone":              optInt("Time zone, as the index the device uses (its web UI shows the matching name; `datetime_time_zone_name` reports it)."),
		"datetime_time_zone_name":         computedString("Name of the time zone the device reports for `datetime_time_zone`."),
		"datetime_daylight_saving_active": optBool("Whether daylight saving is enabled."),
		"datetime_daylight_saving_start":  optString("Start of daylight saving, in the format the device expects."),
		"datetime_daylight_saving_end":    optString("End of daylight saving, in the format the device expects."),

		// ---------------------------------------------------------------
		// WiFi radios
		// ---------------------------------------------------------------
		"wifi_radio": managedList(
			"Radio settings of a WiFi band. Entries are matched by `band`; a band that is no longer listed keeps its settings.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"band": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringInSlice([]string{"2.4g", "5g"}, false),
					Description:  "Radio band: `2.4g` or `5g`.",
				},
				"active":        optBool("Whether the radio is enabled."),
				"wireless_mode": optString("Supported 802.11 modes, e.g. `802.11b+g+n+ax`."),
				"channel":       optString("Channel number, or `auto`."),
				"bandwidth":     optString("Channel bandwidth in MHz, e.g. `20`, `40`, `80`."),
				"output_power":  optString("Transmit power level, e.g. `high`, `medium`, `low`."),
			}},
		),

		// ---------------------------------------------------------------
		// WiFi SSIDs
		// ---------------------------------------------------------------
		"wifi_ssid": managedList(
			"WiFi network (SSID) on a band. Entries are matched by `band` and `index`. "+
				"Only the primary (0) and secondary (1) slots are manageable; a slot that "+
				"is no longer listed keeps its settings.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"band": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringInSlice([]string{"2.4g", "5g"}, false),
					Description:  "Radio band: `2.4g` or `5g`.",
				},
				"index": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntInSlice([]int{0, 1}),
					Description:  "SSID slot index on the band: `0` (primary) or `1` (secondary).",
				},
				"active": optBool("Whether the SSID is enabled."),
				"name": {
					Type:        schema.TypeString,
					Required:    true,
					Description: "Network name (SSID).",
				},
				"password": {
					Type:      schema.TypeString,
					Optional:  true,
					Sensitive: true,
					Description: "Pre-shared key. Stored in Terraform state; the device returns it as a " +
						"token-keyed envelope, so changes made outside Terraform are not detected.",
				},
				"security_type":  optString("Security mode, e.g. `WPA2-PSK`, `WPA3-SAE` or `WPA3-SAE/WPA2-PSK`."),
				"encryption":     optString("Personal encryption cipher, e.g. `AES`."),
				"group_key":      optInt("Group key rekey interval in seconds."),
				"mfp":            optString("Management frame protection: `capable`, `required` or `disabled`."),
				"hidden_ssid":    optBool("Whether the SSID is hidden."),
				"internet_only":  optBool("Restrict clients to internet access only."),
				"ap_isolate":     optBool("Isolate wireless clients from each other (AP isolation)."),
				"web_ui_access":  optBool("Allow clients to reach the device web UI."),
				"wmf":            optBool("Wireless multicast forwarding."),
				"ft":             optBool("802.11r fast transition."),
				"access_control": optBool("Whether MAC access control is enabled for this SSID."),
				"access_control_allow": optBool("How `access_control_rules` are interpreted: `true` admits only the listed " +
					"addresses (the device UI calls this White List), `false` rejects them (Black List)."),
				"access_control_rules": {
					Type:     schema.TypeSet,
					Optional: true,
					Computed: true,
					Set: func(v interface{}) int {
						return schema.HashString(strings.ToUpper(v.(string)))
					},
					Elem: &schema.Schema{
						Type:         schema.TypeString,
						ValidateFunc: validation.StringMatch(macAddressRegexp, "must be a MAC address such as 00:11:22:33:44:55"),
					},
					Description: "MAC addresses registered in this SSID's access control list. " +
						"This is the complete set: an address the device holds but this list omits is removed.",
				},
				"client_limit": optInt("Maximum number of clients allowed on this SSID (the device's `numClient.set`)."),
				"mac_address":  computedString("BSSID of the SSID."),
				"ssid_type":    computedString("Device classification of the slot (`primary` or `guest`)."),
			}},
		),

		// ---------------------------------------------------------------
		// Port forwarding
		// ---------------------------------------------------------------
		"port_forwarding": managedList(
			"Port forwarding (NAPT) rules. Entries are matched by `ip_address`, `protocol` "+
				"and the external port range. A rule that is no longer listed is deleted; "+
				"rules created outside Terraform are left alone unless they are listed.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"active": optBool("Whether the rule is enabled."),
				"service_type": {
					Type:        schema.TypeString,
					Required:    true,
					Description: "Free-form label for the rule, e.g. `HTTP` or `SSH`.",
				},
				"ip_address": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv4Address,
					Description:  "LAN IPv4 address that receives the forwarded traffic.",
				},
				"protocol": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringInSlice([]string{"tcp", "udp", "tcp/udp"}, false),
					Description:  "Transport protocol: `tcp`, `udp` or `tcp/udp`.",
				},
				"local_port_start": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "First port of the destination (LAN) range.",
				},
				"local_port_end": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "Last port of the destination (LAN) range.",
				},
				"external_port_start": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "First port of the source (WAN) range.",
				},
				"external_port_end": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "Last port of the source (WAN) range.",
				},
			}},
		),

		// ---------------------------------------------------------------
		// Static routes (IPv4)
		// ---------------------------------------------------------------
		"static_route": managedList(
			"IPv4 static routes. Entries are matched by `destination_ip`, `subnet` and "+
				"`gateway`. A route that is no longer listed is deleted; routes created "+
				"outside Terraform are left alone unless they are listed.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"active": optBool("Whether the route is enabled."),
				"destination_ip": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv4Address,
					Description:  "Destination IPv4 network address.",
				},
				"subnet": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv4Address,
					Description:  "Destination subnet mask, e.g. `255.255.255.0`.",
				},
				"gateway": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv4Address,
					Description:  "Next-hop IPv4 address. Must be inside the LAN.",
				},
				"interface": {
					Type:         schema.TypeString,
					Optional:     true,
					Computed:     true,
					ValidateFunc: validation.StringInSlice([]string{"lan", "wan"}, false),
					Description:  "Egress interface: `lan` or `wan`. Defaults to `lan` when omitted.",
				},
				"interface_name": optString("Concrete interface name (e.g. `veip0.1`). Required when `interface` is `wan`; must be omitted for `lan`."),
			}},
		),

		// ---------------------------------------------------------------
		// Static routes (IPv6)
		// ---------------------------------------------------------------
		"static_route_ipv6": managedList(
			"IPv6 static routes. Entries are matched by `destination_ip`, `prefix_length` "+
				"and `gateway`. A route that is no longer listed is deleted; routes created "+
				"outside Terraform are left alone unless they are listed.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"active": optBool("Whether the route is enabled."),
				"destination_ip": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv6Address,
					Description:  "Destination IPv6 network address.",
				},
				"prefix_length": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(0, 128),
					Description:  "Prefix length of the destination network, e.g. `64`. Use `0` for a default route.",
				},
				"gateway": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv6Address,
					Description:  "Next-hop IPv6 address.",
				},
				"interface": {
					Type:         schema.TypeString,
					Optional:     true,
					Computed:     true,
					ValidateFunc: validation.StringInSlice([]string{"lan", "wan"}, false),
					Description:  "Egress interface: `lan` or `wan`. Defaults to `lan` when omitted.",
				},
				"interface_name": optString("Concrete interface name (e.g. `veip0.1`). Required when `interface` is `wan`; must be omitted for `lan`."),
			}},
		),

		// ---------------------------------------------------------------
		// Reserved IP addresses
		// ---------------------------------------------------------------
		"reserved_ip": managedList(
			"DHCP reserved IP addresses (static leases). Entries are matched by "+
				"`mac_address`. A reservation that is no longer listed is deleted. MAC "+
				"addresses are compared case-insensitively.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"mac_address": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringMatch(macAddressRegexp, "must be a MAC address such as AA:BB:CC:DD:EE:FF"),
					Description:  "MAC address of the client.",
				},
				"ip_address": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.IsIPv4Address,
					Description:  "IPv4 address to assign to the client.",
				},
				"device_name": optString("Human readable label for the client. May be normalised by the device."),
			}},
		),

		// ---------------------------------------------------------------
		// Packet filtering
		// ---------------------------------------------------------------
		"packet_filtering": managedList(
			"Packet filter rules. Entries are matched by `family` and `priority` (the "+
				"device's rule index). Unlisted device rules, including the factory "+
				"defaults, are left alone; a listed rule is created only when its "+
				"priority is free.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"family": {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringInSlice([]string{"ipv4", "ipv6"}, false),
					Description:  "Address family the rule lives in: `ipv4` or `ipv6`.",
				},
				"priority": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 32),
					Description:  "Position of the rule in the list, `1`-`32`. Changing it replaces the rule.",
				},
				"filter_type": {
					Type:         schema.TypeString,
					Optional:     true,
					Computed:     true,
					ValidateFunc: validation.StringInSlice([]string{"deny", "allow"}, false),
					Description:  "Whether matching traffic is dropped (`deny`) or admitted (`allow`).",
				},
				"target": {
					Type:         schema.TypeInt,
					Optional:     true,
					Computed:     true,
					ValidateFunc: validation.IntBetween(0, 1),
					Description:  "Direction the rule applies to, as the device reports it (`0` or `1`; the web UI calls it the target interface).",
				},
				"protocol":        optString("Protocol the rule matches, e.g. `tcp`, `udp` or `icmp`."),
				"icmp_type":       optString("ICMP type when `protocol` is `icmp`."),
				"description":     optString("Free-form label the device stores with the rule."),
				"src_type":        optString("How the source address is matched, e.g. `any`."),
				"src_ip_address":  optString("Source address or network. The device keeps a placeholder here even when `src_type` is `any`."),
				"src_start_port":  optInt("First port of the source range."),
				"src_end_port":    optInt("Last port of the source range."),
				"dest_type":       optString("How the destination address is matched, e.g. `any`."),
				"dest_ip_address": optString("Destination address or network. The device keeps a placeholder here even when `dest_type` is `any`."),
				"dest_start_port": optInt("First port of the destination range."),
				"dest_end_port":   optInt("Last port of the destination range."),
			}},
		),

		// ---------------------------------------------------------------
		// Port triggering
		// ---------------------------------------------------------------
		"port_triggering": managedList(
			"Port triggering rules. A rule opens a forwarded range while traffic is seen "+
				"on its triggered range. Entries are matched by their description and the "+
				"two port ranges; a rule that is no longer listed is deleted.",
			&schema.Resource{Schema: map[string]*schema.Schema{
				"active":      optBool("Whether the rule is enabled. A disabled rule stays in the device's list."),
				"description": optString("Free-form label the device stores with the rule."),
				"triggered_protocol": {
					Type:         schema.TypeString,
					Optional:     true,
					Computed:     true,
					ValidateFunc: validation.StringInSlice([]string{"tcp", "udp", "tcp/udp"}, false),
					Description:  "Protocol the triggered range matches, e.g. `tcp`, `udp` or `tcp/udp`.",
				},
				"triggered_start_range": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "First port of the triggered range.",
				},
				"triggered_end_range": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "Last port of the triggered range.",
				},
				"forwarded_protocol": {
					Type:         schema.TypeString,
					Optional:     true,
					Computed:     true,
					ValidateFunc: validation.StringInSlice([]string{"tcp", "udp", "tcp/udp"}, false),
					Description:  "Protocol the forwarded range matches.",
				},
				"forwarded_start_range": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "First port of the forwarded range.",
				},
				"forwarded_end_range": {
					Type:         schema.TypeInt,
					Required:     true,
					ValidateFunc: validation.IntBetween(1, 65535),
					Description:  "Last port of the forwarded range.",
				},
			}},
		),
	}

	return s
}
