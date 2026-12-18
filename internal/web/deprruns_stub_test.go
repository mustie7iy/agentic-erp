package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// deprRunPermissions are those of an asset accountant who reads assets,
// entries, ledgers, orders and companies and starts depreciation runs.
var deprRunPermissions = []string{permReadAssets, permDeprRunStart, permReadEntries, permReadAccounts, permReadOrders, permReadCompanies}

// deprRunStub are the ids the stubbed tenant's company, ledger, runs and
// asset name.
type deprRunStub struct {
	company, ledger, run, queued, asset, by uuid.UUID
}

func newDeprRunStub() deprRunStub {
	u := uuid.New
	return deprRunStub{company: u(), ledger: u(), run: u(), queued: u(), asset: u(), by: u()}
}

var deprRunAt = time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)

// deprRunEUR is an amount in EUR.
func deprRunEUR(a string) gen.Money { return gen.Money{Amount: a, Currency: "EUR"} }

// deprRunJSON is a run of company 2000 in the leading ledger in the
// status, changed by change.
func deprRunJSON(t *testing.T, x deprRunStub, id uuid.UUID, status string, change func(*gen.DepreciationRun)) string {
	t.Helper()
	r := gen.DepreciationRun{ID: id, LegalEntityID: x.company, CompanyCode: "2000", LedgerID: x.ledger, LedgerCode: "0L", LedgerName: "Leading",
		FiscalYear: 2026, Period: 1, PostingDate: deprRunAt, Currency: "EUR", Status: status, OperationID: uuid.New(), Batches: []gen.DepreciationRunBatch{},
		Version: 2, CreatedAt: deprRunAt, CreatedBy: x.by, UpdatedAt: deprRunAt}
	if status == "posted" {
		r.AssetsPlanned, r.AssetsPosted, r.AssetsSkipped = gen.NewOptInt32(2), gen.NewOptInt32(1), gen.NewOptInt32(1)
		r.Amount = gen.NewOptMoney(deprRunEUR("10.00"))
		r.Batches = []gen.DepreciationRunBatch{{BatchNo: 1, Status: "posted", Assets: 2, AssetsPosted: gen.NewOptInt32(1), AssetsSkipped: gen.NewOptInt32(1),
			Amount: gen.NewOptMoney(deprRunEUR("10.00")), JournalEntryID: gen.NewOptUUID(uuid.New()), JournalEntryFiscalYear: gen.NewOptInt32(2026),
			DocumentNumber: gen.NewOptString("100000042")}, {BatchNo: 2, Status: "planned", Assets: 1}}
	}
	if change != nil {
		change(&r)
	}
	return mrpBody(t, &r)
}

// deprRunPreviewJSON is what January's run of company 2000 would post:
// the press, two lines and a next page.
func deprRunPreviewJSON(t *testing.T, x deprRunStub) string {
	t.Helper()
	ten := deprRunEUR("10.00")
	return mrpBody(t, &gen.DepreciationRunPreview{LegalEntityID: x.company, CompanyCode: "2000", LedgerID: x.ledger, LedgerCode: "0L", LedgerName: "Leading",
		FiscalYear: 2026, Period: 1, PeriodStart: deprRunAt, PeriodEnd: deprRunAt, Currency: "EUR",
		Items: []gen.DepreciationPreviewItem{{AssetID: x.asset, AssetNumber: "1", Description: "Press", ClassCode: "MACHINES", ClassName: "Machinery",
			Method: "sum_of_years", CostCenterCode: gen.NewOptString("ADMIN"), DepreciationAccount: gen.AssetOffsetAccount{ID: uuid.New(), Number: "620000"},
			AccumulatedAccount: gen.AssetOffsetAccount{ID: uuid.New(), Number: "160900"}, Planned: ten, Booked: deprRunEUR("0.00"), Difference: ten}},
		NextPageToken: gen.NewOptString("p2"),
		Totals: gen.DepreciationPreviewTotals{Assets: 1, Planned: ten, Booked: deprRunEUR("0.00"), Difference: ten, Lines: []gen.DepreciationPreviewLine{
			{AccountID: uuid.New(), AccountNumber: "620000", AccountName: "Depreciation", CostCenterCode: gen.NewOptString("ADMIN"),
				ProfitCenterCode: gen.NewOptString("PC1"), Amount: ten},
			{AccountID: uuid.New(), AccountNumber: "160900", AccountName: "Accumulated depreciation", Amount: deprRunEUR("-10.00")}}}})
}

