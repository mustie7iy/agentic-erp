package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the assets', the leases', the revenue recognition's
// and the analytics' screens (lookups_las.go) against each screen's stub
// with the API's lookup: what each page reads of it and offers, what a
// send finds through it, and what a person who holds the lookup's
// permissions, and not the read of the records behind a list, is offered
// and sends.

// lasPage asks a page and checks the lists read for it and its
// controls, by id, for what each one's opening tag must hold.
func lasPage(t *testing.T, name string, b *browser, asked func() []string, path string, read []string, controls map[string][]string, holds ...string) {
	t.Helper()
	asked()
	r := b.get(path)
	status(t, name, r, http.StatusOK)
	if got := asked(); !slices.Equal(got, read) {
		t.Errorf("%s: got the lists %q read, want %q", name, got, read)
	}
	wantPicks(t, name, r.body, controls)
	for _, want := range holds {
		if !strings.Contains(r.body, want) {
			t.Errorf("%s: got no %s in the page", name, want)
		}
	}
}

// lasRefused posts a form whose picker names what is no entry of its
// list: the field says so and nothing is sent.
func lasRefused(t *testing.T, name string, b *browser, path string, v url.Values, sent *sentCall) {
	t.Helper()
	*sent = sentCall{}
	r := b.do(http.MethodPost, path, v)
	status(t, name, r, http.StatusUnprocessableEntity)
	holds(t, name, r.page(t).mainText(), notListed)
	if sent.body != "" {
		t.Errorf("%s: got %s sent, want nothing", name, sent.body)
	}
}

// TestAssetPostFormsPick: an acquisition's form searches the company's
// assets and, against an account, the asset's company's accounts, and
// chooses its currency from the currencies; the impairment's form
// chooses its currency too, and the worklist its year from the
// company's. A person who holds the lookup's permissions and may not
// read the accounts sends the asset and the account picked, by the ids
// the lists hold; a number that is no entry is refused on its field and
// nothing is sent.
func TestAssetPostFormsPick(t *testing.T) {
	t.Parallel()
	x, account := newAssetPostStubIDs(), uuid.New()
	st := assetPostStubbed(t, x, picking(permReadAssets, permPostAssets, permReadEntries, permReadCompanies)...)
	_, b, token := stubStack(t, st)
	asked := st.offer(t, map[string]uuid.UUID{"asset 100001": x.asset, "account 100002": account})
	source, asset, company := ui.AssetPostSourceOf(x.entry.String(), 2), x.asset.String(), x.company.String()

	lasPage(t, "from a line", b, asked, ui.AssetPostAcquireFrom(source, company, "CAD", ""), []string{"currency|"}, map[string][]string{
		"assetpost-acq-asset":    {`data-erp-pick="search"`, `hx-get="/lookups/fixed-asset"`, `hx-include="#assetpost-acq-company"`},
		"assetpost-acq-currency": {`<select`, `data-erp-pick="list"`}}, `<option selected value="CAD">CAD Canadian Dollar</option>`)
	lasPage(t, "against an account", b, asked, ui.NewAcquisitionForAsset(asset), []string{"currency|"}, map[string][]string{
		"assetpost-acq-offset": {`data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=` + company + `"`}},
		"A G/L account of the company: no reconciliation account")
	if body := b.get(ui.NewAcquisitionForAsset(asset)).body; strings.Contains(body, `value="300000"`) {
		t.Error("against an account: got the accounts suggested, want them searched")
	}
	lasPage(t, "an impairment", b, asked, ui.NewImpairmentFor(asset), []string{"currency|"}, map[string][]string{
		"assetpost-imp-currency": {`<select`, `data-erp-pick="list"`}})
	lasPage(t, "the worklist", b, asked, ui.ClearingItemsPath+"?legal_entity_id="+company, []string{"fiscal_year|" + company}, map[string][]string{
		"assetpost-clearing-year": {`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#assetpost-clearing-company"`}},
		`2026 2026-01-01/2026-12-31</option>`)

	var sent sentCall
	st.fixedAssetSet("POST /v1/asset-acquisitions", receive(&sent, 201, mrpBody(t, ptr(assetPostAcqOf(x, x.acq, "posted", true)))))
	line := func(number string) url.Values {
		return assetPostForm(token, ui.FieldSource, source, ui.FieldCompany, company, ui.FieldAssetPostNumber, number, ui.FieldAssetPostAmount, "5000",
			ui.FieldCurrency, "CAD")
	}
	against := func(number string) url.Values {
		return assetPostForm(token, ui.FieldAsset, asset, ui.FieldAssetPostOffset, number, ui.FieldAssetPostAmount, "8500.00", ui.FieldCurrency, "CAD")
	}
	asked()
	status(t, "the asset picked", b.do(http.MethodPost, ui.NewAcquisitionPath, line("100001")), http.StatusSeeOther)
	if !strings.Contains(sent.body, `"asset_id":"`+asset+`"`) || !slices.Contains(asked(), "asset|"+company) {
		t.Errorf("the asset picked: got %s sent, want the id the company's list holds", sent.body)
	}
	status(t, "the account picked", b.do(http.MethodPost, ui.NewAcquisitionPath, against("100002")), http.StatusSeeOther)
	if !strings.Contains(sent.body, `"offset_account_id":"`+account.String()+`"`) || !slices.Contains(asked(), "account|"+company) {
		t.Errorf("the account picked: got %s sent, want the id the company's list holds", sent.body)
	}
	lasRefused(t, "an asset that is no entry", b, ui.NewAcquisitionPath, line("999"), &sent)
	lasRefused(t, "an account that is no entry", b, ui.NewAcquisitionPath, against("300000"), &sent)
}

