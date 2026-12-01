package sxep200w

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
)

func TestAttrConfigured(t *testing.T) {
	obj := cty.ObjectVal(map[string]cty.Value{
		"set":     cty.True,
		"false":   cty.False,
		"zero":    cty.NumberIntVal(0),
		"empty":   cty.StringVal(""),
		"unset":   cty.NullVal(cty.Bool),
		"unknown": cty.UnknownVal(cty.Bool),
	})

	cases := []struct {
		name       string
		raw        cty.Value
		attr       string
		configured bool
		known      bool
	}{
		{"null raw", cty.NullVal(cty.EmptyObject), "set", false, true},
		{"unknown raw", cty.UnknownVal(cty.EmptyObject), "set", false, false},
		{"non-object raw", cty.StringVal("x"), "set", false, false},
		{"explicit value", obj, "set", true, true},
		// An explicit false / 0 / "" is a configured value, unlike an absent one.
		{"explicit false", obj, "false", true, true},
		{"explicit zero", obj, "zero", true, true},
		{"explicit empty string", obj, "empty", true, true},
		{"null value", obj, "unset", false, true},
		{"unknown value", obj, "unknown", false, false},
	}

	for _, c := range cases {
		configured, known := attrConfigured(c.raw, c.attr)
		if configured != c.configured || known != c.known {
			t.Errorf("%s: got (configured=%v, known=%v), want (configured=%v, known=%v)",
				c.name, configured, known, c.configured, c.known)
		}
	}
}