// deprRunSheetValues are a sheet's amounts, each the amount.
func deprRunSheetValues(a string) gen.AssetHistorySheetValues {
	m := deprRunEUR(a)
	return gen.AssetHistorySheetValues{OpeningCost: m, Acquisitions: m, Retirements: m, Transfers: m, ClosingCost: m, OpeningAccumulated: m,
		Depreciation: m, ImpairmentLosses: m, ImpairmentReversals: m, RetirementsAccumulated: m, TransfersAccumulated: m, ClosingAccumulated: m,
		OpeningNetBookValue: m, ClosingNetBookValue: m}
}

// deprRunSheetJSON is company 2000's sheet of 2026: by class, MACHINES; by
// asset, the press with a next page.
func deprRunSheetJSON(t *testing.T, x deprRunStub, byAsset bool) string {
	t.Helper()
	m := deprRunEUR("1200.00")
	row := gen.AssetHistorySheetRow{ClassCode: "MACHINES", ClassName: gen.NewOptString("Machinery"), OpeningCost: m, Acquisitions: m, Retirements: m,
		Transfers: m, ClosingCost: m, OpeningAccumulated: m, Depreciation: m, ImpairmentLosses: m, ImpairmentReversals: m, RetirementsAccumulated: m,
		TransfersAccumulated: m, ClosingAccumulated: deprRunEUR("-111.11"), OpeningNetBookValue: m, ClosingNetBookValue: m}
	sheet := gen.AssetHistorySheet{LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", LedgerID: x.ledger, LedgerCode: "0L",
		LedgerName: "Leading", FiscalYear: 2026, StartDate: deprRunAt, EndDate: deprRunAt, Currency: "EUR", GroupBy: "class",
		Items: []gen.AssetHistorySheetRow{row}, Totals: deprRunSheetValues("1200.00")}
	if byAsset {
		sheet.GroupBy, sheet.NextPageToken = "asset", gen.NewOptString("s2")
		sheet.Items[0].AssetID, sheet.Items[0].AssetNumber, sheet.Items[0].Description = gen.NewOptUUID(x.asset), gen.NewOptString("1"),
			gen.NewOptString("Press")
	}
	return mrpBody(t, &sheet)
}

// deprRunExpensesJSON is company 2000's order expenses of 2026: one item
// with a next page.
func deprRunExpensesJSON(t *testing.T, x deprRunStub) string {
	t.Helper()
	m := deprRunEUR("12.00")
	return mrpBody(t, &gen.AssetOrderExpenses{LegalEntityID: x.company, CompanyCode: "2000", CompanyName: "Acme GmbH", FiscalYear: 2026,
		StartDate: deprRunAt, EndDate: deprRunAt, Currency: "EUR", Items: []gen.AssetOrderExpenseItem{{PurchaseOrderID: x.asset,
			PurchaseOrderNumber: "4500000001", PoItemNo: 1, Description: "Press", AccountID: uuid.New(), AccountNumber: "169000", AccountName: "Asset clearing",
			TaxNotRecovered: m, PriceDifference: m, Expensed: m, GrIrCleared: m}},
		Totals:        gen.AssetOrderExpenseAmounts{TaxNotRecovered: m, PriceDifference: m, Expensed: m, GrIrCleared: m},
		Unattributed:  gen.AssetOrderExpensesUnattributed{Expensed: m, Debits: m, Credits: deprRunEUR("-3.00"), Entries: 4},
		NextPageToken: gen.NewOptString("e2")})
}

