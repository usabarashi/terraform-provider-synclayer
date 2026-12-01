---
page_title: "synclayer_sxep200w Resource"
description: |-
  Manages a SyncLayer SXEP200W gateway as a single resource.
---

# synclayer_sxep200w

Manages a SyncLayer SXEP200W gateway as a single resource.

Every setting lives on the one device and is reached over the same authenticated
session, so the provider exposes one resource rather than one per settings page.
Attributes are grouped with a prefix that names the page they belong to
(`lan_`, `wifi_`, `firewall_`, ...).

Configure only what you want to manage. An unconfigured attribute keeps the
value the device reports. Entries a list no longer names are removed from the
device; entries it never named are left alone.

## Example Usage

```terraform
resource "synclayer_sxep200w" "gateway" {
  lan_dhcp_active  = true
  lan_dhcp_start_ip = "192.168.0.100"
  lan_dhcp_end_ip   = "192.168.0.149"

  wifi_radio {
    band      = "2.4g"
    channel   = "auto"
    bandwidth = "20"
  }

  wifi_ssid {
    band     = "2.4g"
    index    = 0
    name     = "home"
    password = var.wifi_password
  }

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
    device_name = "nas"
  }
}

variable "wifi_password" {
  type      = string
  sensitive = true
}
```

## Management model

- **Singleton settings** (everything without a list block) are written only when
  at least one attribute of that group is configured. Each write replays the
  object the device reports and changes only the configured fields, because the
  firmware replaces whole objects.
