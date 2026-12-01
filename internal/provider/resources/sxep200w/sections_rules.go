package sxep200w

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

func stringField(block map[string]interface{}, name string) string {
	v, _ := block[name].(string)
	return v
}

func intField(block map[string]interface{}, name string) int {
	v, _ := block[name].(int)
	return v
}

func boolField(block map[string]interface{}, name string) bool {
	v, _ := block[name].(bool)
	return v
}

func mapsOf(v interface{}) []map[string]interface{} {
	items, _ := v.([]interface{})
	out := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		if block, ok := item.(map[string]interface{}); ok {
			out = append(out, block)
		}
	}
	return out
}

func priorItems(d *schema.ResourceData, name string) []map[string]interface{} {
	old, _ := d.GetChange(name)
	return mapsOf(old)
}

type portForwardKey struct {
	protocol   string
	ipAddress  string
	externalLo int
	externalHi int
}

func (k portForwardKey) String() string {
	return fmt.Sprintf("%s|%s|%d|%d", k.protocol, k.ipAddress, k.externalLo, k.externalHi)
}

func portForwardKeyOf(block map[string]interface{}) portForwardKey {
	return portForwardKey{
		protocol:   stringField(block, "protocol"),
		ipAddress:  stringField(block, "ip_address"),
		externalLo: intField(block, "external_port_start"),
		externalHi: intField(block, "external_port_end"),
	}
}

func portForwardKeyOfRule(rule synclayer.PortForwardingRule) string {
	return portForwardKey{
		protocol:   rule.Protocol,
		ipAddress:  rule.IPAddress,
		externalLo: rule.ExternalPort.Start,
		externalHi: rule.ExternalPort.End,
	}.String()
}

func portForwardingRuleEqual(a, b synclayer.PortForwardingRule) bool {
	return a.Active == b.Active && a.ServiceType == b.ServiceType && a.IPAddress == b.IPAddress &&
		a.Protocol == b.Protocol && a.LocalPort == b.LocalPort && a.ExternalPort == b.ExternalPort
}

func portForwardingRule(block map[string]interface{}, current *synclayer.PortForwardingRule) synclayer.PortForwardingRule {
	rule := synclayer.PortForwardingRule{
		Active:      true,
		ServiceType: stringField(block, "service_type"),
		IPAddress:   stringField(block, "ip_address"),
		Protocol:    stringField(block, "protocol"),
		LocalPort: synclayer.PortRange{
			Start: intField(block, "local_port_start"),
			End:   intField(block, "local_port_end"),
		},
		ExternalPort: synclayer.PortRange{
			Start: intField(block, "external_port_start"),
			End:   intField(block, "external_port_end"),
		},
	}
	if current != nil {
		rule.ID = current.ID
		rule.Active = current.Active
	}
	return rule
}