// deprRunRoutes are the stubbed tenant's API: company 2000, its leading
// ledger, a run posted and one queued in a list with a next page, the
// preview, the sheet, the order expenses and the starter's name.
func deprRunRoutes(t *testing.T, x deprRunStub, permissions ...string) map[string]http.HandlerFunc {
	t.Helper()
	runs := `{"items":[` + deprRunJSON(t, x, x.run, "posted", nil) + `,` + deprRunJSON(t, x, x.queued, "paused", nil) + `],"next_page_token":"r2"}`
	return map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+masterEntityJSON(x.company, "2000", "active")+`]}`),
		"GET /v1/legal-entities/" + x.company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Europe/Berlin"}`,
			x.company)),
		"GET /v1/ledgers":                                answer(200, `{"items":[`+ledgerJSON(x.ledger, "0L", true, x.company)+`]}`),
		"GET /v1/depreciation-runs":                      answer(200, runs),
		"GET /v1/depreciation-runs/":                     answer(200, deprRunJSON(t, x, x.run, "posted", nil)),
		"GET /v1/depreciation-runs/" + x.queued.String(): answer(200, deprRunJSON(t, x, x.queued, "queued", nil)),
		"POST /v1/depreciation-runs/preview":             answer(200, deprRunPreviewJSON(t, x)),
		"POST /v1/depreciation-runs":                     answer(202, operationJSON(uuid.New(), "assets.depreciate", "queued", fmt.Sprintf(`"/v1/depreciation-runs/%s"`, x.queued), "")),
		"GET /v1/asset-history-sheet":                    answer(200, deprRunSheetJSON(t, x, false)),
		"GET /v1/asset-order-expenses":                   answer(200, deprRunExpensesJSON(t, x)),
		"GET /v1/principal-names":                        answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, x.by)),
	}
}

// deprRunStart is the start's form: the token, a key, and what was
// previewed.
func deprRunStartForm(token string, x deprRunStub, more ...string) url.Values {
	v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, ui.FieldCompany: {x.company.String()}, ui.FieldLedger: {x.ledger.String()},
		ui.FieldYear: {"2026"}, ui.FieldPeriod: {"1"}}
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// TestDeprRunsStubbed: the runs' list with its tabs, filters and a next
// page; a run's page with its batches and entry, its failure in the
// person's words or the API's; the poll of a run still running and of
// one ended; the list's year that is none; a reader offered no new run.
func TestDeprRunsStubbed(t *testing.T) {
	t.Parallel()
	x := newDeprRunStub()
	st := &stubbed{routes: deprRunRoutes(t, x, deprRunPermissions...)}
	_, b, _ := stubStack(t, st)

	runs := b.get(ui.DepreciationRunsPath + "?status=posted&fiscal_year=2026&legal_entity_id=" + x.company.String())
	status(t, "the runs", runs, http.StatusOK)
	holds(t, "the runs", runs.page(t).mainText(), "2000", "Posted", "paused", "Avery", "0L")
	if !strings.Contains(runs.body, "page=r2") || !strings.Contains(runs.body, `href="/depreciation-runs/new?legal_entity_id=`) {
		t.Error("the runs: got no next page or no new run")
	}
	status(t, "a year that is none", b.get(ui.DepreciationRunsPath+"?fiscal_year=26"), http.StatusBadRequest)
	status(t, "a company that is none", b.get(ui.DepreciationRunsPath+"?legal_entity_id=x"), http.StatusBadRequest)

	run := b.get(ui.DepreciationRunPath(x.run.String()) + "?done=started")
	status(t, "the run", run, http.StatusOK)
	holds(t, "the run", run.page(t).mainText(), "The depreciation run is started.", "100000042", "planned", "Avery", "0L Leading")
	if !strings.Contains(run.body, `href="/journal/entries/`) {
		t.Error("the run: got its batch's entry unlinked")
	}
	poll := b.get(ui.DepreciationRunStatusPath(x.queued.String()), "HX-Request", "true")
	status(t, "polled while it waits", poll, http.StatusNoContent)
	ended := b.get(ui.DepreciationRunStatusPath(x.run.String()), "HX-Request", "true")
	if got := ended.header.Get("HX-Redirect"); got != ui.DepreciationRunPath(x.run.String()) {
		t.Errorf("polled once ended: got HX-Redirect %q, want the run's page", got)
	}

	for code, want := range map[string]string{"assets.run_cancelled": "The run was cancelled", "ledger.period_not_open": "The period is not open in the ledger",
		"x.unknown": "Something odd."} {
		st.routes["GET /v1/depreciation-runs/"] = answer(200, deprRunJSON(t, x, x.run, "failed", func(r *gen.DepreciationRun) {
			r.Error = gen.NewOptDepreciationRunError(gen.DepreciationRunError{Code: code, Detail: "Something odd."})
		}))
		holds(t, "a run failed by "+code, b.get(ui.DepreciationRunPath(x.run.String())).page(t).mainText(), "The run failed", want)
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadAssets))
	ro := b.get(ui.DepreciationRunsPath)
	if strings.Contains(ro.body, ui.NewDepreciationRunPath) {
		t.Error("a reader: got the new run offered")
	}
	st.routes["GET /v1/depreciation-runs/"] = answer(200, deprRunJSON(t, x, x.run, "posted", nil))
	if r := b.get(ui.DepreciationRunPath(x.run.String())); strings.Contains(r.body, `href="/journal/entries/`) {
		t.Error("a reader of no entries: got the batch's entry linked")
	}
}

