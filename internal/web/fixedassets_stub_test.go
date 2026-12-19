package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// fixedAssetSet replaces a stub's route between requests, under its lock
// (the stub serves on another goroutine).
func (st *stubbed) fixedAssetSet(route string, h http.HandlerFunc) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.routes[route] = h
}

// fixedAssetJSON is asset 1 of company 2000, a press of class MACHINES
// in the status at version 3, on cost center CC-100 (center its id),
// with terms and values in the leading ledger 0L (ledger its id) and
// local GAAP 2L, booked through period 1 of 2026 there and changed in
// estimate from period 6.
func fixedAssetJSON(id, company, center, ledger uuid.UUID, status string) string {
	eur := eurJSON
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"legal_entity_id":%q,"company_code":"2000","asset_number":"1","class_code":"MACHINES","class_name":"Machinery","description":"Press",
		"status":%q,"capitalised_on":"2026-01-10","cost_center_id":%q,"cost_center_code":"CC-100","cost_center_name":"Admin",
		"profit_center_id":%q,"profit_center_code":"PC-1","terms":[
		{"ledger_id":%q,"ledger_code":"0L","ledger_name":"Leading","method":"straight_line","useful_life_months":120,"residual_value":%s,
		"depreciation_start":"2026-01-01","estimate_changes":[]},
		{"ledger_id":%q,"ledger_code":"2L","ledger_name":"Local GAAP","method":"declining_balance","useful_life_months":60,"declining_factor":"2.5",
		"residual_value":%s,"booked_through_year":2026,"booked_through_period":1,"held_for_sale":{"fiscal_year":2026,"period":12,"from":"2026-12-01"},
		"estimate_changes":[{"fiscal_year":2026,"period":6,"effective_from":"2026-06-01","method":"declining_balance","useful_life_months":60,
		"declining_factor":"2.5","residual_value":%s,"before":{"method":"straight_line","useful_life_months":72,"residual_value":%s},
		"created_at":"2026-05-01T10:00:00Z","created_by":%q}]}],
		"values":[{"ledger_id":%q,"ledger_code":"0L","ledger_name":"Leading","cost":%s,"cost_gc":%s,"accumulated":%s,"accumulated_gc":%s,
		"net_book_value":%s,"net_book_value_gc":%s}]}`, id, uuid.New(), company, status, center, uuid.New(), ledger, eur("0.00"), uuid.New(),
		eur("100.00"), eur("100.00"), eur("0.00"), uuid.New(), ledger, eur("1200.00"), usdJSON("1300.00"), eur("-10.00"), usdJSON("-10.83"),
		eur("1190.00"), usdJSON("1289.17"))
}

// usdJSON is an amount in US dollars as the API writes it.
func usdJSON(amount string) string { return fmt.Sprintf(`{"amount":%q,"currency":"USD"}`, amount) }

// fixedAssetScheduleJSON is the asset's schedule in 0L for 2026: January
// planned and booked, 10.00 EUR.
func fixedAssetScheduleJSON(id, company, ledger uuid.UUID) string {
	ten := eurJSON("10.00")
	return fmt.Sprintf(`{"asset_id":%q,"asset_number":"1","description":"Press","legal_entity_id":%q,"company_code":"2000","ledger_id":%q,
		"ledger_code":"0L","ledger_name":"Leading","fiscal_year":2026,"currency":"EUR","method":"straight_line","useful_life_months":120,
		"residual_value":%s,"depreciation_start":"2026-01-01","estimate_changes":[],"periods":[{"fiscal_year":2026,"period":1,"start_date":"2026-01-01",
		"end_date":"2026-01-31","planned":%s,"booked":%s,"net_book_value":%s}],"totals":{"planned":%s,"booked":%s}}`, id, company, ledger,
		eurJSON("0.00"), ten, ten, eurJSON("1190.00"), ten, ten)
}

// fixedAssetMovesJSON is a page of the asset's movements: its
// acquisition in 0L (reversed), its reversal, and a depreciation of a
// run without an entry; a next page m2.
func fixedAssetMovesJSON(ledger, acquisition, entry uuid.UUID) string {
	move := func(seq int, kind, docKind string, doc uuid.UUID, extra string) string {
		return fmt.Sprintf(`{"id":%q,"seq":%d,"ledger_id":%q,"ledger_code":"0L","ledger_name":"Leading","kind":%q,"value_date":"2026-01-10",
			"posting_date":"2026-01-10","fiscal_year":2026,"fiscal_period":1,"cost":%s,"accumulated":%s,"cost_gc":%s,"accumulated_gc":%s,
			"residual":%s,"proceeds":%s,"document_kind":%q,"document_id":%q%s}`, uuid.New(), seq, ledger, kind, eurJSON("1200.00"), eurJSON("0.00"),
			usdJSON("1300.00"), usdJSON("0.00"), eurJSON("0.00"), eurJSON("0.00"), docKind, doc, extra)
	}
	return `{"items":[` + move(1, "acquisition", "acquisition", acquisition, fmt.Sprintf(`,"journal_entry_id":%q,"document_number":"AA-100001",
		"reversed_by_id":%q`, entry, uuid.New())) + `,` + move(2, "acquisition", "acquisition", acquisition, fmt.Sprintf(`,"journal_entry_id":%q,
		"reverses_id":%q`, uuid.New(), uuid.New())) + `,` + move(3, "depreciation", "depreciation_run", uuid.New(), "") + `,` +
		move(4, "revaluation", "revaluation", uuid.New(), "") + `],"next_page_token":"m2"}`
}

// fixedAssetAll are every permission the lane's pages look at.
var fixedAssetAll = []string{permReadAssets, permReadCompanies, permReadCenters, permFixedAssetChange, permPostAssets, permReadEntries}

// fixedAssetClassesJSON are the classes MACHINES and VEHICLES.
const fixedAssetClassesJSON = `{"items":[{"code":"MACHINES","name":"Machinery","terms":[],"companies":[]},
	{"code":"VEHICLES","name":"Vehicles","terms":[],"companies":[]}]}`

// TestFixedAssetsStubbed: the fixed assets' list from a stub: the active
// ones by default, of a company, a class and a cost center found by their
// filters and a number, with a next page, a status the workspace does
// not know and an asset without values; every asset's tab asks no
// status; the new asset offered to a person who may create one; the
// classes that could not be read leave their filter out; filters that
// are no ids; the list refused or unavailable.
func TestFixedAssetsStubbed(t *testing.T) {
	company, center, id, ledger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	other := strings.Replace(fixedAssetJSON(uuid.New(), uuid.New(), center, ledger, "sold"), `"values":[{`, `"values":[],"x":[{`, 1)
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(fixedAssetAll...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/cost-centers":   answer(200, `{"items":[`+centerJSON(center, company, "CC-100")+`]}`),
		"GET /v1/asset-classes":  answer(200, fixedAssetClassesJSON),
		"GET /v1/assets": answer(200, `{"items":[`+fixedAssetJSON(id, company, center, ledger, "active")+`,`+other+
			`],"next_page_token":"t2"}`),
	}
	st := &stubbed{routes: routes}
	_, b, _ := stubStack(t, st)
	q := url.Values{"legal_entity_id": {company.String()}, "cost_center_id": {center.String()}, "class_code": {" machines "}, "asset_number": {" 1 "}}
	r := b.get(ui.FixedAssetsFor(q) + "&page=t1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Fixed assets", "New asset", "1 Press Acme GmbH Machinery CC-100", "1,190.00 EUR", "Active", "sold",
		"MACHINES Machinery")
	asked := st.asked("status")
	for name, want := range map[string]string{"legal_entity_id": company.String(), "cost_center_id": center.String(), "class_code": "MACHINES",
		"asset_number": "1", "status": "active", "page_token": "t1", "page_size": "25"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listAssets %s: got %q, want %q", name, got, want)
		}
	}
	for _, href := range []string{fixedAssetPath(id), ui.NewFixedAssetPath, ui.FixedAssetsFor(with(q, "page", "t2"))} {
		if !linked(l, href) {
			t.Errorf("the list: got no link to %s", href)
		}
	}
	status(t, "every asset", b.get(ui.FixedAssetsFor(url.Values{"status": {ui.FixedAssetStatusAll}})), http.StatusOK)
	if got := st.asked("page_size"); got.Has("status") {
		t.Errorf("every asset: got status %q asked, want none", got.Get("status"))
	}
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for _, tc := range []struct {
		name, path, route string
		answer            http.HandlerFunc
		status            int
		says, not         string
	}{
		{"a company that is no id", "?legal_entity_id=x", "", nil, 400, "A filter in the address is not valid.", ""},
		{"a cost center that is no id", "?cost_center_id=x", "", nil, 400, "A filter in the address is not valid.", ""},
		{"the retired ones", "?status=retired", "", nil, 200, "Press", ""},
		{"the classes unread", "", "GET /v1/asset-classes", answer(500, problemJSON(500, "platform.internal")), 200, "Press", "Every class"},
		{"may only read", "", "GET /v1/me", answer(200, meJSON(permReadAssets)), 200, "Press", "New asset"},
		{"the list refused", "", "GET /v1/assets", refused, 403, "The fixed assets could not be shown", ""},
		{"the list unavailable", "", "GET /v1/assets", answer(503, problemJSON(503, "platform.unavailable")), 503, "", ""},
		{"who am I, unavailable", "", "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.route != "" {
				was := routes[tc.route]
				st.fixedAssetSet(tc.route, tc.answer)
				defer st.fixedAssetSet(tc.route, was)
			}
			r := b.get(ui.FixedAssetsPath + tc.path)
			status(t, tc.name, r, tc.status)
			if tc.says == "" {
				return
			}
			got := r.page(t).mainText()
			holds(t, tc.name, got, tc.says)
			if tc.not != "" && strings.Contains(got, tc.not) {
				t.Errorf("%s: got %q on the page, want it without", tc.name, tc.not)
			}
		})
	}
}

// fixedAssetPageStub is the API of a person with every permission, whose
// asset is in the status, with its schedule and its movements.
func fixedAssetPageStub(id, company, center, ledger uuid.UUID, status string) *stubbed {
	asset := "/v1/assets/" + id.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                     answer(200, meJSON(fixedAssetAll...)),
		"GET " + asset:                   tagged(`"3"`, fixedAssetJSON(id, company, center, ledger, status)),
		"GET " + asset + "/schedule":     answer(200, fixedAssetScheduleJSON(id, company, ledger)),
		"GET " + asset + "/movements":    answer(200, fixedAssetMovesJSON(ledger, uuid.New(), uuid.New())),
		"POST " + asset + ":" + "cancel": answer(200, fixedAssetJSON(id, company, center, ledger, "cancelled")),
	}}
}

// TestFixedAssetStubbed: an asset's page from a stub in its views: the
// overview of a planned asset for a person who may do everything (its
// change and its acquisition linked, its cancellation offered at the
// version read, its values, terms and changes in estimate), an active
// one (impairment, retirement and transfer linked), a cancelled one, one
// read by a person who may only read; its schedule of the ledger and
// year asked (the workspace's year by default) and its movements with
// their entries, documents and next page; a year or ledger that is none;
// each view refused in its place or unavailable; the asset refused, not
// found or unavailable.
func TestFixedAssetStubbed(t *testing.T) {
	id, company, center, ledger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	path, asset := fixedAssetPath(id), "/v1/assets/"+id.String()
	st := fixedAssetPageStub(id, company, center, ledger, "planned")
	_, b, _ := stubStack(t, st)
	page := func(what, address string, want int) page {
		t.Helper()
		r := b.get(address)
		status(t, what, r, want)
		return r.page(t)
	}
	p := page("planned", path+"?done=created", http.StatusOK)
	holds(t, "planned", p.mainText(), "The asset is created.", "Planned", "Press", "MACHINES Machinery", "CC-100", "PC-1", "1,200.00 EUR",
		"1,300.00 USD", "(10.00) EUR", "Straight line", "Declining balance", "2.5", "01/2026", "From the capitalisation date", "Period 6 of 2026",
		"Cancel the asset")
	if f := formTo(p, path+"/cancel"); f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
		t.Errorf("planned: the cancellation: got %v, want it at the version read with a key", f)
	}
	for _, href := range []string{path + "/edit", ui.NewAcquisitionForAsset(id.String()), ui.CostCenterPath(center.String()), path + "?view=schedule"} {
		if !linked(p, href) {
			t.Errorf("planned: got no link to %s", href)
		}
	}
	if linked(p, ui.NewRetirementFor(id.String())) {
		t.Error("planned: got a link to retire it, want none before it is active")
	}
	for _, tc := range []struct {
		status string
		perms  []string
		links  []string
		not    []string
	}{
		{"active", fixedAssetAll, []string{ui.NewImpairmentFor(id.String()), ui.NewRetirementFor(id.String()), ui.NewTransferFor(id.String())},
			[]string{path + "/cancel"}},
		{"cancelled", fixedAssetAll, nil, []string{path + "/edit", ui.NewAcquisitionPath}},
		{"planned", []string{permReadAssets}, nil, []string{path + "/edit", path + "/cancel", ui.NewAcquisitionPath, ui.CostCentersPath + "/"}},
	} {
		t.Run(tc.status+" "+strconv.Itoa(len(tc.perms)), func(t *testing.T) {
			st.fixedAssetSet("GET /v1/me", answer(200, meJSON(tc.perms...)))
			st.fixedAssetSet("GET "+asset, tagged(`"3"`, fixedAssetJSON(id, company, center, ledger, tc.status)))
			p := page(tc.status, path, http.StatusOK)
			for _, href := range tc.links {
				if !linked(p, href) {
					t.Errorf("%s: got no link to %s", tc.status, href)
				}
			}
			for _, href := range tc.not {
				if linked(p, href) || formTo(p, href) != nil {
					t.Errorf("%s: got %s offered, want it not", tc.status, href)
				}
			}
		})
	}
	st.fixedAssetSet("GET /v1/me", answer(200, meJSON(fixedAssetAll...)))

	sc := page("the schedule", path+"?view=schedule&ledger_id="+ledger.String()+"&fiscal_year=2026", http.StatusOK)
	holds(t, "the schedule", sc.mainText(), "0L Leading", "10.00 EUR", "1,190.00 EUR", "Total of the year")
	if got := st.asked("fiscal_year"); got.Get("fiscal_year") != "2026" || got.Get("ledger_id") != ledger.String() {
		t.Errorf("getAssetSchedule: got %v, want 0L's of 2026", got)
	}
	page("this year's schedule", path+"?view=schedule", http.StatusOK)
	if got := st.asked("fiscal_year"); got.Get("fiscal_year") != strconv.Itoa(time.Now().Year()) || got.Has("ledger_id") {
		t.Errorf("getAssetSchedule by default: got %v, want this year's in the leading ledger", got)
	}
	st.fixedAssetSet("GET /v1/legal-entities/"+company.String()+"/today", answer(200,
		fmt.Sprintf(`{"legal_entity_id":%q,"date":"2031-01-01","time_zone":"Asia/Dubai"}`, company)))
	page("the company's year's schedule", path+"?view=schedule", http.StatusOK)
	if got := st.asked("fiscal_year"); got.Get("fiscal_year") != "2031" {
		t.Errorf("getAssetSchedule by default: got %v, want the year of the company's date today, 2031", got)
	}
	mv := page("the movements", path+"?view=movements&ledger_id="+ledger.String()+"&kind=acquisition&fiscal_year=2026&movements_page=m1",
		http.StatusOK)
	holds(t, "the movements", mv.mainText(), "AA-100001", "Reversed", "Reversal", "Open the entry", "Depreciation", "revaluation")
	if got := st.asked("kind"); got.Get("kind") != "acquisition" || got.Get("fiscal_year") != "2026" || got.Get("page_token") != "m1" {
		t.Errorf("listAssetMovements: got %v, want the acquisitions of 2026 from page m1", got)
	}
	for _, href := range []string{ui.AcquisitionsPath + "/", ui.DepreciationRunsPath + "/", ui.EntriesPath + "/", path + "?fiscal_year=2026&kind=acquisition"} {
		if !linked(mv, href) {
			t.Errorf("the movements: got no link to %s", href)
		}
	}
	for _, tc := range []struct {
		name, address, route string
		answer               http.HandlerFunc
		status               int
		says                 string
	}{
		{"a year that is none", path + "?view=schedule&fiscal_year=x", "", nil, 200, "Enter a year from 1900 to 2999."},
		{"a ledger that is none", path + "?view=movements&ledger_id=x", "", nil, 200, "Choose one of the asset's ledgers."},
		{"a ledger that is none, scheduled", path + "?view=schedule&ledger_id=x", "", nil, 200, "Choose one of the asset's ledgers."},
		{"the schedule refused", path + "?view=schedule", "GET " + asset + "/schedule",
			answer(422, problemJSON(422, "assets.ledger_terms_missing")), 200, "no depreciation terms in this ledger"},
		{"the schedule unavailable", path + "?view=schedule", "GET " + asset + "/schedule", answer(503, problemJSON(503, "platform.unavailable")),
			503, ""},
		{"the movements refused", path + "?view=movements", "GET " + asset + "/movements",
			answer(403, problemJSON(403, "identity.permission_missing")), 200, "The movements could not be shown"},
		{"the movements unavailable", path + "?view=movements", "GET " + asset + "/movements", answer(503, problemJSON(503, "platform.unavailable")),
			503, ""},
		{"the asset refused", path, "GET " + asset, answer(403, problemJSON(403, "identity.permission_missing")), 403, "The asset could not be shown"},
		{"not found", path, "GET " + asset, answer(404, problemJSON(404, "request.not_found")), 404, ""},
		{"unavailable", path, "GET " + asset, answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		{"an asset that is no id", ui.FixedAssetPath("x"), "", nil, 404, ""},
		{"who am I, unavailable", path, "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.route != "" {
				was := st.routes[tc.route]
				st.fixedAssetSet(tc.route, tc.answer)
				defer st.fixedAssetSet(tc.route, was)
			}
			r := b.get(tc.address)
			status(t, tc.name, r, tc.status)
			if tc.says != "" {
				holds(t, tc.name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestFixedAssetCancelStubbed: the cancellation, sent at the version the
// page read with its key: done, the page that says so; refused, the page
// drawn again with the refusal in its words (an asset that is not
// planned); unavailable; a form that is not the page's; an asset that is
// no id.
func TestFixedAssetCancelStubbed(t *testing.T) {
	t.Parallel()
	id, company, center, ledger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	route := "POST /v1/assets/" + id.String() + ":cancel"
	st := fixedAssetPageStub(id, company, center, ledger, "planned")
	var sent string
	done := answer(200, fixedAssetJSON(id, company, center, ledger, "cancelled"))
	st.routes[route] = func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key")
		done(w, r)
	}
	_, b, token := stubStack(t, st)
	key, path := uuid.NewString(), fixedAssetPath(id)+"/cancel"
	send := func(more url.Values) response {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}}
		for k, vs := range more {
			v[k] = vs
		}
		return b.do(http.MethodPost, path, v)
	}
	r := send(nil)
	if want := fixedAssetPath(id) + "?done=cancelled"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("cancelled: got %d to %q, want %q", r.status, r.location(), want)
	}
	holds(t, "what was sent", sent, `"3"`, key)
	st.fixedAssetSet(route, answer(409, problemJSON(409, "assets.asset_not_planned")))
	r = send(nil)
	status(t, "not planned", r, http.StatusConflict)
	holds(t, "not planned", r.page(t).mainText(), "The asset was not cancelled", "Only a planned asset without movements can be cancelled", "Press")
	st.fixedAssetSet(route, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "unavailable", send(nil), http.StatusServiceUnavailable)
	status(t, "not the page's form", send(url.Values{"if_match": {""}}), http.StatusBadRequest)
	status(t, "an asset that is no id", b.do(http.MethodPost, ui.FixedAssetPath("x")+"/cancel", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	st.fixedAssetSet("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "who am I, unavailable", send(nil), http.StatusServiceUnavailable)
}
