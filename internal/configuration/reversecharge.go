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

// The rule of this file is the package doc's (ADR-0049 As built A012):
// checkReverseCharge finds the refused code, adoptionBar says why the
// company's adoption does not allow one, and auditReverseCharge refuses a
// change request with the refusal audited.

// reverseChargeCountry is the country whose companies' output
// reverse-charge codes wait for the tax adviser's signed pack (product
// owner 2026-12-06): the UAE, the one country whose pack holds such a code.
const reverseChargeCountry = "AE"

// reverseChargeBar is why a company's adopted pack version does not allow
// an output reverse-charge code; barNone when it does.
type reverseChargeBar int

const (
	barNone        reverseChargeBar = iota
	barNoUAEPack                    // no adoption, or another country's
	barNotReleased                  // the adopted version is not in this release
	barCarriesNone                  // the adopted version holds no such code
	barUnsigned                     // no tax specialist signed it off (production)
)

// reason is the bar as the refusal's detail ends, version the adopted
// pack version ("AE 2026.13").
func (b reverseChargeBar) reason(version string) string {
	switch b {
	case barNotReleased:
		return "the version it adopted, " + version + ", is not in this release"
	case barCarriesNone:
		return "the version it adopted, " + version + ", carries none"
	case barUnsigned:
		return "the version it adopted, " + version + ", is not signed off"
	case barNoUAEPack, barNone: // barNone refuses nothing, so it is never read
	}
	return "the company adopted no UAE country pack"
}

// reverseChargeRefusal is an output reverse-charge code a document may
// not add: its company, its code, the adopted version and why.
type reverseChargeRefusal struct {
	Company, Code, Version string
	Bar                    reverseChargeBar
}

// Reason is why the code is refused.
func (r reverseChargeRefusal) Reason() string { return r.Bar.reason(r.Version) }

// problem is the refusal as the API answers it (409, as applying an
// unsigned pack is).
func (r reverseChargeRefusal) problem() *problem.Problem {
	return problem.Conflict("config.reverse_charge_not_signed_off", fmt.Sprintf("Tax code %s of company %s is an output reverse-charge code, "+
		"the recipient accounting for the VAT; it is added only on a country pack version that carries such a code and that a tax specialist "+
		"signed off: %s.", r.Code, r.Company, r.Reason()))
}

// checkReverseCharge is the first output reverse-charge code
// (config.ReverseChargeSupply) that proposed adds to a UAE company, or
// turns one of its codes into, whose adopted pack version does not allow
// one (adoptionBar); nil when there is none. A code base already holds as
// such stays as it is; base is nil for the first version. Companies and
// codes are read in the document's order.
func (d Dependencies) checkReverseCharge(base, proposed *config.Config) *reverseChargeRefusal {
	for _, co := range proposed.Companies {
		if co.Country != reverseChargeCountry {
			continue
		}
		adopted := proposed.Pack(co.Code)
		bar := d.adoptionBar(adopted)
		if bar == barNone {
			continue
		}
		for _, code := range co.TaxCodes {
			if config.ReverseChargeSupply(code.Direction, code.Kind) && !heldReverseCharge(base, co.Code, code.Code) {
				return &reverseChargeRefusal{Company: co.Code, Code: code.Code, Version: versionName(adopted), Bar: bar}
			}
		}
	}
	return nil
}

// adoptionBar is why the adopted pack version does not allow an output
// reverse-charge code: it must be a UAE version of this release carrying
// one and, where unsigned packs are refused (production, ADR-0048), signed
// off; elsewhere an unsigned version counts, as applying one does.
func (d Dependencies) adoptionBar(adopted *config.PackAdoption) reverseChargeBar {
	if adopted == nil || adopted.Country != reverseChargeCountry {
		return barNoUAEPack
	}
	var pack *countrypack.Pack
	if d.Packs != nil { // no library holds no version (Dependencies.Packs)
		pack = d.Packs.Get(adopted.Country, adopted.Version)
	}
	switch {
	case pack == nil:
		return barNotReleased
	case !pack.CarriesReverseChargeSupply():
		return barCarriesNone
	case d.RefuseUnsignedPacks && !pack.SignedOff():
		return barUnsigned
	}
	return barNone
}

// versionName names the adopted pack version, "" when there is none.
func versionName(adopted *config.PackAdoption) string {
	if adopted == nil {
		return ""
	}
	return adopted.Country + " " + adopted.Version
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

// auditReverseCharge refuses change request id's proposal when
// checkReverseCharge finds a code, on its submission or activation
// (action), the refusal audited on the request with the company and the
// code (audit.RefuseProblem: the unit of work keeps it while it rolls the
// request's work back; a company code and a tax code name no one).
func (d Dependencies) auditReverseCharge(ctx context.Context, action string, id uuid.UUID, base, proposed *config.Config) error {
	r := d.checkReverseCharge(base, proposed)
	if r == nil {
		return nil
	}
	return audit.RefuseProblem(ctx, audit.Entry{Action: action, ObjectType: "config.change_request", ObjectID: id,
		Detail: map[string]any{"company": r.Company, "tax_code": r.Code}}, r.problem())
}

// auditReverseChargeOnActivation is auditReverseCharge on the activation
// of change request id, against the active version current.
func (d Dependencies) auditReverseChargeOnActivation(ctx context.Context, tx pgx.Tx, id uuid.UUID, current int32, proposed *config.Config) error {
	base, err := versionDocument(ctx, tx, current)
	if err != nil {
		return err
	}
	return d.auditReverseCharge(ctx, "config.change_request.activate", id, base, proposed)
}