// TestAssetRetFormsPick: the question of which asset searches the
// company's assets and leads to the form of the one picked; a transfer's
// form searches the asset's company's cost centers, profit centers and
// assets, and suggests none of its own. A person who holds the lookup's
// permissions and may not read the centers sends the center and the
// receiving asset picked by the ids the lists hold; what is no entry is
// refused on its field and nothing is sent.
func TestAssetRetFormsPick(t *testing.T) {
	t.Parallel()
	x, center, profit := newAssetRetStub(), uuid.New(), uuid.New()
	x.may(picking(permReadAssets, permPostAssets, permReadEntries, permReadCompanies)...)
	st := assetRetStubbed(t, x)
	_, b, token := stubStack(t, st)
	asked := st.offer(t, map[string]uuid.UUID{"asset 7": x.press, "asset 8": x.receiver, "cost_center CC-200": center, "profit_center PC1": profit})
	company := x.company.String()

	lasPage(t, "which asset", b, asked, ui.NewTransferPath, nil, map[string][]string{
		"assetret-choose-number": {`data-erp-pick="search"`, `hx-get="/lookups/fixed-asset"`, `hx-include="#assetret-choose-company"`}})
	choose := func(number string) response {
		return b.get(ui.NewRetirementPath + "?" + url.Values{ui.FieldCompany: {company}, ui.FieldAssetRetNumber: {number}}.Encode())
	}
	if r := choose("7"); r.location() != ui.NewRetirementFor(x.press.String()) {
		t.Errorf("the press picked: got to %q, want its form", r.location())
	}
	none := choose("99")
	status(t, "an asset that is no entry", none, http.StatusUnprocessableEntity)
	holds(t, "an asset that is no entry", none.page(t).mainText(), notListed)

	in := "?legal_entity_id=" + company + `"`
	lasPage(t, "a transfer", b, asked, ui.NewTransferFor(x.press.String()), nil, map[string][]string{
		"assetret-cost-center":   {`data-erp-pick="search"`, `hx-get="/lookups/cost-center` + in},
		"assetret-profit-center": {`data-erp-pick="search"`, `hx-get="/lookups/profit-center` + in},
		"assetret-receiver":      {`data-erp-pick="search"`, `hx-get="/lookups/fixed-asset` + in}}, "Only for an asset without a cost center.")
	if body := b.get(ui.NewTransferFor(x.press.String())).body; strings.Contains(body, `<option value="2000"`) {
		t.Error("a transfer: got the centers suggested, want them searched")
	}

	var sent sentCall
	st.fixedAssetSet("POST /v1/asset-transfers", receive(&sent, 201, mrpBody(t, assetRetPtr(assetRetTransferOfStub(x, "center", "posted")))))
	for name, tc := range map[string]struct {
		fields []string
		want   string
	}{
		"to a cost center":   {[]string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetCostCenter, "cc-200"}, `"cost_center_id":"` + center.String()},
		"to a profit center": {[]string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetProfitCenter, "PC1"}, `"profit_center_id":"` + profit.String()},
		"to an asset":        {[]string{ui.FieldAssetRetKind, "asset", ui.FieldAssetRetReceiver, "8"}, `"to_asset_id":"` + x.receiver.String()},
	} {
		r := b.do(http.MethodPost, ui.NewTransferPath, assetRetSent(token, x.press, tc.fields...))
		if r.status != http.StatusSeeOther || !strings.Contains(sent.body, tc.want) {
			t.Errorf("%s: got %d sending %s, want 303 and %s", name, r.status, sent.body, tc.want)
		}
	}
	for name, fields := range map[string][]string{
		"a cost center that is no entry":   {ui.FieldAssetRetKind, "center", ui.FieldAssetRetCostCenter, "2000"},
		"a profit center that is no entry": {ui.FieldAssetRetKind, "center", ui.FieldAssetRetProfitCenter, "PC2"},
		"a receiver that is no entry":      {ui.FieldAssetRetKind, "asset", ui.FieldAssetRetReceiver, "99"},
	} {
		lasRefused(t, name, b, ui.NewTransferPath, assetRetSent(token, x.press, fields...), &sent)
	}
}

