package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestGroupAccountsStubbed: the group chart in the API's order with each
// account's type, role, elimination and mapped accounts, asked for with
// the filters chosen and its next page; filters that are not valid and
// the API's refusal are said; the runs' list leads to it and to the
// sheet.
func TestGroupAccountsStubbed(t *testing.T) {
	st := &stubbed{routes: map[string]http.HandlerFunc{
		// The asset history sheet's link needs the journals' and the
		// assets' reads too (x-also-permissions).
		"GET /v1/me":                   answer(200, meJSON(permReadConsolidation, permReadEntries, permReadAssets)),
		"GET /v1/consolidation-groups": answer(200, consolGroupsJSON),
		"GET /v1/consolidation-runs":   answer(200, `{"items":[]}`),
		"GET /v1/group-accounts": answerOf(t, &gen.GroupAccountPage{Items: []gen.GroupAccount{
			{Number: "1000", Name: "Cash", Type: "asset", MappedAccounts: 3},
			{Number: "3900", Name: "Translation reserve", Type: "equity", Role: gen.NewOptString("cta")},
			{Number: "1400", Name: "Intercompany receivables", Type: "asset", Elimination: gen.NewOptEliminationRef(gen.EliminationRef{Code: "IC1",
				Name: "Receivables and payables"})},
			{Number: "9999", Name: "Other", Type: "memo", Role: gen.NewOptString("bridge")}}, NextPageToken: gen.NewOptString("g2")}),
	}}
	_, b, _ := stubStack(t, st)
	holds(t, "the runs' list", b.get(ui.ConsolidationPath).page(t).raw, `href="`+ui.GroupAccountsPath+`"`, `href="`+ui.ConsolAssetSheetPath+`"`)
	page := b.get(ui.GroupAccountsPath + "?type=equity&role=cta").page(t)
	holds(t, "the chart", page.mainText(), "Group chart of accounts", "Cash", "Asset", "Translation reserve", "IC1 Receivables and payables", "memo",
		"bridge")
	holds(t, "the chart", page.raw, "page=g2")
	q := st.queries[len(st.queries)-1]
	if q.Get("type") != "equity" || q.Get("role") != "cta" {
		t.Errorf("asked for: got %v, want the type and role chosen", q)
	}
	status(t, "a type that is none", b.get(ui.GroupAccountsPath+"?type=Asset!"), http.StatusBadRequest)
	st.routes["GET /v1/group-accounts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "refused", b.get(ui.GroupAccountsPath), http.StatusForbidden)
	st.routes["GET /v1/group-accounts"] = answerOf(t, &gen.GroupAccountPage{})
	holds(t, "none", b.get(ui.GroupAccountsPath).page(t).mainText(), "No group account matches")
}

// consolSheetValuesOf are a sheet's values, each amount the one given.
func consolSheetValuesOf(amount string) gen.ConsolidatedAssetHistorySheetValues {
	m := eur(amount)
	return gen.ConsolidatedAssetHistorySheetValues{OpeningCost: m, Acquisitions: m, Retirements: m, Transfers: m, ExchangeDifferences: m, ClosingCost: m,
		OpeningAccumulated: m, Depreciation: m, ImpairmentLosses: m, ImpairmentReversals: m, RetirementsAccumulated: m, TransfersAccumulated: m,
		ExchangeDifferencesAccumulated: m, ClosingAccumulated: m, OpeningNetBookValue: m, ClosingNetBookValue: m}
}

// TestConsolAssetSheetStubbed: the sheet opens on the only group and the
// current year and shows the API's classes, totals, companies and rates;
// a year that is none is said at its field; the API's refusal is said;
// with several groups, none is chosen until the person chooses one.
func TestConsolAssetSheetStubbed(t *testing.T) {
	v := consolSheetValuesOf("12.34")
	row := gen.ConsolidatedAssetHistorySheetRow{ClassCode: "MACH", ClassName: gen.NewOptString("Machines"), OpeningCost: v.OpeningCost,
		Acquisitions: v.Acquisitions, Retirements: v.Retirements, Transfers: v.Transfers, ExchangeDifferences: eur("-3.21"), ClosingCost: v.ClosingCost,
		OpeningAccumulated: v.OpeningAccumulated, Depreciation: v.Depreciation, ImpairmentLosses: v.ImpairmentLosses,
		ImpairmentReversals: v.ImpairmentReversals, RetirementsAccumulated: v.RetirementsAccumulated, TransfersAccumulated: v.TransfersAccumulated,
		ExchangeDifferencesAccumulated: v.ExchangeDifferencesAccumulated, ClosingAccumulated: v.ClosingAccumulated,
		OpeningNetBookValue: v.OpeningNetBookValue, ClosingNetBookValue: v.ClosingNetBookValue}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sheet := gen.ConsolidatedAssetHistorySheet{GroupCode: "ACME", GroupName: "Acme group", FiscalYear: 2026, StartDate: day, EndDate: day.AddDate(1, 0, -1),
		Currency: "EUR", RateType: "M", Items: []gen.ConsolidatedAssetHistorySheetRow{row}, Totals: consolSheetValuesOf("99.99"),
		Companies: []gen.ConsolidatedAssetHistorySheetCompany{
			{LegalEntityID: uuid.New(), CompanyCode: "2000", CompanyName: "Acme GmbH", Role: "parent", LocalCurrency: "EUR", ClosingRate: "1",
				Totals: consolSheetValuesOf("50.00")},
			{LegalEntityID: uuid.New(), CompanyCode: "3000", CompanyName: "Acme Inc", Role: "member", LocalCurrency: "USD", OpeningRate: gen.NewOptString("0.91"),
				ClosingRate: "0.93", Totals: consolSheetValuesOf("49.99")}}}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		// The asset history sheet's link needs the journals' and the
		// assets' reads too (x-also-permissions).
		"GET /v1/me":                   answer(200, meJSON(permReadConsolidation, permReadEntries, permReadAssets)),
		"GET /v1/consolidation-groups": answer(200, consolGroupsJSON),
		"GET /v1/consolidation-groups/ACME/asset-history-sheet": answerOf(t, &sheet),
	}}
	_, b, _ := stubStack(t, st)
	page := b.get(ui.ConsolAssetSheetPath).page(t)
	holds(t, "the sheet", page.mainText(), "Consolidated asset history sheet", "ACME Acme group", "MACH", "Machines", "(3.21) EUR", "99.99", "Acme Inc",
		"0.91", "0.93", "Exchange differences")
	if q := st.queries[len(st.queries)-1]; q.Get("fiscal_year") != "" && q.Get("fiscal_year") != "2026" {
		t.Errorf("asked for year %q", q.Get("fiscal_year"))
	}
	r := b.get(ui.ConsolAssetSheetPath + "?group_code=ACME&fiscal_year=26x")
	status(t, "a year that is none", r, http.StatusUnprocessableEntity)
	st.routes["GET /v1/consolidation-groups/ACME/asset-history-sheet"] = answer(404, problemJSON(404, "consolidation.group_unknown"))
	r = b.get(ui.ConsolAssetSheetPath + "?group_code=ACME&fiscal_year=2026")
	status(t, "refused", r, http.StatusNotFound)
	holds(t, "refused", r.page(t).mainText(), "The sheet could not be shown")
	st.routes["GET /v1/consolidation-groups"] = answer(200, strings.Replace(consolGroupsJSON, `]}`, `,{"code":"BETA","name":"Beta group","group_currency":"EUR",
		"parent":{"legal_entity_id":"0190a3c4-5b6d-7e8f-9a0b-1c2d3e4f5a6c","company_code":"4000","company_name":"Beta","local_currency":"EUR"},
		"members":[],"net_investments":[]}]}`, 1))
	holds(t, "several groups", b.get(ui.ConsolAssetSheetPath).page(t).mainText(), "Choose a group to see its sheet.")
}
