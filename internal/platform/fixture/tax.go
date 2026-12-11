package fixture

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TaxPermissions are the permissions of the accountant who prepares and
// files tax returns (ADR-0049 §9), and of the requester who posts the
// taxed sale and closes the periods a return reads (TaxSale, TaxReturn).
var TaxPermissions = []string{"tax.registration.read", "tax.return.read", "tax.return.prepare", "tax.return.file", "ledger.rate.maintain",
	"ledger.entry.read", "ledger.entry.post", "ledger.period.read", "ledger.period.manage"}

// TaxFiling is Maple with what a return of company 3000 needs, for NewWith
// with MapleCompany: the company adopts Canada's country pack 2026.6 and
// files its GST/HST return (GST34) quarterly with the CRA from January
// 2026, set in the configuration as a tenant sets it; its sales carry
// GS5, GST at 5% on account 240000.
func TaxFiling(doc *config.Config) {
	Maple(doc)
	co := doc.Company("3000")
	co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "240000", Name: "GST/HST payable", Type: config.Liability})
	co.TaxCodes = append(co.TaxCodes, config.TaxCode{Code: "GS5", Description: "GST 5%", Direction: config.TaxOutput, Kind: config.TaxStandard,
		Components: []config.TaxComponent{{Key: "gst", Jurisdiction: "CA", AccountKey: config.KeyOutput, Account: "240000",
			Rates: []config.TaxRate{{RatePercent: "5", ValidFrom: "2026-01-01"}}}}})
	co.TaxRegistrations = []config.TaxRegistration{{Code: "GSTHST", Authority: "CRA", Number: "123456782 RT 0001", ReturnType: "GST34",
		Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01"}}
	doc.Packs = append(doc.Packs, config.PackAdoption{Company: "3000", Country: "CA", Version: "2026.6", AppliedOn: "2026-01-01"})
}

// Company is the id of the tenant's legal entity of the code.
func (e Env) Company(tb testing.TB, code string) uuid.UUID {
	tb.Helper()
	var id uuid.UUID
	pgtest.Scan(tb, `SELECT id FROM tenancy.legal_entity WHERE tenant_id = $1 AND code = $2`, []any{e.Tenant.ID, code}, &id)
	return id
}

// TaxRegistration is the id of the tenant's tax registration of the code,
// as the API lists it (tax.registration.read).
func (e Env) TaxRegistration(tb testing.TB, code string) uuid.UUID {
	tb.Helper()
	page, _ := e.Must(200, "GET", "/v1/tax-registrations?page_size=200", "", "")
	for _, it := range apitest.List(tb, page, "items") {
		if r := it.(map[string]any); r["code"] == code {
			return uuid.MustParse(apitest.String(tb, r, "id"))
		}
	}
	tb.Fatalf("tax registration %s: not among %v", code, page["items"])
	return uuid.Nil
}

// TaxSale posts, through the API, a sale of company 3000 (TaxFiling) on
// 20 January 2026: CAD 2,000.00 with GST of 100.00, after recording CAD's
// average rate into the group's EUR. The first quarter's return then
// reports them (lines 101 and 103 of the GST34).
func (e Env) TaxSale(tb testing.TB) {
	tb.Helper()
	e.Must(201, "POST", "/v1/exchange-rates", `{"rate_type": "average", "from_currency": "CAD", "to_currency": "EUR", "valid_from": "2026-01-01",
		"rate": "0.68", "source": "BOC"}`, "")
	line := func(account, amount, code string) string {
		return fmt.Sprintf(`{"account_id": %q, "amount": {"amount": %q, "currency": "CAD"}%s}`, e.Account(tb, "3000", account), amount, code)
	}
	e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-01-20", "posting_date": "2026-01-20",
		"currency": "CAD", "header_text": "Sale with GST", "lines": [%s, %s, %s]}`, e.Company(tb, "3000"), line("100000", "2100.00", ""),
		line("400000", "-2000.00", `, "tax_code": "GS5"`), line("240000", "-100.00", `, "tax_code": "GS5"`)), "")
}

// TaxReturn closes company 3000's periods of the first quarter of 2026
// and prepares the quarter's return of its registration GSTHST
// (TaxFiling) through the API as by, who holds tax.return.prepare; with
// approved, the tenant's approvers approve it. It returns the
// registration's id and the return's.
func (e Env) TaxReturn(tb testing.TB, by pgtest.Actor, approved bool) (registration, ret uuid.UUID) {
	tb.Helper()
	registration = e.TaxRegistration(tb, "GSTHST")
	e.ClosePeriods(tb, e.Company(tb, "3000"), 2026, 3)
	made, _ := e.As(by).Must(201, "POST", "/v1/tax-registrations/"+registration.String()+"/returns", `{"period_start": "2026-01-01"}`, "")
	ret = uuid.MustParse(apitest.String(tb, made, "id"))
	if approved {
		e.Approve(tb, ret.String())
	}
	return registration, ret
}
