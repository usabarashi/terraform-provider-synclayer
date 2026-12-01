package sxep200w

import (
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/usabarashi/terraform-provider-synclayer/internal/synclayer"
)

// attrConfigured reports whether an attribute is explicitly set (non-null and
// known) in the raw configuration.
func attrConfigured(raw cty.Value, name string) (configured, known bool) {
	if !raw.IsKnown() {
		return false, false
	}
	if raw.IsNull() {
		return false, true
	}
	if !raw.Type().IsObjectType() {
		return false, false
	}
	attr := raw.GetAttr(name)
	if !attr.IsKnown() {
		return false, false
	}
	if attr.IsNull() {
		return false, true
	}
	return true, true
}

func anyConfigured(raw cty.Value, names ...string) bool {
	for _, name := range names {
		if set, _ := attrConfigured(raw, name); set {
			return true
		}
	}
	return false
}

// rawList returns the elements of a configured list attribute. configured is
// false when the attribute was not set at all, which is different from a list
// the configuration wrote with no entries: the latter asks for every rule this
// resource manages to be removed.
func rawList(raw cty.Value, name string) (elements []cty.Value, configured, known bool) {
	if !raw.IsKnown() {
		return nil, false, false
	}
	if raw.IsNull() {
		return nil, false, true
	}
	if !raw.Type().IsObjectType() {
		return nil, false, false
	}
	attr := raw.GetAttr(name)
	if !attr.IsKnown() {
		return nil, false, false
	}
	if attr.IsNull() {
		return nil, false, true
	}
	if attr.Type().IsListType() || attr.Type().IsSetType() || attr.Type().IsTupleType() {
		for it := attr.ElementIterator(); it.Next(); {
			_, v := it.Element()
			elements = append(elements, v)
		}
	}
	return elements, true, true
}

// rawElement returns the raw config of one element of a list attribute. The
// index follows the configured list; it returns a null value when the element
// is not available (for example before the list is known).
func rawElement(raw cty.Value, name string, index int) cty.Value {
	elements, _, _ := rawList(raw, name)
	if index < 0 || index >= len(elements) {
		return cty.NullVal(cty.EmptyObject)
	}
	return elements[index]
}

func clientFromMeta(meta interface{}) (*synclayer.Client, diag.Diagnostics) {
	client, ok := meta.(*synclayer.Client)
	if !ok || client == nil {
		return nil, diag.Errorf("provider is not configured; ensure the provider block is present and valid")
	}
	return client, nil
}

// uniqueBy indexes items by the identity the resource uses to find them again.
//
// A duplicate identity is ambiguous: an update or delete could hit a device
// object this configuration does not track. The caller must refuse before
// writing rather than silently pick one of the rows.
func uniqueBy[T any](items []T, key func(T) string, what string) (map[string]T, error) {
	byKey := make(map[string]T, len(items))
	for _, item := range items {
		k := key(item)
		if _, exists := byKey[k]; exists {
			return nil, fmt.Errorf("the device reports more than one %s with identity %q; resolve the duplicate in the device web UI before managing it here", what, k)
		}
		byKey[k] = item
	}
	return byKey, nil
}

// collectKeys validates that no two configured entries describe the same
// object. It runs before any write: a duplicate found halfway through an apply
// would leave a partial change behind.
func collectKeys(blocks []map[string]interface{}, key func(map[string]interface{}) string, what string) (map[string]bool, error) {
	keys := make(map[string]bool, len(blocks))
	for _, block := range blocks {
		k := key(block)
		if keys[k] {
			return nil, fmt.Errorf("%s lists %s more than once", what, k)
		}
		keys[k] = true
	}
	return keys, nil
}

func rawString(raw cty.Value, name string) (value string, configured, known bool) {
	if !raw.IsKnown() {
		return "", false, false
	}
	if raw.IsNull() {
		return "", false, true
	}
	if !raw.Type().IsObjectType() {
		return "", false, false
	}
	attr := raw.GetAttr(name)
	if !attr.IsKnown() {
		return "", false, false
	}
	if attr.IsNull() {
		return "", false, true
	}
	v := attr.AsString()
	return v, v != "", true
}

// sectionChanged reports whether a group of attributes has a planned change.
// A new resource counts as changed even when every value is the zero value.
func sectionChanged(d *schema.ResourceData, names ...string) bool {
	return d.IsNewResource() || d.HasChanges(names...)
}