// TestFixedAssetPagesPick: the assets' list searches the chosen
// company's assets for its number; a new asset's form searches the
// company's cost centers and profit centers; an asset's change chooses
// the year and the regular period its new terms apply from, and its
// schedule and movements their year, from the asset's company's. A
// person who holds the lookup's permissions and may not read the
// centers sends the center picked by the id the list holds, and a code
// that is no entry is refused.
func TestFixedAssetPagesPick(t *testing.T) {
	t.Parallel()
	id, company, center, profit, ledger := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := fixedAssetPageStub(id, company, uuid.New(), ledger, "active")
	st.routes["GET /v1/me"] = answer(200, meJSON(picking(permReadAssets, permReadCompanies, permFixedAssetChange, permPostAssets, permReadEntries)...))
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`)
	st.routes["GET /v1/asset-classes"] = answer(200, fixedAssetClassesJSON)
	st.routes["GET /v1/assets"] = answer(200, `{"items":[]}`)
	var sent string
	st.routes["POST /v1/assets"] = fixedAssetBody(&sent, answer(201, fixedAssetJSON(uuid.New(), company, center, ledger, "planned")))
	_, b, token := stubStack(t, st)
	asked := st.offer(t, map[string]uuid.UUID{"cost_center CC-100": center, "profit_center PC1": profit})
	co, years, periods := company.String(), "fiscal_year|"+company.String(), "fiscal_period|"+company.String()

	lasPage(t, "the assets", b, asked, ui.FixedAssetsPath+"?legal_entity_id="+co, nil, map[string][]string{
		"fixedasset-number": {`data-erp-pick="search"`, `hx-get="/lookups/fixed-asset"`, `hx-include="#fixedasset-company"`}})
	lasPage(t, "a new asset", b, asked, ui.NewFixedAssetPath, nil, map[string][]string{
		"fixedasset-new-center": {`data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#fixedasset-new-company"`},
		"fixedasset-new-profit": {`data-erp-pick="search"`, `hx-get="/lookups/profit-center"`}}, "A cost center of the company; its depreciation is posted on it.")
	lasPage(t, "a change", b, asked, fixedAssetPath(id)+"/edit", []string{periods, years}, map[string][]string{
		"fixedasset-from-year-1": {`<select`, `data-erp-pick="list"`}, "fixedasset-from-period-2": {`<select`, `data-erp-pick="list"`}},
		`<option value="2026">2026 2026-01-01/2026-12-31</option>`, `<option value="12">12</option>`)
	if body := b.get(fixedAssetPath(id) + "/edit").body; strings.Contains(body, `<option value="13">`) {
		t.Error("a change: got the special period offered, want the regular periods alone")
	}
	lasPage(t, "the schedule", b, asked, fixedAssetPath(id)+"?view=schedule&fiscal_year=2026", []string{years}, map[string][]string{
		"fixedasset-year": {`<select`, `data-erp-pick="list"`}}, `<option selected value="2026">`)
	lasPage(t, "the movements", b, asked, fixedAssetPath(id)+"?view=movements", []string{years}, map[string][]string{
		"fixedasset-year": {`<select`, `data-erp-pick="list"`}}, `<option selected value="">All</option>`)

	form := func(centerCode, profitCode string) url.Values {
		return url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {co}, "class_code": {"MACHINES"},
			"description": {"Press"}, "cost_center": {centerCode}, "profit_center": {profitCode}}
	}
	status(t, "the cost center picked", b.do(http.MethodPost, ui.NewFixedAssetPath, form("cc-100", "")), http.StatusSeeOther)
	holds(t, "the cost center picked", sent, `"cost_center_id":"`+center.String()+`"`)
	status(t, "the profit center picked", b.do(http.MethodPost, ui.NewFixedAssetPath, form("", "PC1")), http.StatusSeeOther)
	holds(t, "the profit center picked", sent, `"profit_center_id":"`+profit.String()+`"`)
	sent = ""
	for name, v := range map[string]url.Values{"a cost center that is no entry": form("CC-9", ""), "a profit center that is no entry": form("", "PC-9")} {
		r := b.do(http.MethodPost, ui.NewFixedAssetPath, v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), notListed)
	}
	if sent != "" {
		t.Errorf("what is no entry: got %s sent, want nothing", sent)
	}
}

