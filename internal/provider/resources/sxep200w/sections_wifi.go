package sxep200w

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

func wifiBandID(name string) (int, error) {
	switch strings.ToLower(name) {
	case "2.4g":
		return 0, nil
	case "5g":
		return 1, nil
	default:
		return 0, fmt.Errorf("unsupported band %q (expected \"2.4g\" or \"5g\")", name)
	}
}

func wifiBandName(id int) string {
	if id == 1 {
		return "5g"
	}
	return "2.4g"
}

func applyWifi(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if err := applyWifiGlobal(ctx, client, d, raw); err != nil {
		return err
	}
	if err := applyWifiRadios(ctx, client, d, raw, reconciled); err != nil {
		return err
	}
	return applyWifiSSIDs(ctx, client, d, raw, reconciled)
}

func readWifi(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	if err := readWifiGlobal(ctx, client, d); err != nil {
		return err
	}
	if err := readWifiRadios(ctx, client, d); err != nil {
		return err
	}
	return readWifiSSIDs(ctx, client, d)
}

func applyWifiGlobal(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value) error {
	if !sectionChanged(d, "wifi_global_wps_active", "wifi_global_mesh_mode", "wifi_global_mesh_backhaul_band") {
		return nil
	}
	if !anyConfigured(raw, "wifi_global_wps_active", "wifi_global_mesh_mode", "wifi_global_mesh_backhaul_band") {
		return nil
	}

	if set, _ := attrConfigured(raw, "wifi_global_wps_active"); set {
		// Only the flag is writable, so the device's PIN is never part of the
		// request.
		if err := client.UpdateWifiWPS(ctx, d.Get("wifi_global_wps_active").(bool)); err != nil {
			return err
		}
	}

	modeSet, _ := attrConfigured(raw, "wifi_global_mesh_mode")
	bandSet, _ := attrConfigured(raw, "wifi_global_mesh_backhaul_band")
	if modeSet || bandSet {
		// The write replaces both writable fields, so whichever is not
		// configured keeps its current value.
		mesh, err := client.GetWifiMeshMode(ctx)
		if err != nil {
			return err
		}
		if modeSet {
			mesh.Mode = d.Get("wifi_global_mesh_mode").(int)
		}
		if bandSet {
			mesh.BackhaulBand = d.Get("wifi_global_mesh_backhaul_band").(string)
		}
		if err := client.UpdateWifiMeshMode(ctx, mesh.Mode, mesh.BackhaulBand); err != nil {
			return err
		}
	}
	return nil
}

func readWifiGlobal(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	wps, err := client.GetWifiWPS(ctx)
	if err != nil {
		return err
	}
	mesh, err := client.GetWifiMeshMode(ctx)
	if err != nil {
		return err
	}
	return setValues(d, map[string]interface{}{
		"wifi_global_wps_active":         wps.Active,
		"wifi_global_wps_pin":            wps.PIN,
		"wifi_global_mesh_mode":          mesh.Mode,
		"wifi_global_mesh_backhaul_band": mesh.BackhaulBand,
	})
}

func applyWifiRadios(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("wifi_radio") {
		return nil
	}
	_, _, known := rawList(raw, "wifi_radio")
	if !known {
		return nil
	}

	blocks := mapsOf(d.Get("wifi_radio"))
	prior := priorItems(d, "wifi_radio")
	if len(blocks) == 0 && len(prior) == 0 {
		return nil
	}
	if _, err := collectKeys(blocks, func(block map[string]interface{}) string {
		return stringField(block, "band")
	}, "wifi_radio"); err != nil {
		return err
	}
	seen := make(map[string]bool, len(blocks))
	for i, block := range blocks {
		bandName := stringField(block, "band")
		seen[bandName] = true
		band, err := wifiBandID(bandName)
		if err != nil {
			return err
		}
		current, err := client.GetWifiRadio(ctx, band)
		if err != nil {
			return err
		}
		elem := rawElement(raw, "wifi_radio", i)
		if set, _ := attrConfigured(elem, "active"); set {
			current.Active = boolField(block, "active")
		}
		if set, _ := attrConfigured(elem, "wireless_mode"); set {
			current.Basic.WirelessMode = stringField(block, "wireless_mode")
		}
		if set, _ := attrConfigured(elem, "channel"); set {
			current.Basic.Channel.Set = stringField(block, "channel")
		}
		if set, _ := attrConfigured(elem, "bandwidth"); set {
			current.Basic.Bandwidth.Set = stringField(block, "bandwidth")
		}
		if set, _ := attrConfigured(elem, "output_power"); set {
			current.Basic.OutputPower = stringField(block, "output_power")
		}
		if err := client.UpdateWifiRadio(ctx, band, *current); err != nil {
			return err
		}
		markReconciled(reconciled, "wifi_radio", bandName)
	}

	for _, block := range prior {
		bandName := stringField(block, "band")
		if seen[bandName] {
			continue
		}
		band, err := wifiBandID(bandName)
		if err != nil {
			return err
		}
		current, err := client.GetWifiRadio(ctx, band)
		if err != nil {
			return err
		}
		if current.Active {
			current.Active = false
			if err := client.UpdateWifiRadio(ctx, band, *current); err != nil {
				return err
			}
		}
	}
	return nil
}

