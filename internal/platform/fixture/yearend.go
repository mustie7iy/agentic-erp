package fixture

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// YearEndPermissions are the permissions of the accountant who works on a
// year close and carries a year's balances forward (ADR-0060), besides
// ClosePermissions.
var YearEndPermissions = []string{"closing.close.read", "closing.close.manage", "closing.close.sign_off", "ledger.carry_forward.run"}

// YearTasks gives the close template the year tasks of a small checklist
// (ADR-0059, ADR-0060 §2), for NewWith: the auditors' adjustments, the
// equity review that waits for them, and the check that nothing of the
// year is left parked.
func YearTasks(doc *config.Config) {
	doc.Close.YearTasks = []config.CloseTask{
		{Code: "AUDIT", Name: "Auditors' adjustments entered", Kind: config.CloseManual, DueDay: 20},
		{Code: "EQUITY", Name: "Retained earnings reviewed", Kind: config.CloseManual, DueDay: 25, DependsOn: []string{"AUDIT"}},
		{Code: "PARKED", Name: "No entry of the year left parked", Kind: config.CloseCheck, Check: "no_parked_entries", DueDay: 20},
	}
}

// NextYear sets up the fiscal year after 2026 in every company of the
// document and gives each the retained earnings account 330000, for
// NewWith: what a balance carry-forward of 2026 needs (ADR-0060 §4, §5:
// a year is set up by its number ranges). Years already holds 2027 once
// a company's day may be in it.
func NextYear(doc *config.Config) {
	for i := range doc.Companies {
		co := &doc.Companies[i]
		co.ChartOfAccounts = append(slices.Clone(co.ChartOfAccounts), config.Account{Number: "330000", Name: "Retained earnings", Type: config.Equity})
		co.YearEnd.RetainedEarningsAccount = "330000"
		if !slices.Contains(Years(), 2027) {
			doc.NumberRanges = append(doc.NumberRanges, yearRanges(co.Code, 2027)...)
		}
	}
}

// YearClose starts the company's year close of the fiscal year through
// the API, as the requester (closing.close.manage): its id and ETag. The
// configuration needs year tasks (YearTasks).
func (e Env) YearClose(tb testing.TB, legalEntity uuid.UUID, year int) (uuid.UUID, string) {
	tb.Helper()
	made, tag := e.Must(201, "POST", "/v1/year-closes", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": %d}`, legalEntity, year), "")
	return uuid.MustParse(apitest.String(tb, made, "id")), tag
}

// ClosePeriods closes the company's open periods of the fiscal year up to
// last, in every ledger it keeps, through the API as the accountant does
// (ledger.period.read, ledger.period.manage): nothing more is posted
// into them.
func (e Env) ClosePeriods(tb testing.TB, legalEntity uuid.UUID, year, last int) {
	tb.Helper()
	path := fmt.Sprintf("/v1/fiscal-periods?legal_entity_id=%s&fiscal_year=%d&status=open&page_size=200", legalEntity, year)
	page, _ := e.Must(200, "GET", path, "", "")
	for _, it := range apitest.List(tb, page, "items") {
		p := it.(map[string]any)
		n, err := strconv.Atoi(jsonNumber(p["period"]))
		if err != nil {
			tb.Fatalf("fiscal period %v: its number: %v", p["id"], err)
		}
		if n > last {
			continue
		}
		period := "/v1/fiscal-periods/" + apitest.String(tb, p, "id")
		_, tag := e.Must(200, "GET", period, "", "")
		e.Must(200, "POST", period+":close", "", tag)
	}
}

// CloseYear closes every open period of the company's fiscal year
// (ClosePeriods).
func (e Env) CloseYear(tb testing.TB, legalEntity uuid.UUID, year int) {
	tb.Helper()
	e.ClosePeriods(tb, legalEntity, year, 16)
}

// CarryForward closes the company's fiscal year and carries its balances
// forward into the next one in every ledger it keeps, through the API
// (ledger.carry_forward.run, ledger.entry.read): the runs' ids, the
// leading ledger's first. The configuration needs NextYear.
func (e Env) CarryForward(tb testing.TB, legalEntity uuid.UUID, year int) []uuid.UUID {
	tb.Helper()
	e.CloseYear(tb, legalEntity, year)
	made, _ := e.Must(201, "POST", "/v1/balance-carry-forwards", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": %d}`, legalEntity, year), "")
	var runs []uuid.UUID
	for _, it := range apitest.List(tb, made, "items") {
		runs = append(runs, uuid.MustParse(apitest.String(tb, it.(map[string]any), "id")))
	}
	return runs
}