// TestLeasePagesPick: the contracts' list searches the suppliers for its
// lessor and finds the one picked; a contract's form searches the
// company's suppliers and cost centers (a correction's the contract's
// company's), and a run's form chooses its year and its regular period
// from the company's. A person who holds the lookup's permissions and
// may read neither the partners nor the cost centers sends the lessor
// and the center picked by the ids the lists hold; a correction that
// leaves both as the contract holds them sends the contract's own, read
// from no list; what is no entry is refused and nothing is sent.
func TestLeasePagesPick(t *testing.T) {
	t.Parallel()
	x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
	lessor, center := uuid.New(), uuid.New()
	var sent sentCall
	contract := leaseContractJSON(t, x, "draft", 30)
	st := &stubbed{routes: leaseRoutes(t, x, picking(permLeaseRead, permLeaseWrite, permLeaseRunPost, permReadCompanies, permReadAccounts), map[string]http.HandlerFunc{
		"POST /v1/lease-contracts": receive(&sent, 201, contract), "PATCH /v1/lease-contracts/": receive(&sent, 200, contract)})}
	_, b, token := stubStack(t, st)
	asked := st.offer(t, map[string]uuid.UUID{"supplier BP100": lessor, "cost_center CC-100": center})
	co, lease := x.company.String(), ui.LeasePath(x.contract.String())

	lasPage(t, "the contracts of a lessor", b, asked, ui.LeasesPath+"?status=all&legal_entity_id="+co+"&lessor=bp100", []string{"supplier|" + co},
		map[string][]string{"lease-lessor": {`data-erp-pick="search"`, `hx-get="/lookups/supplier"`, `hx-include="#lease-company"`}}, "LC000001")
	if got := st.asked("lessor_id").Get("lessor_id"); got != lessor.String() {
		t.Errorf("the contracts of a lessor: got the lessor %q asked for, want the one picked", got)
	}
	none := b.get(ui.LeasesPath + "?lessor=BP999")
	status(t, "a lessor that is no entry", none, http.StatusOK)
	holds(t, "a lessor that is no entry", none.page(t).mainText(), notListed)
	lasPage(t, "a new contract", b, asked, ui.NewLeasePath, nil, map[string][]string{
		"lease-lessor": {`data-erp-pick="search"`, `hx-get="/lookups/supplier"`, `hx-include="#lease-company"`},
		"lease-center": {`data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#lease-company"`}}, "A supplier of the company.")
	lasPage(t, "a correction", b, asked, lease+"/edit", nil, map[string][]string{
		"lease-lessor": {`hx-get="/lookups/supplier?legal_entity_id=` + co + `"`}, "lease-center": {`hx-get="/lookups/cost-center?legal_entity_id=` + co + `"`}})
	lasPage(t, "a run", b, asked, ui.NewLeaseRunPath+"?legal_entity_id="+co, []string{"fiscal_period|" + co, "fiscal_year|" + co}, map[string][]string{
		"lease-run-year":   {`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#lease-run-company"`},
		"lease-run-period": {`<select`, `data-erp-pick="list"`}}, `<option value="12">12</option>`)

	terms := func(lessorNo, centerCode string, more ...string) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {co}, "lessor": {lessorNo},
			"commencement_date": {"2026-01-01"}, "term_months": {"30"}, "payment_amount": {"1000.00"}, "payment_frequency": {"monthly"},
			"payment_timing": {"advance"}, "annual_discount_rate_percent": {"4.5"}, "cost_center": {centerCode}}
		for i := 0; i+1 < len(more); i += 2 {
			v.Set(more[i], more[i+1])
		}
		return v
	}
	asked()
	status(t, "a contract of what was picked", b.do(http.MethodPost, ui.NewLeasePath, terms("bp100", "cc-100")), http.StatusSeeOther)
	holds(t, "a contract of what was picked", sent.body, `"lessor_id":"`+lessor.String()+`"`, `"cost_center_id":"`+center.String()+`"`)
	if got := asked(); !slices.Equal(got, []string{"cost_center|" + co, "supplier|" + co}) {
		t.Errorf("a contract of what was picked: got the lists %q read, want the company's suppliers and cost centers", got)
	}
	status(t, "a correction that keeps both", b.do(http.MethodPost, lease+"/edit", terms("BP1", "CC-1", "if_match", `"2"`)), http.StatusSeeOther)
	holds(t, "a correction that keeps both", sent.body, `"lessor_id":"`+x.lessor.String()+`"`, `"cost_center_id":"`+x.center.String()+`"`)
	if got := asked(); len(got) != 0 {
		t.Errorf("a correction that keeps both: got the lists %q read, want none", got)
	}
	status(t, "a correction to what was picked", b.do(http.MethodPost, lease+"/edit", terms("BP100", "CC-100", "if_match", `"2"`)), http.StatusSeeOther)
	holds(t, "a correction to what was picked", sent.body, `"lessor_id":"`+lessor.String()+`"`, `"cost_center_id":"`+center.String()+`"`)
	lasRefused(t, "a lessor that is no entry", b, ui.NewLeasePath, terms("BP999", "CC-100"), &sent)
	lasRefused(t, "a cost center that is no entry", b, ui.NewLeasePath, terms("BP100", "CC-1"), &sent)
}

