package configuration

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/countrypack"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// reverseChargeCountry is the country whose companies' output
// reverse-charge codes wait for the tax adviser's signed pack (product
// owner 2026-12-06, A012; ADR-0049 As built A012): the UAE, the one
// country whose pack holds such a code.
const reverseChargeCountry = "AE"

// reverseChargeRefusal is an output reverse-charge code a document may
// not add: its company, its code and why.
type reverseChargeRefusal struct {
	Company, Code, Reason string
}

// problem is the refusal as the API answers it (409, as applying an
// unsigned pack is).
func (r reverseChargeRefusal) problem() *problem.Problem {
	return problem.Conflict("config.reverse_charge_not_signed_off", fmt.Sprintf("Tax code %s of company %s is an output reverse-charge code, "+
		"the recipient accounting for the VAT; it is added only on a country pack version that carries such a code and a tax specialist "+
		"signed off, and %s.", r.Code, r.Company, r.Reason))
}

// reverseChargeRefused is the first output reverse-charge code
// (config.ReverseChargeSupply, A004's own test) that proposed adds to a
// UAE company, or turns one of its codes into, unless the country pack
// version the company adopted carries such a code and a tax specialist
// signed it off (ADR-0049 As built A012); nil when there is none.
// Outside production (RefuseUnsignedPacks off) an unsigned version
// counts, as applying one does (ADR-0048); a version that carries no such
// code never does. A code the base already holds under the property stays
// as it is: the rule refuses bringing one into use, not one in use. base
// is nil for the first version, whose codes are all added. Companies and
// codes are read in the document's order.
func (d Dependencies) reverseChargeRefused(base, proposed *config.Config) *reverseChargeRefusal {
	for _, co := range proposed.Companies {
		if co.Country != reverseChargeCountry {
			continue
		}
		reason := d.reverseChargeBlocked(proposed.Pack(co.Code))
		if reason == "" {
			continue
		}
		for _, code := range co.TaxCodes {
			if config.ReverseChargeSupply(code.Direction, code.Kind) && !heldReverseCharge(base, co.Code, code.Code) {
				return &reverseChargeRefusal{Company: co.Code, Code: code.Code, Reason: reason}
			}
		}
	}
	return nil
}

// reverseChargeBlocked is why the company of the adoption may not add an
// output reverse-charge code, "" when it may.
func (d Dependencies) reverseChargeBlocked(adopted *config.PackAdoption) string {
	if adopted == nil || adopted.Country != reverseChargeCountry {
		return "the company adopted no UAE country pack"
	}
	name := adopted.Country + " " + adopted.Version
	var pack *countrypack.Pack
	if d.Packs != nil {
		pack = d.Packs.Get(adopted.Country, adopted.Version)
	}
	switch {
	case pack == nil:
		return "the version it adopted, " + name + ", is not in this release"
	case !pack.CarriesReverseChargeSupply():
		return "the version it adopted, " + name + ", carries none"
	case d.RefuseUnsignedPacks && !pack.SignedOff():
		return "the version it adopted, " + name + ", is not signed off"
	}
	return ""
}

// heldReverseCharge reports whether base holds the code in the company as
// an output reverse-charge code already.
func heldReverseCharge(base *config.Config, company, code string) bool {
	if base == nil {
		return false
	}
	co := base.Company(company)
	if co == nil {
		return false
	}
	for _, c := range co.TaxCodes {
		if c.Code == code {
			return config.ReverseChargeSupply(c.Direction, c.Kind)
		}
	}
	return false
}

// refuseReverseCharge is reverseChargeRefused on a change request's
// submission or activation (action), the refusal audited on the request
// with the company and the code it names (audit.RefuseProblem: the unit
// of work keeps it while it rolls the request's work back; a company code
// and a tax code name no one).
func (d Dependencies) refuseReverseCharge(ctx context.Context, action string, id uuid.UUID, base, proposed *config.Config) error {
	r := d.reverseChargeRefused(base, proposed)
	if r == nil {
		return nil
	}
	return audit.RefuseProblem(ctx, audit.Entry{Action: action, ObjectType: "config.change_request", ObjectID: id,
		Detail: map[string]any{"company": r.Company, "tax_code": r.Code}}, r.problem())
}

// refuseReverseChargeOn is refuseReverseCharge on the activation of the
// change request id, whose base is the active version current.
func (d Dependencies) refuseReverseChargeOn(ctx context.Context, tx pgx.Tx, id uuid.UUID, current int32, proposed *config.Config) error {
	base, err := versionDocument(ctx, tx, current)
	if err != nil {
		return err
	}
	return d.refuseReverseCharge(ctx, "config.change_request.activate", id, base, proposed)
}