- **Lists** (`wifi_radio`, `wifi_ssid`, `port_forwarding`, `static_route`,
  `static_route_ipv6`, `reserved_ip`, `packet_filtering`, `port_triggering`)
  are the entries this resource owns. An entry that is removed from the
  configuration is removed from the device. Objects that were never listed
  (rules created in the web UI, the device's factory packet filter rules) are
  left untouched.
- **WiFi radios and SSID slots** cannot be created or deleted. Removing one from
  the configuration disables it.
- **Destroying the resource** removes it from Terraform state and does not
  change the device. A whole-device resource has no neutral value to write
  back, and resetting settings on destroy is not something a single
  configuration should do by accident. Delete individual entries (or set the
  individual attributes) to undo a change.

## Argument Reference

### LAN

- `lan_dhcp_active` (Boolean, Optional) Whether the DHCP server is enabled.
- `lan_dhcp_start_ip` (String, Optional) First address of the DHCP pool.
- `lan_dhcp_end_ip` (String, Optional) Last address of the DHCP pool.
- `lan_dhcp_lease_time` (Number, Optional) DHCP lease time in seconds.
- `lan_dhcp_wins_server` (String, Optional) WINS server handed to DHCP clients.
- `lan_dhcp_assignment` (String, Optional) How addresses are assigned
  (`manual` selects from the registered addresses).

The LAN address (`lan_ip_address`), subnet (`lan_subnet`) and interface MAC
address (`lan_mac_address`) are read-only. Changing them moves the address the
provider reaches the device on, so they are changed in the device web UI.

### WiFi

- `wifi_global_wps_active` (Boolean, Optional) Whether WPS is enabled.
- `wifi_global_mesh_mode` (Number, Optional) Mesh mode: `0` off, `2` mesh agent,
  `3` mesh controller.
- `wifi_global_mesh_backhaul_band` (String, Optional) Band used for the mesh
  backhaul.

`wifi_radio` blocks:

- `band` (String, Required) `2.4g` or `5g`.
- `active` (Boolean, Optional) Whether the radio is enabled.
- `wireless_mode` (String, Optional) Supported 802.11 modes, e.g.
  `802.11b+g+n+ax`.
- `channel` (String, Optional) Channel number, or `auto`.
- `bandwidth` (String, Optional) Channel bandwidth in MHz, e.g. `20`, `40`, `80`.
- `output_power` (String, Optional) Transmit power level.

`wifi_ssid` blocks (matched by `band` and `index`):

- `band` (String, Required) `2.4g` or `5g`.
- `index` (Number, Required) SSID slot: `0` (primary) or `1` (secondary).
- `name` (String, Required) Network name (SSID).
- `password` (String, Optional, Sensitive) Pre-shared key. The device stores it
  as a token-keyed envelope; leave it unset to keep the stored key (the provider
  recovers it and re-encodes it with the live session token).
- `active` (Boolean, Optional) Whether the SSID is enabled.
- `security_type` (String, Optional) Security mode, e.g. `WPA2-PSK`, `WPA3-SAE`.
- `encryption` (String, Optional) Personal encryption cipher, e.g. `AES`.
- `group_key` (Number, Optional) Group key rekey interval in seconds.
- `mfp` (String, Optional) Management frame protection: `capable`, `required`
  or `disabled`.
- `hidden_ssid` (Boolean, Optional) Whether the SSID is hidden.
- `internet_only` (Boolean, Optional) Restrict clients to internet access only.
- `ap_isolate` (Boolean, Optional) Isolate wireless clients from each other.
- `web_ui_access` (Boolean, Optional) Allow clients to reach the device web UI.
- `wmf` (Boolean, Optional) Wireless multicast forwarding.
- `ft` (Boolean, Optional) 802.11r fast transition.
- `access_control` (Boolean, Optional) Whether MAC access control is enabled.
- `access_control_allow` (Boolean, Optional) `true` admits only the listed
  addresses (White List), `false` rejects them (Black List).
- `access_control_rules` (Set of String, Optional) MAC addresses registered for
  this SSID. This is the complete set: an address held by the device but omitted
  here is removed.
- `client_limit` (Number, Optional) Maximum number of clients on this SSID.

> Changing `access_control_allow` while access control is active is refused:
> the device updates the mode and the rule list separately, so the client
> running Terraform can be denied. Set `access_control = false`, apply, then
> re-enable. Changing only the rule list while the mode stays the same is
> allowed, but use a wired management connection if the change could remove the
> client running Terraform.

`mac_address` (BSSID) and `ssid_type` are read-only. `wifi_global_wps_pin` is
read-only.

### Advanced > Network

- `network_option_wan_icmpv4_blocking` (Boolean, Optional) Block ICMPv4 from
  the WAN side.
- `network_option_wan_icmpv6_blocking` (Boolean, Optional) Block ICMPv6.
- `network_option_ipsec_passthrough` (Boolean, Optional) Let IPsec through.
- `network_option_pptp_passthrough` (Boolean, Optional) Let PPTP through.
- `network_option_l2tp_passthrough` (Boolean, Optional) Let L2TP through.
- `network_option_nat_tcp_timer` (Number, Optional) TCP NAT/SPI timeout.
- `network_option_nat_udp_timer` (Number, Optional) UDP NAT/SPI timeout.
- `network_option_remote_access_enabled` (Boolean, Optional) Offer management
  from the WAN side.
- `network_option_secure_access_enabled` (Boolean, Optional) Offer HTTPS
  management from the WAN side.
- `network_option_management_port` (Number, Optional) WAN management port. The
  device keeps one port for both services; changing it restarts the web service
  and drops the connection that writes it.
- `network_option_multicast` (Boolean, Optional) Allow multicast.
- `network_option_alg_enabled` (Set of String, Optional) ALG helpers to leave
  enabled, by service code. This is the complete set: a helper the device offers
  but this set omits is switched off.

### Firewall

- `firewall_ipv4_active` (Boolean, Optional) Whether the IPv4 firewall is on.
- `firewall_ipv4_level` (String, Optional) Preset rule level: `low`, `medium`,
  `high`.
- `firewall_ipv4_block_fragmented_ip_packets` (Boolean, Optional)
- `firewall_ipv4_block_port_scan_detection` (Boolean, Optional)
- `firewall_ipv4_block_ip_flood` (Boolean, Optional)
- `firewall_ipv4_block_ip_spoofing` (Boolean, Optional)
- `firewall_ipv6_active` (Boolean, Optional) Whether the IPv6 firewall is on.

### UPnP

- `upnp_active` (Boolean, Optional) Whether UPnP is enabled.
- `upnp_interval` (Number, Optional) Announcement interval in seconds.
- `upnp_ttl` (Number, Optional) Time to live of announcements, in hops.

### DDNS

- `ddns_active` (Boolean, Optional) Whether the DDNS client is enabled.
- `ddns_provider_name` (String, Optional) Provider name as the device reports
  it, e.g. `DynDNS`, `NoIP`, `User Define`.
- `ddns_username` (String, Optional) Account username (or token).
- `ddns_password` (String, Optional, Sensitive) Account password. Write-only.
- `ddns_token` (String, Optional, Sensitive) Account token.
- `ddns_hostname` (String, Optional) Hostname to register.
- `ddns_url` (String, Optional) Update URL. Omitted: the provider's default is
  used. Authoritative only for the `User Define` provider.

> The password is write-only. If the device applies a change but the response is
> lost, the provider cannot tell and keeps the last confirmed password. If
> Terraform still plans the intended password change, retry it; if the plan is
> empty, reset the password directly on the gateway, because applying an empty
> plan will not send it.

Read-only: `ddns_resolved_url`, `ddns_connection_status`, `ddns_ip_address`.

### DMZ

- `dmz_active` (Boolean, Optional) Whether the DMZ host is enabled.
- `dmz_destination` (String, Optional) LAN IPv4 address that receives inbound
  traffic.
- `dmz_subnet` (String, Optional) Subnet mask for the destination.

### Eco mode

- `eco_mode_active` (Boolean, Optional) Whether eco mode is enabled.
- `eco_mode_type` (Number, Optional) Eco mode type, as the device reports it.
- `eco_mode_schedule_enabled` (Boolean, Optional) Whether eco mode follows its
  schedule.
- `eco_mode_start_time` (String, Optional) Schedule start, `HH:MM`.
- `eco_mode_end_time` (String, Optional) Schedule end, `HH:MM`.

The device accepts an eco write before applying it; the provider waits (bounded)
for the change to become visible and reports an apply that never lands.

### Date and time

- `datetime_ntp_active` (Boolean, Optional) Whether the device uses NTP.
- `datetime_ntp_servers` (List of String, Optional) NTP servers, in order.
- `datetime_time_zone` (Number, Optional) Time zone index the device uses.
- `datetime_daylight_saving_active` (Boolean, Optional)
- `datetime_daylight_saving_start` (String, Optional) Start, in the device's
  format.
- `datetime_daylight_saving_end` (String, Optional) End, in the device's format.

`datetime_time_zone_name` is read-only. The current clock is not exposed: it
comes from NTP and is not a setting.

### Port forwarding

`port_forwarding` blocks are matched by `ip_address`, `protocol` and the
external port range.

- `service_type` (String, Required) Label, e.g. `HTTP`.
- `ip_address` (String, Required) LAN IPv4 destination.
- `protocol` (String, Required) `tcp`, `udp` or `tcp/udp`.
- `local_port_start`, `local_port_end` (Number, Required) Destination range.
- `external_port_start`, `external_port_end` (Number, Required) Source range.
- `active` (Boolean, Optional) Whether the rule is enabled; defaults to `true`
  when omitted on a new rule.

### Static routes

`static_route` blocks are matched by `destination_ip`, `subnet` and `gateway`.
`static_route_ipv6` blocks are matched by `destination_ip`, `prefix_length` and
`gateway`.

IPv4:

- `destination_ip` (String, Required) Network address.
- `subnet` (String, Required) Netmask.
- `gateway` (String, Required) Next hop.
- `interface` (String, Optional) `lan` or `wan`; defaults to `lan`.
- `interface_name` (String, Optional) Concrete interface, required for `wan`
  and forbidden for `lan`.
- `active` (Boolean, Optional) Whether the route is enabled.

IPv6 uses `prefix_length` (Number, Required, `0`-`128`) instead of `subnet`.

### Reserved IP addresses

`reserved_ip` blocks are matched by `mac_address` (case-insensitive).

- `mac_address` (String, Required) MAC address of the client.
- `ip_address` (String, Required) IPv4 address to assign.
- `device_name` (String, Optional) Label stored with the reservation.

### Packet filtering

`packet_filtering` blocks are matched by `family` and `priority` (the device's
rule index). A listed rule is created only when that family's priority is free.
Ownership is the key tracked in Terraform state, not proof of who created the
current rule: a rule replaced out of band at a tracked key is treated as an
edit. An occupied priority whose key is not in state is refused. The device's
factory rules are left alone unless they were managed here before.

There is no per-rule import: to manage a priority already occupied, choose a
free priority or remove the existing rule in the device web UI first. The same
applies when migrating a packet filter from the old per-page resource:
detaching the old resource from state does not transfer ownership of the device
rule.

- `family` (String, Required) `ipv4` or `ipv6`.
- `priority` (Number, Required) `1`-`32`.
- `filter_type` (String, Optional) `deny` or `allow`.
- `target` (Number, Optional) Direction reported by the device (`0` or `1`).
- `protocol` (String, Optional) e.g. `tcp`, `udp`, `icmp`.
- `icmp_type` (String, Optional)
- `description` (String, Optional)
- `src_type`, `src_ip_address`, `src_start_port`, `src_end_port` (Optional)
- `dest_type`, `dest_ip_address`, `dest_start_port`, `dest_end_port` (Optional)

### Port triggering

`port_triggering` blocks are matched by their description and the two port
ranges. Changing one of those values replaces the rule.

- `active` (Boolean, Optional) Whether the rule is enabled.
- `description` (String, Optional) Label stored with the rule.
- `triggered_protocol` (String, Optional) `tcp` (default), `udp` or `tcp/udp`.
- `triggered_start_range`, `triggered_end_range` (Number, Required)
- `forwarded_protocol` (String, Optional) `tcp` (default), `udp` or `tcp/udp`.
- `forwarded_start_range`, `forwarded_end_range` (Number, Required)

The device-wide port triggering switch is not managed here.

## Import

The resource can be imported with any id; the provider reads the device's
singleton settings into state. Lists are not discovered by import: declare the
entries you want to manage and the first plan will show what it would create.

```sh
terraform import synclayer_sxep200w.gateway sxep200w
```
