package config

import (
	"fmt"
	"slices"
)

// Collections is how the tenant's collectors record their work (ADR-0065
// As built T76k): the outcomes a contact with a customer may have. None:
// DefaultContactOutcomes, the outcomes T76g fixed, so a tenant keeps
// those until it configures its own.
type Collections struct {
	ContactOutcomes []ContactOutcome `yaml:"contact_outcomes,omitempty" json:"contact_outcomes,omitempty"`
}

// ContactOutcome is an outcome of a contact with a customer: its code,
// which the contact keeps, a name, which the contact keeps as it was then
// and the reads give, and whether a contact may still name it. Active is
// unset or true for an outcome in use and false for one retired: a
// retired outcome stays configured, since the contacts recorded with it
// keep its code. The outcome is a label: nothing the product does
// depends on it (T76g's outcomes drove nothing either).
type ContactOutcome struct {
	Code   string `yaml:"code" json:"code"`
	Name   string `yaml:"name" json:"name"`
	Active *bool  `yaml:"active,omitempty" json:"active,omitempty"`
}

// Retired reports whether a contact may no longer name the outcome.
func (o ContactOutcome) Retired() bool { return o.Active != nil && !*o.Active }

// DefaultContactOutcomes are the outcomes of a tenant that configures
// none: T76g's reached, the collector spoke to the customer; not_reached,
// nobody answered; left_message, a message was left.
var DefaultContactOutcomes = []ContactOutcome{
	{Code: "reached", Name: "Reached"},
	{Code: "not_reached", Name: "Not reached"},
	{Code: "left_message", Name: "Message left"},
}

// MaxContactOutcomes bounds the tenant's contact outcomes, as
// MaxRejectionReasons bounds its rejection reasons.
const MaxContactOutcomes = 100

// Outcomes are the tenant's contact outcomes: those it configures, else
// DefaultContactOutcomes.
func (c Collections) Outcomes() []ContactOutcome {
	if len(c.ContactOutcomes) == 0 {
		return DefaultContactOutcomes
	}
	return c.ContactOutcomes
}

// Outcome is the contact outcome of the code among Outcomes, if any.
func (c Collections) Outcome(code string) (ContactOutcome, bool) {
	return outcomeIn(c.Outcomes(), code)
}

// DefaultContactOutcome is the default outcome of the code, if it is one:
// the name a contact recorded with it while the tenant configured none
// is read with.
func DefaultContactOutcome(code string) (ContactOutcome, bool) {
	return outcomeIn(DefaultContactOutcomes, code)
}

func outcomeIn(outcomes []ContactOutcome, code string) (ContactOutcome, bool) {
	i := slices.IndexFunc(outcomes, func(o ContactOutcome) bool { return o.Code == code })
	if i < 0 {
		return ContactOutcome{}, false
	}
	return outcomes[i], true
}

// collections checks the contact outcomes: at most MaxContactOutcomes,
// each a code of a payment-difference reason's form (lower case, as
// T76g's outcomes are) once, with a name, and at least one active, since
// a configured list replaces the defaults and with every outcome retired
// no contact could be recorded.
func (v *validator) collections(c *Config) {
	const p = "collections.contact_outcomes"
	outcomes := c.Collections.ContactOutcomes
	if len(outcomes) == 0 {
		return
	}
	if len(outcomes) > MaxContactOutcomes {
		v.err(p, "at most %d outcomes", MaxContactOutcomes)
	}
	seen := map[string]bool{}
	for j, o := range outcomes {
		op := p + "[" + o.Code + "]"
		switch {
		case !reasonCodeRe.MatchString(o.Code):
			op = fmt.Sprintf("%s[%d]", p, j)
			v.err(op+".code", "an outcome's code is lower case letters, digits and underscores, up to 40")
		case seen[o.Code]:
			v.err(op, "duplicate outcome code")
		}
		seen[o.Code] = true
		v.name(op, o.Name)
	}
	if !slices.ContainsFunc(outcomes, func(o ContactOutcome) bool { return !o.Retired() }) {
		v.err(p, "at least one outcome is active")
	}
}

// CollectionsTransitions checks the contact outcomes against the base
// document (nil for the first version): an outcome is never removed once
// activated, since contacts keep its code; it is retired instead (active
// false), and may be made active again. Its name may change, which the
// contacts recorded before keep as it was, and outcomes may be added.
func CollectionsTransitions(base, proposed *Config) []Finding {
	if base == nil {
		return nil
	}
	var out []Finding
	for _, o := range base.Collections.ContactOutcomes {
		if _, ok := outcomeIn(proposed.Collections.ContactOutcomes, o.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "collections.contact_outcomes[" + o.Code + "]",
				Message: "a contact outcome cannot be removed once activated; retire it (active: false)"})
		}
	}
	return out
}