func readWifiRadios(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	items, _ := d.Get("wifi_radio").([]interface{})
	out := make([]interface{}, 0, len(items))
	for _, item := range items {
		block, _ := item.(map[string]interface{})
		bandName := stringField(block, "band")
		band, err := wifiBandID(bandName)
		if err != nil {
			return err
		}
		radio, err := client.GetWifiRadio(ctx, band)
		if err != nil {
			return err
		}
		out = append(out, map[string]interface{}{
			"band":          wifiBandName(band),
			"active":        radio.Active,
			"wireless_mode": radio.Basic.WirelessMode,
			"channel":       radio.Basic.Channel.Set,
			"bandwidth":     radio.Basic.Bandwidth.Set,
			"output_power":  radio.Basic.OutputPower,
		})
	}
	return d.Set("wifi_radio", out)
}

// accessControlRuleName is the placeholder the device itself puts on an address
// it has not seen before. Rule names are not managed here.
const accessControlRuleName = "Unknown Device"

func applyWifiSSIDs(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, reconciled map[string]bool) error {
	if !d.IsNewResource() && !d.HasChange("wifi_ssid") {
		return nil
	}
	_, _, known := rawList(raw, "wifi_ssid")
	if !known {
		return nil
	}

	blocks := mapsOf(d.Get("wifi_ssid"))
	prior := priorItems(d, "wifi_ssid")
	if len(blocks) == 0 && len(prior) == 0 {
		return nil
	}
	if _, err := collectKeys(blocks, func(block map[string]interface{}) string {
		return fmt.Sprintf("%s/%d", stringField(block, "band"), intField(block, "index"))
	}, "wifi_ssid"); err != nil {
		return err
	}
	seen := make(map[string]bool, len(blocks))
	for i, block := range blocks {
		bandName := stringField(block, "band")
		band, err := wifiBandID(bandName)
		if err != nil {
			return err
		}
		index := intField(block, "index")
		key := fmt.Sprintf("%s/%d", bandName, index)
		seen[key] = true
		if err := applyWifiSSID(ctx, client, d, raw, i, band, index, block, reconciled); err != nil {
			return fmt.Errorf("SSID %s: %w", key, err)
		}
		markReconciled(reconciled, "wifi_ssid", key)
	}

	for _, block := range prior {
		bandName := stringField(block, "band")
		index := intField(block, "index")
		key := fmt.Sprintf("%s/%d", bandName, index)
		if seen[key] {
			continue
		}
		band, err := wifiBandID(bandName)
		if err != nil {
			return err
		}
		current, err := client.GetWifiSSID(ctx, band, index)
		if err != nil {
			return err
		}
		if current != nil && current.Active {
			current.Active = false
			if err := client.UpdateWifiSSID(ctx, band, index, *current, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyWifiSSID(ctx context.Context, client *synclayer.Client, d *schema.ResourceData, raw cty.Value, i, band, index int, block map[string]interface{}, reconciled map[string]bool) error {
	current, err := client.GetWifiSSID(ctx, band, index)
	if err != nil {
		return err
	}
	if current == nil {
		return fmt.Errorf("the device does not report this SSID slot")
	}

	elem := rawElement(raw, "wifi_ssid", i)

	// Whether filtering is on right now. The overlay below overwrites
	// current.AccessControl with the configured value, so the device's own
	// state is captured first.
	filteringWasOn := current.AccessControl

	current.Name = stringField(block, "name")

	if set, _ := attrConfigured(elem, "active"); set {
		current.Active = boolField(block, "active")
	}
	if set, _ := attrConfigured(elem, "hidden_ssid"); set {
		current.HiddenSSID = boolField(block, "hidden_ssid")
	}
	if set, _ := attrConfigured(elem, "internet_only"); set {
		current.InternetOnly = boolField(block, "internet_only")
	}
	if set, _ := attrConfigured(elem, "ap_isolate"); set {
		current.APIsolate = boolField(block, "ap_isolate")
	}
	if set, _ := attrConfigured(elem, "web_ui_access"); set {
		current.WebUIAccess = boolField(block, "web_ui_access")
	}
	if set, _ := attrConfigured(elem, "wmf"); set {
		current.WMF = boolField(block, "wmf")
	}
	if set, _ := attrConfigured(elem, "ft"); set {
		current.FT = boolField(block, "ft")
	}
	if set, _ := attrConfigured(elem, "access_control"); set {
		current.AccessControl = boolField(block, "access_control")
	}
	if set, _ := attrConfigured(elem, "client_limit"); set {
		current.NumClient.Set = intField(block, "client_limit")
	}
	if set, _ := attrConfigured(elem, "security_type"); set {
		current.Security.Type = stringField(block, "security_type")
	}
	if set, _ := attrConfigured(elem, "mfp"); set {
		current.Security.MFP = stringField(block, "mfp")
	}
	if set, _ := attrConfigured(elem, "encryption"); set {
		ensurePersonal(&current.Security).Encryption = stringField(block, "encryption")
	}
	if set, _ := attrConfigured(elem, "group_key"); set {
		ensurePersonal(&current.Security).GroupKey = intField(block, "group_key")
	}

	password := stringField(block, "password")

	// The registered MAC addresses live behind their own endpoint. Which side
	// of the SSID write they go on depends on the direction filtering is
	// moving: turning it on is written last, so the list it enforces is
	// already registered, while turning it off is written first, so a run that
	// removes its own address from the list keeps its access.
	allowSet, _ := attrConfigured(elem, "access_control_allow")
	rulesSet, _ := attrConfigured(elem, "access_control_rules")
	var ac *synclayer.WifiAccessControl
	if allowSet || rulesSet {
		// Read first: the only faithful way to write this endpoint's rules is
		// to replay the rules the device already holds, ids included.
		ac, err = client.GetWifiAccessControl(ctx, band, index)
		if err != nil {
			return err
		}
		if ac == nil {
			return fmt.Errorf("the device does not report this SSID's access control list")
		}
	}
	if allowSet && filteringWasOn {
		turningOff := false
		if set, _ := attrConfigured(elem, "access_control"); set && !current.AccessControl {
			turningOff = true
		}
		if !turningOff && boolField(block, "access_control_allow") != ac.Allow {
			return fmt.Errorf("refusing to change access_control_allow while access control is active: the device updates the mode and the rule list separately, so the client running Terraform can be denied; set access_control = false, apply, then re-enable")
		}
	}

	disableFirst := false
	if set, _ := attrConfigured(elem, "access_control"); set && !current.AccessControl && filteringWasOn {
		if err := client.UpdateWifiSSID(ctx, band, index, *current, password); err != nil {
			return err
		}
		markReconciled(reconciled, "wifi_ssid", fmt.Sprintf("%s/%d", wifiBandName(band), index))
		disableFirst = true
	}

	if allowSet || rulesSet {
		if rulesSet {
			rules, _ := block["access_control_rules"].(*schema.Set)
			if err := reconcileAccessControlRules(ctx, client, band, index, ac, rules); err != nil {
				return err
			}
		}
		if allowSet {
			if rulesSet {
				// The reconcile has just changed the list, and the write below
				// replaces it, so replay it as it is now.
				if ac, err = client.GetWifiAccessControl(ctx, band, index); err != nil {
					return err
				}
				if ac == nil {
					return fmt.Errorf("the device does not report this SSID's access control list")
				}
			}
			ac.Allow = boolField(block, "access_control_allow")
			if err := client.UpdateWifiAccessControl(ctx, band, index, *ac); err != nil {
				return err
			}
		}
	}

	if !disableFirst {
		if err := client.UpdateWifiSSID(ctx, band, index, *current, password); err != nil {
			return err
		}
		markReconciled(reconciled, "wifi_ssid", fmt.Sprintf("%s/%d", wifiBandName(band), index))
	}
	return nil
}

// reconcileAccessControlRules brings an SSID's access control list in line with
// the configured addresses. Addresses are added and removed one at a time —
// the way the device's own web UI edits the list — because a write carrying the
// whole list does not replace it faithfully unless every rule keeps the id the
// device assigned it (verified on VER-01.06.05-EA).
func reconcileAccessControlRules(ctx context.Context, client *synclayer.Client, band, index int, current *synclayer.WifiAccessControl, configured *schema.Set) error {
	wanted := make(map[string]bool, configured.Len())
	for _, v := range configured.List() {
		wanted[strings.ToUpper(v.(string))] = true
	}

	// Count what the device holds, so duplicates of an address that is kept
	// are recognised as extras.
	present := make(map[string]int, len(current.Rules))
	for _, rule := range current.Rules {
		present[strings.ToUpper(rule.MacAddress)]++
	}

	extra := make([]synclayer.WifiAccessControlRule, 0)
	for _, rule := range current.Rules {
		mac := strings.ToUpper(rule.MacAddress)
		switch {
		case !wanted[mac]:
			extra = append(extra, rule)
		case present[mac] > 1:
			present[mac]--
			extra = append(extra, rule)
		}
	}

	missing := make([]string, 0, len(wanted))
	for mac := range wanted {
		if present[mac] == 0 {
			missing = append(missing, mac)
		}
	}
	sort.Strings(missing)

	// The order matters while filtering is on: register the new addresses
	// first, so a client whose address is being replaced keeps its access
	// until the replacement is in place. With filtering off there is nothing
	// to lose by removing first, which also keeps a run at the device's rule
	// cap from failing on the temporary overlap.
	if current.Active {
		for _, mac := range missing {
			rule := synclayer.WifiAccessControlRule{Name: accessControlRuleName, MacAddress: mac}
			if err := client.CreateWifiAccessControlRule(ctx, band, index, rule); err != nil {
				return err
			}
		}
		for _, rule := range extra {
			if err := client.DeleteWifiAccessControlRule(ctx, band, index, rule.ID); err != nil {
				return err
			}
		}
		return nil
	}

	for _, rule := range extra {
		if err := client.DeleteWifiAccessControlRule(ctx, band, index, rule.ID); err != nil {
			return err
		}
	}
	for _, mac := range missing {
		rule := synclayer.WifiAccessControlRule{Name: accessControlRuleName, MacAddress: mac}
		if err := client.CreateWifiAccessControlRule(ctx, band, index, rule); err != nil {
			return err
		}
	}
	return nil
}

func ensurePersonal(security *synclayer.WifiSecurity) *synclayer.WifiSecurityPersonal {
	if security.Personal == nil {
		security.Personal = &synclayer.WifiSecurityPersonal{}
	}
	return security.Personal
}

func readWifiSSIDs(ctx context.Context, client *synclayer.Client, d *schema.ResourceData) error {
	items, _ := d.Get("wifi_ssid").([]interface{})
	out := make([]interface{}, 0, len(items))
	for _, item := range items {
		block, _ := item.(map[string]interface{})
		bandName := stringField(block, "band")
		band, err := wifiBandID(bandName)
		if err != nil {
			return err
		}
		index := intField(block, "index")

		ssid, err := client.GetWifiSSID(ctx, band, index)
		if err != nil {
			return err
		}
		if ssid == nil {
			continue
		}

		entry := map[string]interface{}{
			"band":           wifiBandName(band),
			"index":          index,
			"active":         ssid.Active,
			"name":           ssid.Name,
			"security_type":  ssid.Security.Type,
			"mfp":            ssid.Security.MFP,
			"hidden_ssid":    ssid.HiddenSSID,
			"internet_only":  ssid.InternetOnly,
			"ap_isolate":     ssid.APIsolate,
			"web_ui_access":  ssid.WebUIAccess,
			"wmf":            ssid.WMF,
			"ft":             ssid.FT,
			"access_control": ssid.AccessControl,
			"client_limit":   ssid.NumClient.Set,
			"mac_address":    ssid.MACAddress,
			"ssid_type":      ssid.Type,
			// password is write-only: keep what the state holds rather than
			// reading the device's envelope.
			"password": block["password"],
		}
		if ssid.Security.Personal != nil {
			entry["encryption"] = ssid.Security.Personal.Encryption
			entry["group_key"] = ssid.Security.Personal.GroupKey
		} else {
			// The device dropped the personal block (e.g. the security mode
			// changed outside Terraform); clear the derived values so state
			// does not keep stale ones.
			entry["encryption"] = ""
			entry["group_key"] = 0
		}

		ac, err := client.GetWifiAccessControl(ctx, band, index)
		if err != nil {
			return err
		}
		if ac != nil {
			entry["access_control_allow"] = ac.Allow
			macs := make([]string, 0, len(ac.Rules))
			for _, r := range ac.Rules {
				macs = append(macs, strings.ToUpper(r.MacAddress))
			}
			entry["access_control_rules"] = macs
		}

		out = append(out, entry)
	}
	return d.Set("wifi_ssid", out)
}

// preflightWifi refuses a configuration that names the same fixed slot twice
// before the first write. WiFi slots cannot be duplicated on the device, so
// only the configuration side can be ambiguous.
func preflightWifi(d *schema.ResourceData, raw cty.Value) error {
	if _, configured, known := rawList(raw, "wifi_radio"); known && (configured || len(mapsOf(d.Get("wifi_radio"))) > 0) {
		if _, err := collectKeys(mapsOf(d.Get("wifi_radio")), func(block map[string]interface{}) string {
			return stringField(block, "band")
		}, "wifi_radio"); err != nil {
			return err
		}
	}
	if _, configured, known := rawList(raw, "wifi_ssid"); known && (configured || len(mapsOf(d.Get("wifi_ssid"))) > 0) {
		if _, err := collectKeys(mapsOf(d.Get("wifi_ssid")), func(block map[string]interface{}) string {
			return fmt.Sprintf("%s/%d", stringField(block, "band"), intField(block, "index"))
		}, "wifi_ssid"); err != nil {
			return err
		}
	}
	return nil
}