// TestRunFormsPickTheirPeriod: the depreciation run's, the lease run's
// and the revenue recognition run's forms choose the fiscal year from
// the company's years and the period from its regular periods; with no
// company chosen among several they offer the years and the regular
// periods of the companies offered, each once; the runs' list, the
// history sheet and the order expenses choose their year too.
func TestRunFormsPickTheirPeriod(t *testing.T) {
	t.Parallel()
	years := []string{`<select`, `data-erp-pick="list"`}
	t.Run("depreciation", func(t *testing.T) {
		t.Parallel()
		x := newDeprRunStub()
		st := &stubbed{routes: deprRunRoutes(t, x, picking(deprRunPermissions...)...)}
		_, b, _ := stubStack(t, st)
		asked := st.offer(t, nil)
		co := x.company.String()
		lasPage(t, "the form", b, asked, ui.NewDepreciationRunPath+"?legal_entity_id="+co, []string{"fiscal_period|" + co, "fiscal_year|" + co}, map[string][]string{
			"deprrun-new-year":   {`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#deprrun-new-company"`},
			"deprrun-new-period": years}, `<option value="2">2</option>`, `<option value="12">12</option>`)
		if body := b.get(ui.NewDepreciationRunPath + "?legal_entity_id=" + co).body; strings.Contains(body, `<option value="13">`) {
			t.Error("the form: got the special period offered, want the regular periods alone")
		}
		lasPage(t, "the runs", b, asked, ui.DepreciationRunsPath, []string{"fiscal_year|" + co}, map[string][]string{"deprrun-year": years},
			`<option selected value="">All</option>`)
		lasPage(t, "the sheet", b, asked, ui.AssetHistorySheetPath+"?legal_entity_id="+co+"&class=VEH", []string{"asset_class|", "fiscal_year|" + co},
			map[string][]string{"deprrun-sheet-year": {`<select`, `hx-include="#deprrun-sheet-company"`}, "deprrun-sheet-class": {`<select`, `data-erp-pick="list"`}},
			`<option selected value="VEH">VEH Vehicles</option>`)
		lasPage(t, "the order expenses", b, asked, ui.AssetOrderExpensesPath+"?legal_entity_id="+co, []string{"fiscal_year|" + co}, map[string][]string{
			"deprrun-exp-year": {`<select`, `hx-include="#deprrun-exp-company"`}})
	})
	t.Run("leases, no company chosen", func(t *testing.T) {
		t.Parallel()
		x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
		st := &stubbed{routes: leaseRoutes(t, x, picking(leaseAll...), nil)}
		_, b, _ := stubStack(t, st)
		asked := st.offer(t, nil)
		asked()
		r := b.get(ui.NewLeaseRunPath)
		status(t, "the form", r, http.StatusOK)
		if got := asked(); len(got) != 4 || !strings.HasPrefix(got[0], "fiscal_period|") || !strings.HasPrefix(got[3], "fiscal_year|") {
			t.Errorf("the form: got the lists %q read, want both companies' years and periods", got)
		}
		wantPicks(t, "the form", r.body, map[string][]string{"lease-run-year": years, "lease-run-period": years})
		at := strings.Index(r.body, ` id="lease-run-period"`)
		if got := r.body[at : at+strings.Index(r.body[at:], "</select>")]; !strings.Contains(got,
			`<option value="1">1</option><option value="2">2</option><option value="12">12</option>`) || strings.Contains(got, `value="13"`) {
			t.Errorf("the form: got the periods %s, want the regular ones of both companies, each once, by number", got)
		}
		if !strings.Contains(r.body, `<option value="2026">2026</option>`) {
			t.Error("the form: got no year of both companies by its number alone")
		}
	})
	t.Run("revenue", func(t *testing.T) {
		t.Parallel()
		x := newRevRecStub()
		st := revRecStubbed(t, x, picking(revRecPermissions...)...)
		_, b, _ := stubStack(t, st)
		asked := st.offer(t, nil)
		co := x.company.String()
		lasPage(t, "the form", b, asked, ui.NewRevenueRunPath+"?legal_entity_id="+co, []string{"fiscal_period|" + co, "fiscal_year|" + co}, map[string][]string{
			"revrec-run-year":   {`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#revrec-run-company"`},
			"revrec-run-period": years}, `<option selected value="2026">`)
	})
}