// TestDeprRunFormStubbed: the new run's form with the only company's
// year; the preview with its lines, its asset and a next page; a
// preview refused, one asked without its period; the start sent and
// redirected to its run, an Operation that names no run, a start whose
// fields are not ones said with the key kept, one refused said with a
// fresh key and the preview read again; a reader barred from both.
func TestDeprRunFormStubbed(t *testing.T) {
	t.Parallel()
	x := newDeprRunStub()
	st := &stubbed{routes: deprRunRoutes(t, x, deprRunPermissions...)}
	_, b, token := stubStack(t, st)

	form := b.get(ui.NewDepreciationRunPath)
	status(t, "the form", form, http.StatusOK)
	if got := field(form.page(t).form(ui.NewDepreciationRunPath), ui.FieldYear); got != "2026" {
		t.Errorf("the form: got year %q, want the only company's", got)
	}
	preview := ui.NewDepreciationRunFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldYear: {"2026"}, ui.FieldPeriod: {"1"}})
	pv := b.get(preview)
	status(t, "the preview", pv, http.StatusOK)
	holds(t, "the preview", pv.page(t).mainText(), "What the run would post", "Press", "sum_of_years", "PC1", "620000 Depreciation", "To post")
	if !strings.Contains(pv.body, "page=p2") || !strings.Contains(pv.body, ui.FixedAssetPath(x.asset.String())) {
		t.Error("the preview: got no next page or no link to the asset")
	}
	status(t, "a preview without its period", b.get(ui.NewDepreciationRunPath+"?fiscal_year=2026&period="), http.StatusUnprocessableEntity)
	status(t, "a preview of a ledger that is none", b.get(preview+"&ledger_id=x"), http.StatusUnprocessableEntity)

	started := b.do(http.MethodPost, ui.NewDepreciationRunPath, deprRunStartForm(token, x))
	if started.location() != ui.DepreciationRunPath(x.queued.String())+"?done=started" {
		t.Errorf("started: got to %q, want the run's page", started.location())
	}
	st.routes["POST /v1/depreciation-runs"] = answer(202, operationJSON(uuid.New(), "assets.depreciate", "queued", `null`, ""))
	if lost := b.do(http.MethodPost, ui.NewDepreciationRunPath, deprRunStartForm(token, x)); lost.location() != ui.DepreciationRunsPath {
		t.Errorf("an Operation without its run: got to %q, want the list", lost.location())
	}
	v := deprRunStartForm(token, x, ui.FieldPeriod, "17", ui.FieldYear, "")
	invalid := b.do(http.MethodPost, ui.NewDepreciationRunPath, v)
	status(t, "a start invalid", invalid, http.StatusUnprocessableEntity)
	holds(t, "a start invalid", invalid.page(t).mainText(), "Enter the fiscal year.", "Enter a period from 1 to 16.")
	noCompany := b.do(http.MethodPost, ui.NewDepreciationRunPath, deprRunStartForm(token, x, ui.FieldCompany, "x"))
	holds(t, "a start of no company", noCompany.page(t).mainText(), "Choose the company.")

	st.routes["POST /v1/depreciation-runs"] = answer(409, problemJSON(409, "assets.run_in_progress"))
	v = deprRunStartForm(token, x)
	refused := b.do(http.MethodPost, ui.NewDepreciationRunPath, v)
	status(t, "a start refused", refused, http.StatusConflict)
	holds(t, "a start refused", refused.page(t).mainText(), "The run was not started", "queued or running already", "What the run would post")
	if got := field(formByID(t, refused.page(t), "deprrun-start"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("a start refused: got key %q, want a fresh one", got)
	}
	st.routes["POST /v1/depreciation-runs/preview"] = answer(422, problemJSON(422, "assets.special_period"))
	pr := b.get(preview)
	status(t, "a preview refused", pr, http.StatusUnprocessableEntity)
	holds(t, "a preview refused", pr.page(t).mainText(), "The run could not be previewed", "A special period")

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadAssets))
	barred := b.get(ui.NewDepreciationRunPath)
	status(t, "a reader at the form", barred, http.StatusForbidden)
	holds(t, "a reader at the form", barred.page(t).mainText(), "You may not start depreciation runs.")
	status(t, "a reader's start", b.do(http.MethodPost, ui.NewDepreciationRunPath, deprRunStartForm(token, x)), http.StatusForbidden)
}

