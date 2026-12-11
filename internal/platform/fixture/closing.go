package fixture

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// CloseCockpit is the configuration of a tenant that closes its periods
// in the close cockpit (ADR-0059), for NewWith: company 2000 keeps 2L
// beside 0L (Parallel), every company signs its closes off without
// separation, company 2000 reports variances against the prior period
// and credits accruals to 219500; a close is a manual task and, waiting
// for it, the parked-entries check.
func CloseCockpit(doc *config.Config) {
	Parallel(doc)
	for i := range doc.Companies {
		doc.Companies[i].Close.SignOffSeparation = new(false)
	}
	doc.Close.Tasks = []config.CloseTask{
		{Code: "AP_CUTOFF", Name: "Supplier invoices of the period entered", Kind: config.CloseManual, DueDay: 2},
		{Code: "NO_PARKED", Name: "No entry of the period left parked", Kind: config.CloseCheck, Check: "no_parked_entries", DueDay: 3,
			DependsOn: []string{"AP_CUTOFF"}},
	}
	co := doc.Company("2000")
	co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "219500", Name: "Accrued liabilities", Type: config.Liability})
	co.Close.AccrualAccount = "219500"
	co.Close.Variance = &config.CloseVariance{Bases: []string{config.BasisPriorPeriod}, ThresholdAmount: "100.00", ThresholdPercent: "10"}
}

// PeriodClose starts the company's close of the fiscal period through
// the API, as the requester (closing.close.manage): its id and ETag. Its
// checklist is the configuration's close tasks (CloseCockpit).
func (e Env) PeriodClose(tb testing.TB, legalEntity uuid.UUID, year, period int) (uuid.UUID, string) {
	tb.Helper()
	made, tag := e.Must(201, "POST", "/v1/period-closes",
		fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": %d, "fiscal_period": %d}`, legalEntity, year, period), "")
	return uuid.MustParse(apitest.String(tb, made, "id")), tag
}

// Accrual is an accrual proposal of the close agent's (AccrualProposal):
// the proposal, its parked entry and the supplier invoice it cites.
type Accrual struct{ ID, Parked, Invoice uuid.UUID }

// AccrualProposal has the tenant's agent propose, through the API, an
// accrual of EUR 100.00 for the courier in the close of company 2000
// (CloseCockpit), citing the supplier's invoice of February that the
// requester enters and posts on 12 March 2026: the proposal is open, its
// entry parked. The tenant needs the invoices' permissions, the agent's
// (agents.session.record, closing.accrual.propose) and ledger.entry.park.
func (e Env) AccrualProposal(tb testing.TB, periodClose uuid.UUID) Accrual {
	tb.Helper()
	e.Tenant.AllCompanies(tb, e.Tenant.Agent)
	agent := e.As(e.Tenant.Agent)
	session, _ := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Propose the accruals of March", "model": "erp-default"}`, "")
	a := Accrual{Invoice: e.SupplierInvoice(tb, e.Supplier, "COURIER-02", "119.00", "19.00", e.AccountItem(tb, "Courier of February", "100.00"))}
	_, tag := e.Must(200, "GET", "/v1/supplier-invoices/"+a.Invoice.String(), "", "")
	e.Must(200, "POST", "/v1/supplier-invoices/"+a.Invoice.String()+":post", `{"posting_date": "2026-03-12"}`, tag)
	made, _ := agent.Must(201, "POST", "/v1/accrual-proposals", fmt.Sprintf(`{"session_id": %q, "close_id": %q, "account_id": %q,
		"amount": {"amount": "100.00", "currency": "EUR"}, "description": "Courier of March",
		"reason": "The courier invoices monthly; March's invoice has not arrived.", "evidence": [{"kind": "supplier_invoice", "document_id": %q}],
		"supplier_id": %q}`, apitest.String(tb, session, "id"), periodClose, e.Account(tb, "2000", "520000"), a.Invoice, e.Supplier), "")
	a.ID, a.Parked = uuid.MustParse(apitest.String(tb, made, "id")), uuid.MustParse(apitest.String(tb, made, "parked_entry_id"))
	return a
}