func applyPortForwarding(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("port_forwarding") {
		return nil
	}
	_, _, known := rawList(raw, "port_forwarding")
	if !known {
		return nil
	}

	desired := mapsOf(d.Get("port_forwarding"))
	oldItems := priorItems(d, "port_forwarding")
	if len(desired) == 0 && len(oldItems) == 0 {
		return nil
	}

	current, err := client.ListPortForwarding(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, portForwardKeyOfRule, "port forwarding rule")
	if err != nil {
		return err
	}

	desiredKeys, err := collectKeys(desired, func(block map[string]interface{}) string {
		return portForwardKeyOf(block).String()
	}, "port_forwarding")
	if err != nil {
		return err
	}
	for i, block := range desired {
		key := portForwardKeyOf(block).String()

		existing, found := byKey[key]
		var currentRule *synclayer.PortForwardingRule
		if found {
			currentRule = &existing
		}
		rule := portForwardingRule(block, currentRule)

		elem := rawElement(raw, "port_forwarding", i)
		if set, _ := attrConfigured(elem, "active"); set {
			rule.Active = boolField(block, "active")
		}

		if found {
			if !portForwardingRuleEqual(existing, rule) {
				if err := client.UpdatePortForwarding(ctx, existing.ID, rule); err != nil {
					return err
				}
			}
		} else {
			if _, err := client.CreatePortForwarding(ctx, rule); err != nil {
				return err
			}
		}
		markReconciled(reconciled, "port_forwarding", key)
	}

	for _, block := range oldItems {
		key := portForwardKeyOf(block).String()
		if desiredKeys[key] {
			continue
		}
		if rule, ok := byKey[key]; ok {
			if err := client.DeletePortForwarding(ctx, rule.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func readPortForwarding(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	state := mapsOf(d.Get("port_forwarding"))
	if len(state) == 0 {
		return d.Set("port_forwarding", []interface{}{})
	}

	current, err := client.ListPortForwarding(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, portForwardKeyOfRule, "port forwarding rule")
	if err != nil {
		return err
	}

	out := make([]interface{}, 0, len(state))
	for _, block := range state {
		key := portForwardKeyOf(block).String()
		rule, ok := byKey[key]
		if !ok {
			continue
		}
		out = append(out, map[string]interface{}{
			"active":              rule.Active,
			"service_type":        rule.ServiceType,
			"ip_address":          rule.IPAddress,
			"protocol":            rule.Protocol,
			"local_port_start":    rule.LocalPort.Start,
			"local_port_end":      rule.LocalPort.End,
			"external_port_start": rule.ExternalPort.Start,
			"external_port_end":   rule.ExternalPort.End,
		})
	}
	return d.Set("port_forwarding", out)
}

func staticRouteKeyOf(block map[string]interface{}) string {
	return fmt.Sprintf("%s|%s|%s",
		stringField(block, "destination_ip"),
		stringField(block, "subnet"),
		stringField(block, "gateway"),
	)
}

func staticRouteKey(route synclayer.StaticRoute) string {
	return fmt.Sprintf("%s|%s|%s", route.DestinationIP, route.Subnet, route.Gateway)
}

func staticRouteChanged(current, want synclayer.StaticRoute) bool {
	if current.Active != want.Active || current.DestinationIP != want.DestinationIP ||
		current.Subnet != want.Subnet || current.Gateway != want.Gateway ||
		current.Interface != want.Interface {
		return true
	}
	return want.Interface != 0 && current.IfName != want.IfName
}

func staticRouteFrom(block map[string]interface{}, elem cty.Value, current *synclayer.StaticRoute) (synclayer.StaticRoute, error) {
	route := synclayer.StaticRoute{
		Active:        true,
		DestinationIP: stringField(block, "destination_ip"),
		Subnet:        stringField(block, "subnet"),
		Gateway:       stringField(block, "gateway"),
	}
	if current != nil {
		route = *current
	}

	iface := "lan"
	if current != nil && current.Interface != 0 {
		iface = "wan"
	}
	if set, _ := attrConfigured(elem, "interface"); set {
		iface = stringField(block, "interface")
	}
	if set, _ := attrConfigured(elem, "active"); set {
		route.Active = boolField(block, "active")
	}

	route.Interface = 0
	route.IfName = ""
	if iface == "wan" {
		route.Interface = 1
		if set, _ := attrConfigured(elem, "interface_name"); set {
			route.IfName = stringField(block, "interface_name")
		} else if current != nil && current.Interface != 0 {
			route.IfName = current.IfName
		}
		if route.IfName == "" {
			return route, fmt.Errorf("interface_name is required when interface is \"wan\"")
		}
	}
	return route, nil
}

func applyStaticRoutes(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("static_route") {
		return nil
	}
	_, _, known := rawList(raw, "static_route")
	if !known {
		return nil
	}

	desired := mapsOf(d.Get("static_route"))
	oldItems := priorItems(d, "static_route")
	if len(desired) == 0 && len(oldItems) == 0 {
		return nil
	}

	current, err := client.ListStaticRoutes(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, staticRouteKey, "static route")
	if err != nil {
		return err
	}

	desiredKeys, err := collectKeys(desired, staticRouteKeyOf, "static_route")
	if err != nil {
		return err
	}
	for i, block := range desired {
		key := staticRouteKeyOf(block)

		existing, found := byKey[key]
		var currentRoute *synclayer.StaticRoute
		if found {
			currentRoute = &existing
		}
		route, err := staticRouteFrom(block, rawElement(raw, "static_route", i), currentRoute)
		if err != nil {
			return err
		}

		if found {
			if staticRouteChanged(existing, route) {
				if _, err := client.UpdateStaticRoute(ctx, existing.ID, route); err != nil {
					return err
				}
			}
		} else {
			if _, err := client.CreateStaticRoute(ctx, route); err != nil {
				return err
			}
		}
		markReconciled(reconciled, "static_route", key)
	}

	for _, block := range oldItems {
		key := staticRouteKeyOf(block)
		if desiredKeys[key] {
			continue
		}
		if route, ok := byKey[key]; ok {
			if err := client.DeleteStaticRoute(ctx, route.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func readStaticRoutes(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	state := mapsOf(d.Get("static_route"))
	if len(state) == 0 {
		return d.Set("static_route", []interface{}{})
	}

	current, err := client.ListStaticRoutes(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, staticRouteKey, "static route")
	if err != nil {
		return err
	}

	out := make([]interface{}, 0, len(state))
	for _, block := range state {
		route, ok := byKey[staticRouteKeyOf(block)]
		if !ok {
			continue
		}
		iface := "lan"
		ifName := ""
		if route.Interface != 0 {
			iface = "wan"
			ifName = route.IfName
		}
		out = append(out, map[string]interface{}{
			"active":         route.Active,
			"destination_ip": route.DestinationIP,
			"subnet":         route.Subnet,
			"gateway":        route.Gateway,
			"interface":      iface,
			"interface_name": ifName,
		})
	}
	return d.Set("static_route", out)
}

func staticRouteIPv6KeyOf(block map[string]interface{}) string {
	return fmt.Sprintf("%s|%d|%s",
		stringField(block, "destination_ip"),
		intField(block, "prefix_length"),
		stringField(block, "gateway"),
	)
}

func staticRouteIPv6Key(route synclayer.StaticRouteIPv6) string {
	return fmt.Sprintf("%s|%d|%s", route.DestinationIP, route.PrefixLength, route.Gateway)
}

func staticRouteIPv6Changed(current, want synclayer.StaticRouteIPv6) bool {
	if current.Active != want.Active || current.DestinationIP != want.DestinationIP ||
		current.PrefixLength != want.PrefixLength || current.Gateway != want.Gateway ||
		current.Interface != want.Interface {
		return true
	}
	return want.Interface != 0 && current.IfName != want.IfName
}

func staticRouteIPv6From(block map[string]interface{}, elem cty.Value, current *synclayer.StaticRouteIPv6) (synclayer.StaticRouteIPv6, error) {
	route := synclayer.StaticRouteIPv6{
		Active:        true,
		DestinationIP: stringField(block, "destination_ip"),
		PrefixLength:  intField(block, "prefix_length"),
		Gateway:       stringField(block, "gateway"),
	}
	if current != nil {
		route = *current
	}

	iface := "lan"
	if current != nil && current.Interface != 0 {
		iface = "wan"
	}
	if set, _ := attrConfigured(elem, "interface"); set {
		iface = stringField(block, "interface")
	}
	if set, _ := attrConfigured(elem, "active"); set {
		route.Active = boolField(block, "active")
	}

	route.Interface = 0
	route.IfName = ""
	if iface == "wan" {
		route.Interface = 1
		if set, _ := attrConfigured(elem, "interface_name"); set {
			route.IfName = stringField(block, "interface_name")
		} else if current != nil && current.Interface != 0 {
			route.IfName = current.IfName
		}
		if route.IfName == "" {
			return route, fmt.Errorf("interface_name is required when interface is \"wan\"")
		}
	}
	return route, nil
}

func applyStaticRoutesIPv6(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("static_route_ipv6") {
		return nil
	}
	_, _, known := rawList(raw, "static_route_ipv6")
	if !known {
		return nil
	}

	desired := mapsOf(d.Get("static_route_ipv6"))
	oldItems := priorItems(d, "static_route_ipv6")
	if len(desired) == 0 && len(oldItems) == 0 {
		return nil
	}

	current, err := client.ListStaticRoutesIPv6(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, staticRouteIPv6Key, "IPv6 static route")
	if err != nil {
		return err
	}

	desiredKeys, err := collectKeys(desired, staticRouteIPv6KeyOf, "static_route_ipv6")
	if err != nil {
		return err
	}
	for i, block := range desired {
		key := staticRouteIPv6KeyOf(block)

		existing, found := byKey[key]
		var currentRoute *synclayer.StaticRouteIPv6
		if found {
			currentRoute = &existing
		}
		route, err := staticRouteIPv6From(block, rawElement(raw, "static_route_ipv6", i), currentRoute)
		if err != nil {
			return err
		}

		if found {
			if staticRouteIPv6Changed(existing, route) {
				if _, err := client.UpdateStaticRouteIPv6(ctx, existing.ID, route); err != nil {
					return err
				}
			}
		} else {
			if _, err := client.CreateStaticRouteIPv6(ctx, route); err != nil {
				return err
			}
		}
		markReconciled(reconciled, "static_route_ipv6", key)
	}

	for _, block := range oldItems {
		key := staticRouteIPv6KeyOf(block)
		if desiredKeys[key] {
			continue
		}
		if route, ok := byKey[key]; ok {
			if err := client.DeleteStaticRouteIPv6(ctx, route.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func readStaticRoutesIPv6(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	state := mapsOf(d.Get("static_route_ipv6"))
	if len(state) == 0 {
		return d.Set("static_route_ipv6", []interface{}{})
	}

	current, err := client.ListStaticRoutesIPv6(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, staticRouteIPv6Key, "IPv6 static route")
	if err != nil {
		return err
	}

	out := make([]interface{}, 0, len(state))
	for _, block := range state {
		route, ok := byKey[staticRouteIPv6KeyOf(block)]
		if !ok {
			continue
		}
		iface := "lan"
		ifName := ""
		if route.Interface != 0 {
			iface = "wan"
			ifName = route.IfName
		}
		out = append(out, map[string]interface{}{
			"active":         route.Active,
			"destination_ip": route.DestinationIP,
			"prefix_length":  route.PrefixLength,
			"gateway":        route.Gateway,
			"interface":      iface,
			"interface_name": ifName,
		})
	}
	return d.Set("static_route_ipv6", out)
}

func reservedIPKeyOf(block map[string]interface{}) string {
	return strings.ToUpper(stringField(block, "mac_address"))
}

func reservedIPKey(rule synclayer.ReservedIP) string {
	return strings.ToUpper(rule.MacAddress)
}

func reservedIPEqual(a, b synclayer.ReservedIP) bool {
	return strings.EqualFold(a.MacAddress, b.MacAddress) && a.IPAddress == b.IPAddress && a.DeviceName == b.DeviceName
}

func applyReservedIPs(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("reserved_ip") {
		return nil
	}
	_, _, known := rawList(raw, "reserved_ip")
	if !known {
		return nil
	}

	desired := mapsOf(d.Get("reserved_ip"))
	oldItems := priorItems(d, "reserved_ip")
	if len(desired) == 0 && len(oldItems) == 0 {
		return nil
	}

	current, err := client.ListReservedIPs(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, reservedIPKey, "DHCP reservation")
	if err != nil {
		return err
	}

	desiredKeys, err := collectKeys(desired, reservedIPKeyOf, "reserved_ip")
	if err != nil {
		return err
	}
	for i, block := range desired {
		key := reservedIPKeyOf(block)

		existing, found := byKey[key]
		rule := synclayer.ReservedIP{
			MacAddress: stringField(block, "mac_address"),
			IPAddress:  stringField(block, "ip_address"),
			DeviceName: stringField(block, "device_name"),
		}
		if found {
			rule.ID = existing.ID
			if set, _ := attrConfigured(rawElement(raw, "reserved_ip", i), "device_name"); !set {
				rule.DeviceName = existing.DeviceName
			}
			if !reservedIPEqual(existing, rule) {
				if err := client.UpdateReservedIP(ctx, existing.ID, rule); err != nil {
					return err
				}
			}
		} else {
			if _, err := client.CreateReservedIP(ctx, rule); err != nil {
				return err
			}
		}
		markReconciled(reconciled, "reserved_ip", key)
	}

	for _, block := range oldItems {
		key := reservedIPKeyOf(block)
		if desiredKeys[key] {
			continue
		}
		if rule, ok := byKey[key]; ok {
			if err := client.DeleteReservedIP(ctx, rule.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func readReservedIPs(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	state := mapsOf(d.Get("reserved_ip"))
	if len(state) == 0 {
		return d.Set("reserved_ip", []interface{}{})
	}

	current, err := client.ListReservedIPs(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, reservedIPKey, "DHCP reservation")
	if err != nil {
		return err
	}

	out := make([]interface{}, 0, len(state))
	for _, block := range state {
		rule, ok := byKey[reservedIPKeyOf(block)]
		if !ok {
			continue
		}
		out = append(out, map[string]interface{}{
			"mac_address": rule.MacAddress,
			"ip_address":  rule.IPAddress,
			"device_name": rule.DeviceName,
		})
	}
	return d.Set("reserved_ip", out)
}

func packetFilterKeyOf(block map[string]interface{}) string {
	return fmt.Sprintf("%s/%d", stringField(block, "family"), intField(block, "priority"))
}

func accessControlRuleEqual(a, b synclayer.AccessControlRule) bool {
	return a.Index == b.Index && a.Active == b.Active && a.FilterType == b.FilterType &&
		a.Target == b.Target && a.Protocol == b.Protocol && a.ICMPType == b.ICMPType &&
		a.Description == b.Description && a.Src == b.Src && a.Dest == b.Dest
}

func packetFilterFrom(block map[string]interface{}, elem cty.Value, current *synclayer.AccessControlRule) synclayer.AccessControlRule {
	rule := synclayer.AccessControlRule{
		// A rule the device holds is always active; it has no disabled state.
		Active: true,
		Index:  intField(block, "priority"),
	}
	if current != nil {
		rule = *current
	}

	if set, _ := attrConfigured(elem, "filter_type"); set {
		rule.FilterType = stringField(block, "filter_type")
	}
	if set, _ := attrConfigured(elem, "target"); set {
		rule.Target = intField(block, "target")
	}
	if set, _ := attrConfigured(elem, "protocol"); set {
		rule.Protocol = stringField(block, "protocol")
	}
	if set, _ := attrConfigured(elem, "icmp_type"); set {
		rule.ICMPType = stringField(block, "icmp_type")
	}
	if set, _ := attrConfigured(elem, "description"); set {
		rule.Description = stringField(block, "description")
	}
	if set, _ := attrConfigured(elem, "src_type"); set {
		rule.Src.Type = stringField(block, "src_type")
	}
	if set, _ := attrConfigured(elem, "src_ip_address"); set {
		rule.Src.IPAddress = stringField(block, "src_ip_address")
	}
	if set, _ := attrConfigured(elem, "src_start_port"); set {
		rule.Src.StartPort = intField(block, "src_start_port")
	}
	if set, _ := attrConfigured(elem, "src_end_port"); set {
		rule.Src.EndPort = intField(block, "src_end_port")
	}
	if set, _ := attrConfigured(elem, "dest_type"); set {
		rule.Dest.Type = stringField(block, "dest_type")
	}
	if set, _ := attrConfigured(elem, "dest_ip_address"); set {
		rule.Dest.IPAddress = stringField(block, "dest_ip_address")
	}
	if set, _ := attrConfigured(elem, "dest_start_port"); set {
		rule.Dest.StartPort = intField(block, "dest_start_port")
	}
	if set, _ := attrConfigured(elem, "dest_end_port"); set {
		rule.Dest.EndPort = intField(block, "dest_end_port")
	}
	return rule
}

func applyPacketFiltering(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("packet_filtering") {
		return nil
	}
	_, _, known := rawList(raw, "packet_filtering")
	if !known {
		return nil
	}

	desired := mapsOf(d.Get("packet_filtering"))
	oldItems := priorItems(d, "packet_filtering")
	if len(desired) == 0 && len(oldItems) == 0 {
		return nil
	}

	desiredKeys, err := collectKeys(desired, packetFilterKeyOf, "packet_filtering")
	if err != nil {
		return err
	}

	// Resolve every desired priority before deleting anything: a refused create
	// must not leave the old priority deleted.
	existingByKey, err := packetFilteringExisting(ctx, client, d)
	if err != nil {
		return err
	}

	priorKeys := packetFilteringPriorKeys(d)
	if err := validatePacketFilterOwnership(desired, existingByKey, priorKeys); err != nil {
		return err
	}

	// Remove what this resource managed before and no longer lists first: a
	// new rule may reuse a priority that an old one is vacating.
	for _, block := range oldItems {
		key := packetFilterKeyOf(block)
		if desiredKeys[key] {
			continue
		}
		family := stringField(block, "family")
		priority := intField(block, "priority")
		existing, err := client.GetAccessControlRule(ctx, family, priority)
		if err != nil {
			return err
		}
		if existing == nil {
			continue
		}
		if err := client.DeleteAccessControlRule(ctx, family, priority); err != nil {
			return err
		}
	}

	for i, block := range desired {
		family := stringField(block, "family")
		priority := intField(block, "priority")
		key := packetFilterKeyOf(block)
		current := existingByKey[key]

		rule := packetFilterFrom(block, rawElement(raw, "packet_filtering", i), current)
		if current != nil {
			if !priorKeys[key] {
				return fmt.Errorf("packet filter priority %d in %s is already used (by a rule described as %q): choose another priority, or remove the existing rule in the device web UI first; the provider only updates packet filter rules already tracked in its state", priority, family, current.Description)
			}
			if !accessControlRuleEqual(*current, rule) {
				if err := client.UpdateAccessControlRule(ctx, family, priority, rule); err != nil {
					return err
				}
			}
		} else {
			if err := client.CreateAccessControlRule(ctx, family, rule); err != nil {
				return err
			}
		}
		markReconciled(reconciled, "packet_filtering", key)
	}
	return nil
}

func readPacketFiltering(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	state := mapsOf(d.Get("packet_filtering"))
	if len(state) == 0 {
		return d.Set("packet_filtering", []interface{}{})
	}

	out := make([]interface{}, 0, len(state))
	for _, block := range state {
		family := stringField(block, "family")
		priority := intField(block, "priority")
		rule, err := client.GetAccessControlRule(ctx, family, priority)
		if err != nil {
			return err
		}
		if rule == nil {
			continue
		}
		out = append(out, map[string]interface{}{
			"family":          family,
			"priority":        rule.Index,
			"filter_type":     rule.FilterType,
			"target":          rule.Target,
			"protocol":        rule.Protocol,
			"icmp_type":       rule.ICMPType,
			"description":     rule.Description,
			"src_type":        rule.Src.Type,
			"src_ip_address":  rule.Src.IPAddress,
			"src_start_port":  rule.Src.StartPort,
			"src_end_port":    rule.Src.EndPort,
			"dest_type":       rule.Dest.Type,
			"dest_ip_address": rule.Dest.IPAddress,
			"dest_start_port": rule.Dest.StartPort,
			"dest_end_port":   rule.Dest.EndPort,
		})
	}
	return d.Set("packet_filtering", out)
}

func stringOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func portTriggeringKeyOf(rule synclayer.PortTriggeringRule) string {
	triggered := rule.Triggered
	forwarded := rule.Forwarded
	return strings.Join([]string{
		rule.Description,
		triggered.Protocol, strconv.Itoa(triggered.StartRange), strconv.Itoa(triggered.EndRange),
		forwarded.Protocol, strconv.Itoa(forwarded.StartRange), strconv.Itoa(forwarded.EndRange),
	}, "|")
}

func portTriggeringFrom(block map[string]interface{}, elem cty.Value, current *synclayer.PortTriggeringRule) synclayer.PortTriggeringRule {
	rule := synclayer.PortTriggeringRule{
		Active:      true,
		Description: stringField(block, "description"),
		Triggered: synclayer.PortTriggeringRange{
			Protocol:   stringOr(stringField(block, "triggered_protocol"), "tcp"),
			StartRange: intField(block, "triggered_start_range"),
			EndRange:   intField(block, "triggered_end_range"),
		},
		Forwarded: synclayer.PortTriggeringRange{
			Protocol:   stringOr(stringField(block, "forwarded_protocol"), "tcp"),
			StartRange: intField(block, "forwarded_start_range"),
			EndRange:   intField(block, "forwarded_end_range"),
		},
	}
	if current != nil {
		rule = *current
	}

	if set, _ := attrConfigured(elem, "active"); set {
		rule.Active = boolField(block, "active")
	}
	if set, _ := attrConfigured(elem, "description"); set {
		rule.Description = stringField(block, "description")
	}
	if set, _ := attrConfigured(elem, "triggered_protocol"); set {
		rule.Triggered.Protocol = stringField(block, "triggered_protocol")
	}
	if set, _ := attrConfigured(elem, "forwarded_protocol"); set {
		rule.Forwarded.Protocol = stringField(block, "forwarded_protocol")
	}
	return rule
}

func applyPortTriggering(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("port_triggering") {
		return nil
	}
	_, _, known := rawList(raw, "port_triggering")
	if !known {
		return nil
	}

	desiredBlocks := mapsOf(d.Get("port_triggering"))
	oldItems := priorItems(d, "port_triggering")
	if len(desiredBlocks) == 0 && len(oldItems) == 0 {
		return nil
	}

	current, err := client.ListPortTriggeringRules(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, portTriggeringKeyOf, "port triggering rule")
	if err != nil {
		return err
	}

	desiredKeys := make(map[string]bool, len(desiredBlocks))
	wants := make([]synclayer.PortTriggeringRule, len(desiredBlocks))
	for i, block := range desiredBlocks {
		want := portTriggeringFrom(block, rawElement(raw, "port_triggering", i), nil)
		wants[i] = want
		key := portTriggeringKeyOf(want)
		if desiredKeys[key] {
			return fmt.Errorf("port_triggering lists the rule %q more than once", stringField(block, "description"))
		}
		desiredKeys[key] = true
	}

	for i, block := range desiredBlocks {
		want := wants[i]
		key := portTriggeringKeyOf(want)
		elem := rawElement(raw, "port_triggering", i)

		if existing, found := byKey[key]; found {
			rule := portTriggeringFrom(block, elem, &existing)
			if rule != existing {
				if err := client.UpdatePortTriggeringRule(ctx, existing.ID, rule); err != nil {
					return err
				}
			}
		} else if _, err := client.CreatePortTriggeringRule(ctx, want); err != nil {
			return err
		}
		markReconciled(reconciled, "port_triggering", key)
	}

	for _, block := range oldItems {
		prior := portTriggeringFrom(block, cty.NullVal(cty.EmptyObject), nil)
		key := portTriggeringKeyOf(prior)
		if desiredKeys[key] {
			continue
		}
		if rule, ok := byKey[key]; ok {
			if err := client.DeletePortTriggeringRule(ctx, rule.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func readPortTriggering(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	state := mapsOf(d.Get("port_triggering"))
	if len(state) == 0 {
		return d.Set("port_triggering", []interface{}{})
	}

	current, err := client.ListPortTriggeringRules(ctx)
	if err != nil {
		return err
	}
	byKey, err := uniqueBy(current, portTriggeringKeyOf, "port triggering rule")
	if err != nil {
		return err
	}

	out := make([]interface{}, 0, len(state))
	for _, block := range state {
		prior := portTriggeringFrom(block, cty.NullVal(cty.EmptyObject), nil)
		rule, ok := byKey[portTriggeringKeyOf(prior)]
		if !ok {
			continue
		}
		out = append(out, map[string]interface{}{
			"active":                rule.Active,
			"description":           rule.Description,
			"triggered_protocol":    rule.Triggered.Protocol,
			"triggered_start_range": rule.Triggered.StartRange,
			"triggered_end_range":   rule.Triggered.EndRange,
			"forwarded_protocol":    rule.Forwarded.Protocol,
			"forwarded_start_range": rule.Forwarded.StartRange,
			"forwarded_end_range":   rule.Forwarded.EndRange,
		})
	}
	return d.Set("port_triggering", out)
}

// preflightConfigured checks every identity the configured lists rely on before
// the first write. A duplicate or an occupied slot found after one section has
// been applied would leave the device partly changed, and Terraform would have
// no way to tell which half went through. The device lists are read twice (here
// and in the section apply); the extra requests are the price of that safety.
func preflightConfigured(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if err := preflightList(ctx, d, raw, "port_forwarding",
		func() ([]synclayer.PortForwardingRule, error) { return client.ListPortForwarding(ctx) },
		portForwardKeyOfRule,
		func(block map[string]interface{}) string { return portForwardKeyOf(block).String() },
		"port forwarding rule",
	); err != nil {
		return err
	}
	if err := preflightList(ctx, d, raw, "static_route",
		func() ([]synclayer.StaticRoute, error) { return client.ListStaticRoutes(ctx) },
		staticRouteKey, staticRouteKeyOf, "static route",
	); err != nil {
		return err
	}
	if err := preflightList(ctx, d, raw, "static_route_ipv6",
		func() ([]synclayer.StaticRouteIPv6, error) { return client.ListStaticRoutesIPv6(ctx) },
		staticRouteIPv6Key, staticRouteIPv6KeyOf, "IPv6 static route",
	); err != nil {
		return err
	}
	if err := preflightList(ctx, d, raw, "reserved_ip",
		func() ([]synclayer.ReservedIP, error) { return client.ListReservedIPs(ctx) },
		reservedIPKey, reservedIPKeyOf, "DHCP reservation",
	); err != nil {
		return err
	}
	if err := preflightList(ctx, d, raw, "port_triggering",
		func() ([]synclayer.PortTriggeringRule, error) { return client.ListPortTriggeringRules(ctx) },
		portTriggeringKeyOf,
		func(block map[string]interface{}) string {
			return portTriggeringKeyOf(portTriggeringFrom(block, cty.NullVal(cty.EmptyObject), nil))
		},
		"port triggering rule",
	); err != nil {
		return err
	}
	if _, configured, known := rawList(raw, "packet_filtering"); known && (configured || len(mapsOf(d.Get("packet_filtering"))) > 0) {
		existing, err := packetFilteringExisting(ctx, client, d)
		if err != nil {
			return err
		}
		if err := validatePacketFilterOwnership(mapsOf(d.Get("packet_filtering")), existing, packetFilteringPriorKeys(d)); err != nil {
			return err
		}
	}
	if set, _ := attrConfigured(raw, "network_option_alg_enabled"); set {
		if _, _, err := algSelection(ctx, client, d); err != nil {
			return err
		}
	}
	return preflightWifi(d, raw)
}

func preflightList[T any](
	_ context.Context,
	d *schema.ResourceData,
	raw cty.Value,
	name string,
	read func() ([]T, error),
	deviceKey func(T) string,
	blockKey func(map[string]interface{}) string,
	what string,
) error {
	desired := mapsOf(d.Get(name))
	prior := priorItems(d, name)
	_, _, known := rawList(raw, name)
	if !known || (len(desired) == 0 && len(prior) == 0) {
		return nil
	}
	if _, err := collectKeys(desired, blockKey, name); err != nil {
		return err
	}
	items, err := read()
	if err != nil {
		return err
	}
	_, err = uniqueBy(items, deviceKey, what)
	return err
}

func packetFilteringPriorKeys(d *schema.ResourceData) map[string]bool {
	old, _ := d.GetChange("packet_filtering")
	keys := make(map[string]bool)
	for _, block := range mapsOf(old) {
		keys[packetFilterKeyOf(block)] = true
	}
	return keys
}

// packetFilteringExisting resolves every desired priority without writing.
func packetFilteringExisting(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) (map[string]*synclayer.AccessControlRule, error) {
	desired := mapsOf(d.Get("packet_filtering"))
	if _, err := collectKeys(desired, packetFilterKeyOf, "packet_filtering"); err != nil {
		return nil, err
	}
	existingByKey := make(map[string]*synclayer.AccessControlRule, len(desired))
	for _, block := range desired {
		family := stringField(block, "family")
		priority := intField(block, "priority")
		key := packetFilterKeyOf(block)
		existing, err := client.GetAccessControlRule(ctx, family, priority)
		if err != nil {
			return nil, err
		}
		existingByKey[key] = existing
	}
	return existingByKey, nil
}

func validatePacketFilterOwnership(desired []map[string]interface{}, existing map[string]*synclayer.AccessControlRule, priorKeys map[string]bool) error {
	for _, block := range desired {
		family := stringField(block, "family")
		priority := intField(block, "priority")
		key := packetFilterKeyOf(block)
		if rule := existing[key]; rule != nil && !priorKeys[key] {
			return fmt.Errorf("packet filter priority %d in %s is already used (by a rule described as %q): choose another priority, or remove the existing rule in the device web UI first; the provider only updates packet filter rules already tracked in its state", priority, family, rule.Description)
		}
	}
	return nil
}