// TestDeprRunKeyKept: a start its own checks refused sent nothing, so
// sent again whole it goes to the API under the key the form was given:
// the one request, never a second run.
func TestDeprRunKeyKept(t *testing.T) {
	t.Parallel()
	x := newDeprRunStub()
	st := &stubbed{routes: deprRunRoutes(t, x, deprRunPermissions...)}
	var sent sentCall
	st.routes["POST /v1/depreciation-runs"] = receive(&sent, 202, operationJSON(uuid.New(), "assets.depreciate", "queued", `null`, ""))
	_, b, token := stubStack(t, st)
	v := deprRunStartForm(token, x, ui.FieldPeriod, "")
	status(t, "a start without its period", b.do(http.MethodPost, ui.NewDepreciationRunPath, v), http.StatusUnprocessableEntity)
	if sent.key != "" {
		t.Errorf("a start without its period: got %q sent, want nothing", sent.key)
	}
	v.Set(ui.FieldPeriod, "1")
	status(t, "sent again with its period", b.do(http.MethodPost, ui.NewDepreciationRunPath, v), http.StatusSeeOther)
	if sent.key != v.Get("idempotency_key") {
		t.Errorf("sent again: got key %q, want the form's %q", sent.key, v.Get("idempotency_key"))
	}
	want := fmt.Sprintf(`{"legal_entity_id":%q,"ledger_id":%q,"fiscal_year":2026,"period":1}`, x.company, x.ledger)
	if sent.body != want {
		t.Errorf("sent again: got %s, want %s", sent.body, want)
	}
}

