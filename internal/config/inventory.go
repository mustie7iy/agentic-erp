package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Inventory is how the tenant's goods movements are posted (ADR-0082 As
// built S1c2): the reasons a person names for a movement, per movement
// type (SAP T157D, the reason for movement of a movement type, from
// memory). None is shipped: without the section no movement names a
// reason and none requires one, as before reasons existed.
type Inventory struct {
	MovementTypes []MovementTypeReasons `yaml:"movement_types,omitempty" json:"movement_types,omitempty"`
}

// MovementTypeReasons are one movement type's reasons and whether every
// item of its documents names one (ReasonRequired; default false, so a
// type configured with reasons still posts without one).
type MovementTypeReasons struct {
	MovementType   string           `yaml:"movement_type" json:"movement_type"`
	ReasonRequired bool             `yaml:"reason_required,omitempty" json:"reason_required,omitempty"`
	Reasons        []MovementReason `yaml:"reasons,omitempty" json:"reasons,omitempty"`
}

// MovementReason is a reason for a goods movement: its code, which the
// material document's line keeps, and a description.
type MovementReason struct {
	Code        string `yaml:"code" json:"code"`
	Description string `yaml:"description" json:"description"`
}

// ReasonMovementTypes are the movement types a reason is configured for:
// the ones a person posts as a material document (inventory's
// movementType.byPerson) and a count's differences (701 a gain, 702 a
// loss, S2d3: the reason a person names with the count; inventory's
// movementType.count) and the reversal types of the former, which a
// person posts by reversing a document (202, 302, 312, 502, 552, 554,
// 556, 562, S1c5: the reversal's own reason; a stock type pair's other is among
// the former), which inventory's tests hold this list to. A reversal's
// lines carry their original's reasons whatever its type's are.
var ReasonMovementTypes = []string{"201", "202", "301", "302", "311", "312", "321", "322", "343", "344", "349", "350", "501", "502", "551", "552",
	"553", "554", "555", "556", "561", "562", "701", "702"}

// MaxMovementReasons bounds a movement type's reasons.
const MaxMovementReasons = 100

// documentReasonRe is a reason's code, a movement's, a rejection's or a
// shortfall's: 1 to 10 capitals, digits or underscores, as
// inventory.movement stores it (movement_reason_code_check),
// sales.sales_order_item (sales_order_item_rejection) and
// shipping.outbound_delivery (outbound_delivery_shortfall_reason).
var documentReasonRe = regexp.MustCompile(`^[A-Z0-9_]{1,10}$`)

// reasons is the movement type's entry, if configured.
func (i Inventory) reasons(movementType string) (MovementTypeReasons, bool) {
	for _, t := range i.MovementTypes {
		if t.MovementType == movementType {
			return t, true
		}
	}
	return MovementTypeReasons{}, false
}

// MovementReason is the movement type's reason of the code, if
// configured.
func (i Inventory) MovementReason(movementType, code string) (MovementReason, bool) {
	t, _ := i.reasons(movementType)
	for _, r := range t.Reasons {
		if r.Code == code {
			return r, true
		}
	}
	return MovementReason{}, false
}

// ReasonRequired says whether every item of the movement type's documents
// names a reason.
func (i Inventory) ReasonRequired(movementType string) bool {
	t, _ := i.reasons(movementType)
	return t.ReasonRequired
}

// inventory checks the movement types' reasons: each movement type one
// a person posts or a count's difference, and once; at most
// MaxMovementReasons reasons of a type, each a code once in it and a
// description of 1 to 80 characters; and a type that requires a reason
// has one to name.
func (v *validator) inventory(c *Config) {
	seen := map[string]bool{}
	for i, t := range c.Inventory.MovementTypes {
		p := "inventory.movement_types[" + t.MovementType + "]"
		switch {
		case !slices.Contains(ReasonMovementTypes, t.MovementType):
			p = fmt.Sprintf("inventory.movement_types[%d]", i)
			v.err(p+".movement_type", "a movement type a person posts or reverses, or a count's difference: one of %s", strings.Join(ReasonMovementTypes,
				", "))
		case seen[t.MovementType]:
			v.err(p, "duplicate movement type")
		}
		seen[t.MovementType] = true
		if len(t.Reasons) > MaxMovementReasons {
			v.err(p+".reasons", "at most %d reasons", MaxMovementReasons)
		}
		if t.ReasonRequired && len(t.Reasons) == 0 {
			v.err(p+".reason_required", "a movement type that requires a reason has at least one")
		}
		codes := map[string]bool{}
		for j, r := range t.Reasons {
			v.reason(p+".reasons", j, r.Code, r.Description, codes)
		}
	}
}

// reason checks the reason at index j of the list of reasons at p, a
// movement type's (S1c2), the sales order items' rejection reasons
// (T78f) or the outbound deliveries' shortfall reasons (S2b8): a code of
// 1 to 10 capitals, digits or underscores, as the documents that keep it
// store it, once in the list (seen), and a description of 1 to 80
// characters. A finding names the reason by its code, by its index when
// the code is malformed.
func (v *validator) reason(p string, j int, code, description string, seen map[string]bool) {
	rp := p + "[" + code + "]"
	if !documentReasonRe.MatchString(code) {
		rp = fmt.Sprintf("%s[%d]", p, j)
		v.err(rp+".code", "must be 1-10 capital letters, digits or underscores")
	} else if seen[code] {
		v.err(rp, "duplicate reason code")
	}
	seen[code] = true
	if n := utf8.RuneCountInString(description); n == 0 || n > 80 {
		v.err(rp+".description", "a description of 1 to 80 characters")
	}
}

// MovementReasonTransitions checks the movement reasons against the base
// document (nil for the first version): a reason is never removed once
// activated, since material documents keep its code and their reads give
// its description, as a condition type is never removed
// (PricingTransitions). Its description may change, reasons may be added,
// and whether a type requires one may change, which applies to documents
// posted after.
func MovementReasonTransitions(base, proposed *Config) []Finding {
	if base == nil {
		return nil
	}
	var out []Finding
	for _, t := range base.Inventory.MovementTypes {
		for _, r := range t.Reasons {
			if _, ok := proposed.Inventory.MovementReason(t.MovementType, r.Code); !ok {
				out = append(out, Finding{Severity: SevError, Path: "inventory.movement_types[" + t.MovementType + "].reasons[" + r.Code + "]",
					Message: "a movement reason cannot be removed once activated"})
			}
		}
	}
	return out
}
