package config

import "slices"

// Shipping is how the tenant's outbound deliveries are kept beyond their
// goods issue (ADR-0083 As built S2b8): the reasons a person names for
// closing a delivery short, kept as the sales order items' rejection
// reasons are (Sales). None is shipped: without them a delivery is closed
// short without a reason, as before S2b8.
type Shipping struct {
	ShortfallReasons []ShortfallReason `yaml:"shortfall_reasons,omitempty" json:"shortfall_reasons,omitempty"`
}

// ShortfallReason is a reason for closing a delivery short: its code,
// which the delivery keeps, a description, which the delivery keeps as it
// was then and its reads give, and whether a delivery may still name it.
// Active is unset or true for a reason in use and false for one retired:
// a retired reason stays configured, since the deliveries closed short
// with it keep its code.
type ShortfallReason struct {
	Code        string `yaml:"code" json:"code"`
	Description string `yaml:"description" json:"description"`
	Active      *bool  `yaml:"active,omitempty" json:"active,omitempty"`
}

// Retired reports whether a delivery may no longer name the reason.
func (r ShortfallReason) Retired() bool { return r.Active != nil && !*r.Active }

// MaxShortfallReasons bounds the tenant's shortfall reasons, as
// MaxRejectionReasons bounds its rejection reasons.
const MaxShortfallReasons = 100

// ShortfallReason is the shortfall reason of the code, retired or not, if
// configured.
func (s Shipping) ShortfallReason(code string) (ShortfallReason, bool) {
	i := slices.IndexFunc(s.ShortfallReasons, func(r ShortfallReason) bool { return r.Code == code })
	if i < 0 {
		return ShortfallReason{}, false
	}
	return s.ShortfallReasons[i], true
}

// shipping checks the shortfall reasons: at most MaxShortfallReasons,
// each a code once with a description (reason), and, once any is
// configured, at least one active: a configured list makes a reason
// required, so with every reason retired no delivery could be closed
// short.
func (v *validator) shipping(c *Config) {
	const p = "shipping.shortfall_reasons"
	reasons := c.Shipping.ShortfallReasons
	if len(reasons) == 0 {
		return
	}
	if len(reasons) > MaxShortfallReasons {
		v.err(p, "at most %d reasons", MaxShortfallReasons)
	}
	codes := map[string]bool{}
	for j, r := range reasons {
		v.reason(p, j, r.Code, r.Description, codes)
	}
	if !slices.ContainsFunc(reasons, func(r ShortfallReason) bool { return !r.Retired() }) {
		v.err(p, "at least one reason is active")
	}
}

// ShippingTransitions checks the shortfall reasons against the base
// document (nil for the first version): a reason is never removed once
// activated, since deliveries keep its code; it is retired instead
// (active false), and may be made active again. Its description may
// change, which the deliveries closed short before keep as it was, and
// reasons may be added.
func ShippingTransitions(base, proposed *Config) []Finding {
	if base == nil {
		return nil
	}
	var out []Finding
	for _, r := range base.Shipping.ShortfallReasons {
		if _, ok := proposed.Shipping.ShortfallReason(r.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "shipping.shortfall_reasons[" + r.Code + "]",
				Message: "a shortfall reason cannot be removed once activated; retire it (active: false)"})
		}
	}
	return out
}