// TestRunFormsThatLeaveThePeriodTyped: a run's form with no company
// chosen types its period, as before, when the person may not read the
// lists (the field says so), when a company's periods cannot be read,
// and among more companies than the lists are read for (nothing is
// read).
func TestRunFormsThatLeaveThePeriodTyped(t *testing.T) {
	t.Parallel()
	x := leaseStub{company: uuid.New(), contract: uuid.New(), lessor: uuid.New(), center: uuid.New(), run: uuid.New(), ledger: uuid.New(), by: uuid.New()}
	many := make([]string, maxYearCompanies+1)
	for i := range many {
		many[i] = companyJSON(uuid.New(), "30"+string(rune('0'+i))+"0", "Acme", "DE", "EUR")
	}
	for name, tc := range map[string]struct {
		perms  []string
		over   map[string]http.HandlerFunc
		down   bool
		unread bool
		read   int
	}{
		"a person who may not read the lists": {perms: leaseAll, unread: true},
		"a company's periods not read":        {perms: picking(leaseAll...), down: true, unread: true, read: 3},
		"too many companies": {perms: picking(leaseAll...), over: map[string]http.HandlerFunc{
			"GET /v1/legal-entities": answer(200, `{"items":[`+strings.Join(many, ",")+`]}`)}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := &stubbed{routes: leaseRoutes(t, x, tc.perms, tc.over)}
			_, b, _ := stubStack(t, st)
			asked := st.offer(t, nil)
			if tc.down {
				lists := st.routes["GET /v1/lookups/"]
				st.fixedAssetSet("GET /v1/lookups/", func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/fiscal_period") {
						asked() // the lists read before the one that fails are not this case's
						answer(500, problemJSON(500, "platform.internal"))(w, r)
						return
					}
					lists(w, r)
				})
			}
			r := b.get(ui.NewLeaseRunPath)
			status(t, name, r, http.StatusOK)
			tag := controlOf(t, r.body, "lease-run-period")
			if !strings.HasPrefix(tag, "<input") {
				t.Errorf("got %s, want the period typed", tag)
			}
			if said := strings.Contains(r.body, `id="lease-run-period-unread"`); said != tc.unread {
				t.Errorf("got the words of a list not read %v, want %v", said, tc.unread)
			}
			if !tc.down && len(asked()) != 0 {
				t.Error("got lists read, want none")
			}
		})
	}
}