// TestDeprRunSheetStubbed: the sheet by class and by asset with its
// download and the way to the order expenses; the download; the sheet's
// filters that are not ones; the companies to choose from; the order
// expenses, an order linked for a reader of orders only.
func TestDeprRunSheetStubbed(t *testing.T) {
	t.Parallel()
	x := newDeprRunStub()
	st := &stubbed{routes: deprRunRoutes(t, x, deprRunPermissions...)}
	_, b, _ := stubStack(t, st)

	sheet := b.get(ui.AssetHistorySheetPath)
	status(t, "the sheet", sheet, http.StatusOK)
	holds(t, "the sheet", sheet.page(t).mainText(), "MACHINES", "Machinery", "Acquisition cost", "Closing net book value", "111.11", "Download CSV")
	if !strings.Contains(sheet.body, ui.AssetOrderExpensesPath+"?") || !strings.Contains(sheet.body, ui.AssetHistorySheetCSV+"?") {
		t.Error("the sheet: got no way to the order expenses or no download")
	}
	st.routes["GET /v1/asset-history-sheet"] = answer(200, deprRunSheetJSON(t, x, true))
	byAsset := b.get(ui.AssetHistorySheetPath + "?group_by=asset&class=machines")
	holds(t, "by asset", byAsset.page(t).mainText(), "Press")
	if !strings.Contains(byAsset.body, ui.FixedAssetPath(x.asset.String())) || !strings.Contains(byAsset.body, "page=s2") {
		t.Error("by asset: got no link to the asset or no next page")
	}

	st.routes["GET /v1/asset-history-sheet"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page_token") == "" {
			answer(200, deprRunSheetJSON(t, x, true))(w, r)
			return
		}
		answer(200, deprRunSheetJSON(t, x, false))(w, r)
	}
	dl := b.get(ui.AssetHistorySheetCSVFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldDeprRunGroup: {"asset"}}))
	status(t, "the download", dl, http.StatusOK)
	if got := dl.header.Get("Content-Disposition"); got != `attachment; filename="asset-history-sheet-2026.csv"` {
		t.Errorf("the download: got %q", got)
	}
	holds(t, "the download", dl.body, `"MACHINES",1,"Press","EUR",1200.00`, `"MACHINES",,"Machinery","EUR"`, "-111.11")
	status(t, "a download of no company", b.get(ui.AssetHistorySheetCSV), http.StatusBadRequest)

	for name, path := range map[string]string{"a company that is none": "?legal_entity_id=x", "a ledger that is none": "?ledger_id=x",
		"a year that is none": "?fiscal_year=26"} {
		status(t, name, b.get(ui.AssetHistorySheetPath+path), http.StatusBadRequest)
	}

	first := uuid.New()
	two := `{"items":[` + masterEntityJSON(x.company, "2000", "active") + `,` + masterEntityJSON(first, "1000", "active") + `]}`
	st.routes["GET /v1/legal-entities"] = answer(200, two)
	var asked []string
	sheetRoute := st.routes["GET /v1/asset-history-sheet"]
	st.routes["GET /v1/asset-history-sheet"] = func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("legal_entity_id"))
		sheetRoute(w, r)
	}
	b.get(ui.AssetHistorySheetPath).page(t)
	b.get(ui.AssetHistorySheetPath, "Referer", b.s.public+ui.AssetOrderExpensesFor(url.Values{ui.FieldCompany: {x.company.String()}}))
	if want := []string{first.String(), x.company.String()}; !slices.Equal(asked, want) {
		t.Errorf("two companies, none in the address: got the sheets of %v, want the first by name's, then the page before's %v", asked, want)
	}
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[]}`)
	choose := b.get(ui.AssetHistorySheetPath).page(t)
	holds(t, "no company", choose.mainText(), "Choose a company to see its report.")
	if !links(choose)[ui.AssetOrderExpensesPath] {
		t.Errorf("no company: got the links %v, want the order expenses offered before a company is chosen", links(choose))
	}
	holds(t, "no company's expenses", b.get(ui.AssetOrderExpensesPath).page(t).mainText(), "Choose a company to see its report.")

	expenses := b.get(ui.AssetOrderExpensesFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldYear: {"2026"}}))
	status(t, "the order expenses", expenses, http.StatusOK)
	holds(t, "the order expenses", expenses.page(t).mainText(), "4500000001", "Asset clearing", "Not attributable to an item", "3.00")
	if !strings.Contains(expenses.body, ui.PurchaseOrderPath(x.asset.String())) || !strings.Contains(expenses.body, "page=e2") {
		t.Error("the order expenses: got the order unlinked or no next page")
	}
	status(t, "expenses of a year that is none", b.get(ui.AssetOrderExpensesPath+"?fiscal_year=x&legal_entity_id="+x.company.String()),
		http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadAssets, permReadCompanies))
	if r := b.get(ui.AssetOrderExpensesPath + "?legal_entity_id=" + x.company.String()); strings.Contains(r.body, ui.PurchaseOrderPath(x.asset.String())) {
		t.Error("a reader of no orders: got the order linked")
	}
}

// TestDeprRunUnavailable: an API that cannot answer makes each page
// unavailable, never a half page; its 401 signs the person in again; a
// run refused is said on a page of its own, one it does not know is not
// found; a list or a report refused is said in its place; an address or
// a form that is not the page's is refused. One stack serves every case,
// its API's answers changed between them, so the cases run one after
// another (and the test with them: its subtests may not run in parallel).
func TestDeprRunUnavailable(t *testing.T) {
	x := newDeprRunStub()
	st := &stubbed{routes: deprRunRoutes(t, x, deprRunPermissions...)}
	_, b, token := stubStack(t, st)
	run, sheet := ui.DepreciationRunPath(x.run.String()), ui.AssetHistorySheetPath
	preview := ui.NewDepreciationRunFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldYear: {"2026"}, ui.FieldPeriod: {"1"}})
	csv := ui.AssetHistorySheetCSVFor(url.Values{ui.FieldCompany: {x.company.String()}, ui.FieldYear: {"2026"}})
	expenses := ui.AssetOrderExpensesFor(url.Values{ui.FieldCompany: {x.company.String()}})
	cases := []struct {
		name, route, method, path string
		answer, want              int
	}{
		{"runs: who am I", "GET /v1/me", http.MethodGet, ui.DepreciationRunsPath, 401, http.StatusSeeOther},
		{"runs", "GET /v1/depreciation-runs", http.MethodGet, ui.DepreciationRunsPath, 503, http.StatusServiceUnavailable},
		{"runs refused", "GET /v1/depreciation-runs", http.MethodGet, ui.DepreciationRunsPath, 403, http.StatusForbidden},
		{"run: who am I", "GET /v1/me", http.MethodGet, run, 401, http.StatusSeeOther},
		{"run", "GET /v1/depreciation-runs/", http.MethodGet, run, 503, http.StatusServiceUnavailable},
		{"run refused", "GET /v1/depreciation-runs/", http.MethodGet, run, 403, http.StatusForbidden},
		{"run not found", "GET /v1/depreciation-runs/", http.MethodGet, run, 404, http.StatusNotFound},
		{"run id", "", http.MethodGet, "/depreciation-runs/x", 0, http.StatusNotFound},
		{"new run: who am I", "GET /v1/me", http.MethodGet, preview, 401, http.StatusSeeOther},
		{"new run: preview", "POST /v1/depreciation-runs/preview", http.MethodGet, preview, 503, http.StatusServiceUnavailable},
		{"start: who am I", "GET /v1/me", http.MethodPost, ui.NewDepreciationRunPath, 401, http.StatusSeeOther},
		{"start", "POST /v1/depreciation-runs", http.MethodPost, ui.NewDepreciationRunPath, 503, http.StatusServiceUnavailable},
		{"start without its key", "", http.MethodPost, ui.NewDepreciationRunPath + "#nokey", 0, http.StatusBadRequest},
		{"sheet: who am I", "GET /v1/me", http.MethodGet, sheet, 401, http.StatusSeeOther},
		{"sheet", "GET /v1/asset-history-sheet", http.MethodGet, sheet, 503, http.StatusServiceUnavailable},
		{"sheet refused", "GET /v1/asset-history-sheet", http.MethodGet, sheet, 422, http.StatusUnprocessableEntity},
		{"download: who am I", "GET /v1/me", http.MethodGet, csv, 401, http.StatusSeeOther},
		{"download refused", "GET /v1/asset-history-sheet", http.MethodGet, csv, 403, http.StatusForbidden},
		{"expenses: who am I", "GET /v1/me", http.MethodGet, expenses, 401, http.StatusSeeOther},
		{"expenses", "GET /v1/asset-order-expenses", http.MethodGet, expenses, 503, http.StatusServiceUnavailable},
		{"expenses refused", "GET /v1/asset-order-expenses", http.MethodGet, expenses, 403, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st.routes = deprRunRoutes(t, x, deprRunPermissions...)
			if tc.route != "" {
				st.routes[tc.route] = answer(tc.answer, problemJSON(tc.answer, "identity.permission_missing"))
			}
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				v := deprRunStartForm(token, x)
				path, nokey := strings.CutSuffix(tc.path, "#nokey")
				if nokey {
					v.Del("idempotency_key")
				}
				r = b.do(tc.method, path, v)
			}
			status(t, tc.name, r, tc.want)
			if tc.answer == http.StatusUnauthorized {
				st.routes = deprRunRoutes(t, x, deprRunPermissions...)
				b.signIn()
				token = b.csrf()
			}
		})
	}
}
