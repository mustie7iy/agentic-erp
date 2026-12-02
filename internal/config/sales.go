package config

// Sales is how the tenant's sales orders are kept beyond their pricing
// (ADR-0067 As built T78f): the reasons a person names for rejecting the
// undelivered rest of an order's item (SAP's reasons for rejection, TVAG
// and VBAP-ABGRU, from memory). None is shipped: without them no item's
// rest is rejected.
type Sales struct {
	RejectionReasons []RejectionReason `yaml:"rejection_reasons,omitempty" json:"rejection_reasons,omitempty"`
}

// RejectionReason is a reason for rejecting an order item's rest: its
// code, which the item keeps, and a description, which the order's reads
// give.
type RejectionReason struct {
	Code        string `yaml:"code" json:"code"`
	Description string `yaml:"description" json:"description"`
}

// MaxRejectionReasons bounds the tenant's rejection reasons, as
// MaxMovementReasons bounds a movement type's.
const MaxRejectionReasons = 100

// RejectionReason is the rejection reason of the code, if configured.
func (s Sales) RejectionReason(code string) (RejectionReason, bool) {
	for _, r := range s.RejectionReasons {
		if r.Code == code {
			return r, true
		}
	}
	return RejectionReason{}, false
}

// sales checks the rejection reasons: at most MaxRejectionReasons, each a
// code once with a description (reason).
func (v *validator) sales(c *Config) {
	const p = "sales.rejection_reasons"
	if len(c.Sales.RejectionReasons) > MaxRejectionReasons {
		v.err(p, "at most %d reasons", MaxRejectionReasons)
	}
	codes := map[string]bool{}
	for j, r := range c.Sales.RejectionReasons {
		v.reason(p, j, r.Code, r.Description, codes)
	}
}

// SalesTransitions checks the rejection reasons against the base document
// (nil for the first version): a reason is never removed once activated,
// since order items keep its code and their reads give its description,
// as a movement reason is never removed (MovementReasonTransitions). Its
// description may change and reasons may be added.
func SalesTransitions(base, proposed *Config) []Finding {
	if base == nil {
		return nil
	}
	var out []Finding
	for _, r := range base.Sales.RejectionReasons {
		if _, ok := proposed.Sales.RejectionReason(r.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "sales.rejection_reasons[" + r.Code + "]",
				Message: "a rejection reason cannot be removed once activated"})
		}
	}
	return out
}