// TestAnalyticsPagesPick: a new watcher's form chooses its plan category
// from the tenant's and its currency from the currencies, and sets the
// watcher with what was chosen; a tenant without a plan category types
// it. The explorer chooses its year from the years of the company the
// query names by its code, or of every company offered.
func TestAnalyticsPagesPick(t *testing.T) {
	t.Parallel()
	t.Run("a watcher", func(t *testing.T) {
		t.Parallel()
		ms, b := newMetricStub(t)
		ms.perms.Store(picking(metricPerms...))
		asked := ms.st.offer(t, nil)
		const path = "/metric-watchers/new"
		lasPage(t, "the form", b, asked, path, []string{"currency|", "plan_category|"}, map[string][]string{
			"metric-plan": {`<select`, `data-erp-pick="list"`}, "metric-currency": {`<select`, `data-erp-pick="list"`}},
			`<option value="PLAN">PLAN Annual plan</option>`, "Only for a metric read from a plan.", `<option value="CAD">CAD Canadian Dollar</option>`)
		v := metricFormValues()
		v.Set("currency", "CAD")
		v.Set("plan_category", "PLAN")
		status(t, "set", costPlanPost(b, path, path, v), http.StatusSeeOther)
		if body, _ := ms.sent("createMetricWatcher"); !strings.Contains(body, `"plan_category":"PLAN"`) || !strings.Contains(body, `"currency":"CAD"`) {
			t.Errorf("set: got %s, want the plan category and the currency chosen", body)
		}
		none := ms.st.routes["GET /v1/lookups/"]
		ms.st.fixedAssetSet("GET /v1/lookups/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/plan_category") {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			none(w, r)
		})
		if tag := controlOf(t, b.get(path).body, "metric-plan"); !strings.HasPrefix(tag, "<input") {
			t.Errorf("a tenant without a plan category: got %s, want the field typed", tag)
		}
	})
	t.Run("the explorer", func(t *testing.T) {
		t.Parallel()
		es, _, b := newExploreStub(t, lookupPermissions...)
		asked := es.st.offer(t, nil)
		co := es.company.String()
		year := map[string][]string{"explore-year": {`<select`, `data-erp-pick="list"`}}
		lasPage(t, "every company", b, asked, ui.ExplorePath, []string{"fiscal_year|" + co}, year, `<option selected value="">Every year</option>`,
			`<option value="2026">2026</option>`)
		lasPage(t, "a company", b, asked, ui.ExplorePath+"?metric=spend&company=3000&fiscal_year=2026", []string{"fiscal_year|" + co}, year,
			`<option selected value="2026">2026 2026-01-01/2026-12-31</option>`)
		lasPage(t, "a company that is none", b, asked, ui.ExplorePath+"?company=9999", nil, map[string][]string{"explore-year": {`<input`}})
	})
}
