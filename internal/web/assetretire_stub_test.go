package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// assetRetPermissions are those of an accountant who reads and posts
// assets and reads entries, centers and companies.
var assetRetPermissions = []string{permReadAssets, permPostAssets, permReadEntries, permReadCenters, permReadCompanies}

// assetRetStub are the ids the stubbed tenant's company, assets,
// documents and centers have; perms are the person's, changed between
// cases.
type assetRetStub struct {
	company, press, bare, receiver, retirement, transfer, by, center, profit uuid.UUID
	perms                                                                    *atomic.Pointer[[]string]
}

func newAssetRetStub() assetRetStub {
	u := uuid.New
	x := assetRetStub{company: u(), press: u(), bare: u(), receiver: u(), retirement: u(), transfer: u(), by: u(), center: u(), profit: u(),
		perms: &atomic.Pointer[[]string]{}}
	x.may(assetRetPermissions...)
	return x
}

// may makes the person's permissions these.
func (x assetRetStub) may(perms ...string) { x.perms.Store(&perms) }

var assetRetAt = time.Date(2026, 7, 15, 9, 0, 0, 0, time.UTC)

func assetRetEUR(a string) gen.Money { return gen.Money{Amount: a, Currency: "EUR"} }
func assetRetUSD(a string) gen.Money { return gen.Money{Amount: a, Currency: "USD"} }

// assetRetAssetOfStub is an asset of company 2000: the press with its
// center and its values, or one with neither.
func assetRetAssetOfStub(x assetRetStub, id uuid.UUID, number string) gen.Asset {
	a := gen.Asset{ID: id, Version: 3, CreatedAt: assetRetAt, CreatedBy: x.by, UpdatedAt: assetRetAt, LegalEntityID: x.company, CompanyCode: "2000",
		AssetNumber: number, ClassCode: "MACHINES", ClassName: "Machinery", Description: "Hydraulic press", Status: "active", Terms: []gen.AssetTerms{},
		Values: []gen.AssetLedgerValues{}}
	if id == x.press {
		a.CostCenterID, a.CostCenterCode, a.ProfitCenterCode = gen.NewOptUUID(x.center), gen.NewOptString("1000"), gen.NewOptString("PC1")
		a.Values = []gen.AssetLedgerValues{{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading ledger", Cost: assetRetEUR("1200.00"),
			CostGc: assetRetUSD("1300.00"), Accumulated: assetRetEUR("50.00"), AccumulatedGc: assetRetUSD("54.00"), NetBookValue: assetRetEUR("1150.00"),
			NetBookValueGc: assetRetUSD("1246.00")}}
	}
	return a
}

// assetRetEntriesOf are a document's entries, reversed when reversed.
func assetRetEntriesOf(reversed bool, part string) []gen.AssetDocumentEntry {
	e := gen.AssetDocumentEntry{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading ledger", FiscalYear: 2026, JournalEntryID: uuid.New(),
		DocumentNumber: "100000042"}
	if part != "" {
		e.Part = gen.NewOptString(part)
	}
	if reversed {
		e.ReversalJournalEntryID, e.ReversalDocumentNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("100000043")
	}
	return []gen.AssetDocumentEntry{e}
}

// assetRetRetirementOfStub is half the press sold, in the status.
func assetRetRetirementOfStub(x assetRetStub, kind, status string) gen.AssetRetirement {
	q := gen.AssetRetirement{ID: x.retirement, Version: 1, CreatedAt: assetRetAt, CreatedBy: x.by, UpdatedAt: assetRetAt, LegalEntityID: x.company,
		CompanyCode: "2000", AssetID: x.press, AssetNumber: "7", AssetDescription: "Hydraulic press", Kind: kind, ValueDate: assetRetAt,
		PostingDate: assetRetAt, FiscalYear: 2026, Period: 7, SharePercent: gen.NewOptString("50"), Proceeds: assetRetEUR("700.00"),
		ProceedsGc: assetRetUSD("760.00"), Text: gen.NewOptString("Half sold"), Status: status,
		Ledgers: []gen.AssetRetirementLedger{{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading ledger", Share: "0.5",
			CatchUp: assetRetEUR("-10.00"), CatchUpGc: assetRetUSD("-11.00"), Cost: assetRetEUR("600.00"), CostGc: assetRetUSD("650.00"),
			Accumulated: assetRetEUR("35.00"), AccumulatedGc: assetRetUSD("38.00"), Residual: assetRetEUR("0.00"), NetBookValue: assetRetEUR("565.00"),
			NetBookValueGc: assetRetUSD("612.00"), Gain: assetRetEUR("135.00"), GainGc: assetRetUSD("148.00")}},
		Entries: assetRetEntriesOf(status == "reversed", "")}
	if status == "reversed" {
		q.Reversal = gen.NewOptAssetRetirementReversal(gen.AssetRetirementReversal{PostingDate: assetRetAt, Reason: "Buyer withdrew"})
	}
	return q
}

// assetRetTransferOfStub is the press moved to cost center 2000, or a
// quarter of it to asset 8, in the status.
func assetRetTransferOfStub(x assetRetStub, kind, status string) gen.AssetTransfer {
	m := gen.AssetTransfer{ID: x.transfer, Version: 1, CreatedAt: assetRetAt, CreatedBy: x.by, UpdatedAt: assetRetAt, LegalEntityID: x.company,
		CompanyCode: "2000", Kind: kind, AssetID: x.press, AssetNumber: "7", AssetDescription: "Hydraulic press", ValueDate: assetRetAt,
		PostingDate: assetRetAt, FiscalYear: 2026, Period: 7, Status: status,
		Ledgers: []gen.AssetTransferLedger{{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading ledger", CatchUp: assetRetEUR("-10.00"),
			CatchUpGc: assetRetUSD("-11.00"), CatchUpPostingDate: assetRetAt, Cost: assetRetEUR("1200.00"), CostGc: assetRetUSD("1300.00"),
			Accumulated: assetRetEUR("60.00"), AccumulatedGc: assetRetUSD("65.00"), Residual: assetRetEUR("0.00"), NetBookValue: assetRetEUR("1140.00"),
			NetBookValueGc: assetRetUSD("1235.00")}},
		Entries: assetRetEntriesOf(status == "reversed", "catch_up")}
	if kind == "asset" {
		m.ToAssetID, m.ToAssetNumber, m.ToAssetDescription = gen.NewOptUUID(x.receiver), gen.NewOptString("8"), gen.NewOptString("Tool set")
		m.ToClassCode, m.Full, m.ShareCost = gen.NewOptString("TOOLS"), gen.NewOptBool(false), gen.NewOptMoney(assetRetEUR("300.00"))
		m.Ledgers[0].Share = gen.NewOptString("0.25")
	} else {
		m.From = gen.NewOptAssetTransferCenters(gen.AssetTransferCenters{CostCenterID: gen.NewOptUUID(x.center), CostCenterCode: gen.NewOptString("1000"),
			CostCenterName: gen.NewOptString("Administration"), ProfitCenterID: gen.NewOptUUID(x.profit), ProfitCenterCode: gen.NewOptString("PC1"),
			ProfitCenterName: gen.NewOptString("PC 1")})
		m.To = gen.NewOptAssetTransferCenters(gen.AssetTransferCenters{CostCenterCode: gen.NewOptString("2000"), ProfitCenterCode: gen.NewOptString("PC2")})
		m.ProfitCenterChange = gen.NewOptBool(true)
	}
	if status == "reversed" {
		m.Reversal = gen.NewOptAssetTransferReversal(gen.AssetTransferReversal{PostingDate: assetRetAt, Reason: "Wrong center"})
	}
	return m
}

// assetRetStubbed is the stubbed API of the tenant: its company, its
// assets by id and by number (DOWN fails), its documents in two lists
// with a next page, each document posted, its centers by code.
func assetRetStubbed(t *testing.T, x assetRetStub) *stubbed {
	t.Helper()
	assets := map[string]gen.Asset{x.press.String(): assetRetAssetOfStub(x, x.press, "7"), x.bare.String(): assetRetAssetOfStub(x, x.bare, "9"),
		x.receiver.String(): assetRetAssetOfStub(x, x.receiver, "8")}
	byNumber := map[string]string{"7": x.press.String(), "8": x.receiver.String()}
	center := func(key, code, item string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query().Get(key); q == "" || q == code {
				answer(200, `{"items":[`+item+`]}`)(w, r)
				return
			}
			answer(200, `{"items":[]}`)(w, r)
		}
	}
	profit := fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","code":"PC2",
		"name":"PC 2","responsible":"x","status":"active","legal_entity_ids":[%q],"periods":[]}`, x.profit, x.by, x.company)
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(*x.perms.Load()...))(w, r) },
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(x.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, x.by)),
		"GET /v1/assets/": func(w http.ResponseWriter, r *http.Request) {
			a, ok := assets[strings.TrimPrefix(r.URL.Path, "/v1/assets/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answer(200, mrpBody(t, &a))(w, r)
		},
		"GET /v1/assets": func(w http.ResponseWriter, r *http.Request) {
			number := r.URL.Query().Get("asset_number")
			if number == "DOWN" {
				answer(503, problemJSON(503, "platform.unavailable"))(w, r)
				return
			}
			page := gen.AssetPage{Items: []gen.Asset{}}
			if id, ok := byNumber[number]; ok {
				page.Items = append(page.Items, assets[id])
			}
			answer(200, mrpBody(t, &page))(w, r)
		},
		"GET /v1/asset-retirements": answer(200, mrpBody(t, &gen.AssetRetirementPage{Items: []gen.AssetRetirement{
			assetRetRetirementOfStub(x, "sale", "posted"), assetRetRetirementOfStub(x, "donation", "archived")}, NextPageToken: gen.NewOptString("n2")})),
		"GET /v1/asset-transfers": answer(200, mrpBody(t, &gen.AssetTransferPage{Items: []gen.AssetTransfer{
			assetRetTransferOfStub(x, "center", "posted"), assetRetTransferOfStub(x, "asset", "reversed")}})),
		"GET /v1/asset-retirements/": answer(200, mrpBody(t, assetRetPtr(assetRetRetirementOfStub(x, "sale", "posted")))),
		"GET /v1/asset-transfers/":   answer(200, mrpBody(t, assetRetPtr(assetRetTransferOfStub(x, "center", "posted")))),
		"GET /v1/cost-centers":       center("code", "2000", centerJSON(uuid.New(), x.company, "2000")),
		"GET /v1/profit-centers":     center("code", "PC2", profit),
	}}
}

// assetRetPtr is a pointer to the value.
func assetRetPtr[T any](v T) *T { return &v }

// assetRetSent is a form's fields with the token, the asset and a key.
func assetRetSent(token string, asset uuid.UUID, more ...string) url.Values {
	v := url.Values{"csrf_token": {token}, ui.FieldAsset: {asset.String()}, "idempotency_key": {uuid.NewString()}}
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// TestAssetRetListsStubbed: both lists from a stub, with their rows, a
// next page and the form offered (an asset's own when the list is an
// asset's); a reader is offered no form; an id in the address that is
// not one, the API's refusal and its failure are said in the table's
// place or as unavailable.
func TestAssetRetListsStubbed(t *testing.T) {
	// Not parallel: its cases change the stub's answers in turn.
	x := newAssetRetStub()
	st := assetRetStubbed(t, x)
	_, b, _ := stubStack(t, st)

	ret := b.get(ui.RetirementsFor(url.Values{ui.FieldAsset: {x.press.String()}}))
	status(t, "an asset's retirements", ret, http.StatusOK)
	holds(t, "an asset's retirements", ret.page(t).mainText(), "Hydraulic press", "Sale", "donation", "archived", "50 % of cost", "700.00")
	if !strings.Contains(ret.body, ui.NewRetirementFor(x.press.String())) || !strings.Contains(ret.body, "page=n2") {
		t.Error("an asset's retirements: got no asset's form or no next page")
	}
	tr := b.get(ui.TransfersPath + "?status=posted")
	status(t, "the transfers", tr, http.StatusOK)
	holds(t, "the transfers", tr.page(t).mainText(), "To other centers", "To another asset", "2000", "8", "300.00", "Reversed")
	if !strings.Contains(tr.body, `href="`+ui.NewTransferPath+`"`) {
		t.Error("the transfers: got no form offered")
	}

	x.may(permReadAssets)
	if r := b.get(ui.RetirementsPath); strings.Contains(r.body, ui.NewRetirementPath) {
		t.Error("a reader's retirements: got the form offered")
	}
	x.may(assetRetPermissions...)

	for name, tc := range map[string]struct {
		route, path, text string
		answer            int
		want              int
	}{
		"a company not one":   {"", ui.RetirementsPath + "?legal_entity_id=x", "", 0, http.StatusBadRequest},
		"an asset not one":    {"", ui.TransfersPath + "?asset=x", "", 0, http.StatusBadRequest},
		"retirements refused": {"GET /v1/asset-retirements", ui.RetirementsPath, "This list cannot be shown", 403, http.StatusForbidden},
		"transfers down":      {"GET /v1/asset-transfers", ui.TransfersPath, "", 503, http.StatusServiceUnavailable},
		"who am I":            {"GET /v1/me", ui.RetirementsPath, "", 503, http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.route != "" {
				was := st.routes[tc.route]
				st.routes[tc.route] = answer(tc.answer, problemJSON(tc.answer, "identity.permission_missing"))
				defer func() { st.routes[tc.route] = was }()
			}
			r := b.get(tc.path)
			status(t, name, r, tc.want)
			if tc.text != "" {
				holds(t, name, r.page(t).mainText(), tc.text)
			}
		})
	}
}

// TestAssetRetDocsStubbed: a retirement's and a transfer's pages from a
// stub, posted and reversed; their reversal sent at the page's ETag with
// the form's key, refused by the screen with the key kept and by the API
// with a fresh key; a reader is offered no reversal and no entry's link;
// a document refused, not found or unreadable, an id that is not one and
// a form without its key.
func TestAssetRetDocsStubbed(t *testing.T) {
	// Not parallel: its cases change the stub's answers in turn.
	x := newAssetRetStub()
	st := assetRetStubbed(t, x)
	_, b, token := stubStack(t, st)
	retP, moveP := ui.RetirementPath(x.retirement.String()), ui.TransferPath(x.transfer.String())

	doc := b.get(retP + "?done=posted")
	status(t, "the retirement", doc, http.StatusOK)
	holds(t, "the retirement", doc.page(t).mainText(), "It is posted", "Half sold", "135.00", "148.00", "Avery", "Period 7 of 2026")
	if !strings.Contains(doc.body, "assetret-reverse") || !strings.Contains(doc.body, "/journal/entries/") {
		t.Error("the retirement: got no reversal or no entry's link")
	}
	st.routes["GET /v1/asset-transfers/"] = answer(200, mrpBody(t, assetRetPtr(assetRetTransferOfStub(x, "asset", "reversed"))))
	moved := b.get(moveP)
	holds(t, "an asset transfer reversed", moved.page(t).mainText(), "Tool set", "TOOLS", "100000043", "Wrong center", "Depreciation catch-up")
	st.routes["GET /v1/asset-transfers/"] = answer(200, mrpBody(t, assetRetPtr(assetRetTransferOfStub(x, "center", "posted"))))
	holds(t, "a center transfer", b.get(moveP).page(t).mainText(), "Administration", "PC2", "Changed: the balances moved")

	x.may(permReadAssets)
	if r := b.get(moveP); strings.Contains(r.body, "assetret-reverse") || strings.Contains(r.body, "/journal/entries/") ||
		strings.Contains(r.body, "/profit-centers/") {
		t.Error("a reader: got the reversal or a link offered")
	}
	x.may(assetRetPermissions...)

	for _, k := range []struct {
		name, path, route string
	}{{"retirement", retP, "POST /v1/asset-retirements/"}, {"transfer", moveP, "POST /v1/asset-transfers/"}} {
		reverse := k.path + "/reverse"
		v := url.Values{"csrf_token": {token}, "if_match": {`"7"`}, "idempotency_key": {uuid.NewString()}, ui.FieldAssetRetPostingDate: {"2026-13-01"}}
		invalid := b.do(http.MethodPost, reverse, v)
		status(t, k.name+": invalid", invalid, http.StatusUnprocessableEntity)
		holds(t, k.name+": invalid", invalid.page(t).mainText(), "Enter the reason.", "Enter a date, such as 2026-12-31.")
		if f := formByID(t, invalid.page(t), "assetret-reverse"); field(f, "idempotency_key") != v.Get("idempotency_key") || field(f, "if_match") != `"7"` {
			t.Errorf("%s: invalid: got key %q at %q, want the form's kept", k.name, field(f, "idempotency_key"), field(f, "if_match"))
		}

		var sent sentCall
		v.Set(ui.FieldAssetRetReason, "Posted in error")
		v.Set(ui.FieldAssetRetPostingDate, "2026-07-20")
		body := mrpBody(t, assetRetPtr(assetRetRetirementOfStub(x, "sale", "reversed")))
		if k.name == "transfer" {
			body = mrpBody(t, assetRetPtr(assetRetTransferOfStub(x, "center", "reversed")))
		}
		st.routes[k.route] = receive(&sent, 200, body)
		if r := b.do(http.MethodPost, reverse, v); r.location() != k.path+"?done=reversed" {
			t.Errorf("%s reversed: got to %q, want its page saying so", k.name, r.location())
		}
		if sent.ifMatch != `"7"` || sent.key != v.Get("idempotency_key") || !strings.Contains(sent.body, `"posting_date":"2026-07-20"`) {
			t.Errorf("%s reversed: got %s at %s with key %s, want the form's", k.name, sent.body, sent.ifMatch, sent.key)
		}

		st.routes[k.route] = answer(409, problemJSON(409, "assets.later_movements"))
		refused := b.do(http.MethodPost, reverse, v)
		status(t, k.name+": refused", refused, http.StatusConflict)
		holds(t, k.name+": refused", refused.page(t).mainText(), "Nothing was reversed", "only its latest posting can be reversed", "Posted in error")
		if got := field(formByID(t, refused.page(t), "assetret-reverse"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
			t.Errorf("%s: refused: got key %q, want a fresh one", k.name, got)
		}
		st.routes[k.route] = answer(503, problemJSON(503, "platform.unavailable"))
		status(t, k.name+": down", b.do(http.MethodPost, reverse, v), http.StatusServiceUnavailable)
		status(t, k.name+": no key", b.do(http.MethodPost, reverse, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	}

	for name, tc := range map[string]struct {
		route, method, path string
		answer, want        int
	}{
		"retirement not found":  {"GET /v1/asset-retirements/", http.MethodGet, retP, 404, http.StatusNotFound},
		"retirement refused":    {"GET /v1/asset-retirements/", http.MethodGet, retP, 403, http.StatusForbidden},
		"transfer refused":      {"GET /v1/asset-transfers/", http.MethodGet, moveP, 403, http.StatusForbidden},
		"transfer down":         {"GET /v1/asset-transfers/", http.MethodGet, moveP, 503, http.StatusServiceUnavailable},
		"retirement id":         {"", http.MethodGet, "/asset-retirements/x", 0, http.StatusNotFound},
		"transfer reverse id":   {"", http.MethodPost, "/asset-transfers/x/reverse", 0, http.StatusNotFound},
		"page: who am I":        {"GET /v1/me", http.MethodGet, moveP, 503, http.StatusServiceUnavailable},
		"reversal: who am I":    {"GET /v1/me", http.MethodPost, retP + "/reverse", 503, http.StatusServiceUnavailable},
		"reversal: read again":  {"GET /v1/asset-retirements/", http.MethodPost, retP + "/reverse", 503, http.StatusServiceUnavailable},
		"reversal of no reason": {"", http.MethodPost, moveP + "/reverse", 0, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.route != "" {
				was := st.routes[tc.route]
				st.routes[tc.route] = answer(tc.answer, problemJSON(tc.answer, "identity.permission_missing"))
				defer func() { st.routes[tc.route] = was }()
			}
			if tc.method == http.MethodGet {
				status(t, name, b.get(tc.path), tc.want)
				return
			}
			status(t, name, b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()},
				ui.FieldAssetRetReason: {""}}), tc.want)
		})
	}
}

// TestAssetRetChooserStubbed: a form without its asset asks for the
// company and the number, and leads to the asset's form; what is missing
// or matches no asset is said on its field.
func TestAssetRetChooserStubbed(t *testing.T) {
	t.Parallel()
	x := newAssetRetStub()
	st := assetRetStubbed(t, x)
	_, b, _ := stubStack(t, st)
	ask := func(company, number string) string {
		return ui.NewRetirementPath + "?" + url.Values{ui.FieldCompany: {company}, ui.FieldAssetRetNumber: {number}}.Encode()
	}
	status(t, "the question", b.get(ui.NewTransferPath), http.StatusOK)
	if r := b.get(ask(x.company.String(), "7")); r.location() != ui.NewRetirementFor(x.press.String()) {
		t.Errorf("the press chosen: got to %q, want its form", r.location())
	}
	for name, tc := range map[string]struct{ company, number, text string }{
		"no company":        {"x", "7", "Choose the asset's company."},
		"no number":         {x.company.String(), " ", "Enter the asset's number."},
		"no such asset":     {x.company.String(), "99", "No asset of this company has this number."},
		"the lookup failed": {x.company.String(), "DOWN", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(ask(tc.company, tc.number))
			status(t, name, r, http.StatusUnprocessableEntity)
			if tc.text != "" {
				holds(t, name, r.page(t).mainText(), tc.text)
			}
		})
	}
}

// TestAssetRetFormsStubbed: the forms for an asset from a stub; what the
// screen refuses is said on its field with the form's key kept; what it
// sends when nothing is wrong, under the form's key; the API's refusal
// said above the form with a fresh key; a reader barred from both forms;
// an asset not found or not one; a form without its key or asset.
func TestAssetRetFormsStubbed(t *testing.T) {
	// Not parallel: its cases change the stub's answers in turn.
	x := newAssetRetStub()
	st := assetRetStubbed(t, x)
	_, b, token := stubStack(t, st)
	var sent sentCall
	st.routes["POST /v1/asset-retirements"] = receive(&sent, 201, mrpBody(t, assetRetPtr(assetRetRetirementOfStub(x, "sale", "posted"))))
	st.routes["POST /v1/asset-transfers"] = receive(&sent, 201, mrpBody(t, assetRetPtr(assetRetTransferOfStub(x, "center", "posted"))))

	form := b.get(ui.NewTransferFor(x.press.String()))
	status(t, "the transfer's form", form, http.StatusOK)
	holds(t, "the transfer's form", form.page(t).mainText(), "Hydraulic press", "1,150.00", "MACHINES")
	if !strings.Contains(form.body, `list="assetret-centers"`) || !strings.Contains(form.body, `value="center"`) {
		t.Error("the transfer's form: got no centers suggested or no kind")
	}
	status(t, "a form of an asset without values", b.get(ui.NewRetirementFor(x.bare.String())), http.StatusOK)

	long := strings.Repeat("x", 201)
	for name, tc := range map[string]struct {
		path   string
		fields []string
		want   int
		text   string
	}{
		"no kind":            {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, ""}, 422, "Choose a kind."},
		"scrapping proceeds": {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetProceeds, "5"}, 422, "A scrapping has no proceeds"},
		"sale no proceeds":   {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "sale"}, 422, "A sale needs its proceeds"},
		"proceeds not one":   {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "sale", ui.FieldAssetRetProceeds, "abc"}, 422, "Enter an amount, such as"},
		"proceeds negative":  {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "sale", ui.FieldAssetRetProceeds, "-5"}, 422, "Enter an amount above zero."},
		"share both": {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetPercent, "5", ui.FieldAssetRetCost, "5"}, 422,
			"not both"},
		"percent not one": {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetPercent, "150"}, 422, "Enter a percentage"},
		"percent of zero": {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetPercent, "0"}, 422, "Enter a percentage"},
		"cost zero":       {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetCost, "0"}, 422, "Enter an amount above zero."},
		"dates and text": {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetValueDate, "x", ui.FieldAssetRetPostingDate, "y",
			ui.FieldAssetRetText, long}, 422, "Enter a date, such as 2026-12-31."},
		"center with share": {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetPercent, "5"}, 422, "moves the whole asset"},
		"center not a code": {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetCostCenter, "no code!"}, 422, ""},
		"center unknown":    {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetProfitCenter, "PC9"}, 422, ""},
		"asset with center": {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "asset", ui.FieldAssetRetCostCenter, "2000"}, 422, "takes no center"},
		"no receiver":       {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "asset"}, 422, "Enter the receiving asset's number."},
		"receiver unknown":  {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "asset", ui.FieldAssetRetReceiver, "99"}, 422, "No asset of this company"},
		"transfer kind":     {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "other"}, 422, "Choose a kind."},
	} {
		t.Run(name, func(t *testing.T) {
			v := assetRetSent(token, x.press, tc.fields...)
			r := b.do(http.MethodPost, tc.path, v)
			status(t, name, r, tc.want)
			if tc.text != "" {
				holds(t, name, r.page(t).mainText(), tc.text)
			}
			if got := field(formByID(t, r.page(t), "assetret-form"), "idempotency_key"); got != v.Get("idempotency_key") {
				t.Errorf("%s: got key %q, want the form's kept", name, got)
			}
		})
	}

	for name, tc := range map[string]struct {
		path   string
		fields []string
		body   string
	}{
		"a sale": {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "sale", ui.FieldAssetRetProceeds, "700.00", ui.FieldAssetRetPercent, "50",
			ui.FieldAssetRetText, "Half sold", ui.FieldAssetRetPostingDate, "2026-07-15"}, `"percent":"50"`},
		"a scrapping":        {ui.NewRetirementPath, []string{ui.FieldAssetRetKind, "scrapping", ui.FieldAssetRetCost, "300"}, `"amount":"300"`},
		"to a cost center":   {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetCostCenter, "2000"}, `"cost_center_id"`},
		"to a profit center": {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "center", ui.FieldAssetRetProfitCenter, "pc2"}, `"profit_center_id"`},
		"to an asset": {ui.NewTransferPath, []string{ui.FieldAssetRetKind, "asset", ui.FieldAssetRetReceiver, "8", ui.FieldAssetRetPercent, "25"},
			`"to_asset_id":"` + x.receiver.String()},
	} {
		t.Run(name, func(t *testing.T) {
			v := assetRetSent(token, x.press, tc.fields...)
			r := b.do(http.MethodPost, tc.path, v)
			if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=posted") {
				t.Fatalf("%s: got %d to %q, want 303 to the document", name, r.status, r.location())
			}
			if sent.key != v.Get("idempotency_key") || !strings.Contains(sent.body, tc.body) {
				t.Errorf("%s: got %s under %s, want %s under the form's key", name, sent.body, sent.key, tc.body)
			}
		})
	}

	if r := b.do(http.MethodPost, ui.NewRetirementPath, assetRetSent(token, x.bare, ui.FieldAssetRetKind, "scrapping")); r.status != http.StatusSeeOther {
		t.Errorf("an asset without values scrapped: got %d, want 303", r.status)
	}
	st.routes["POST /v1/asset-transfers"] = answer(409, problemJSON(409, "assets.transfer_same_asset"))
	moved := b.do(http.MethodPost, ui.NewTransferPath, assetRetSent(token, x.press, ui.FieldAssetRetKind, "asset", ui.FieldAssetRetReceiver, "7"))
	status(t, "a transfer refused", moved, http.StatusConflict)
	holds(t, "a transfer refused", moved.page(t).mainText(), "An asset cannot be transferred to itself.")

	st.routes["POST /v1/asset-retirements"] = answer(422, problemJSON(422, "assets.share_exceeds"))
	v := assetRetSent(token, x.press, ui.FieldAssetRetKind, "scrapping")
	refused := b.do(http.MethodPost, ui.NewRetirementPath, v)
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	holds(t, "refused", refused.page(t).mainText(), "Nothing was posted", "The share is more than the asset's cost.")
	if got := field(formByID(t, refused.page(t), "assetret-form"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one", got)
	}
	st.routes["POST /v1/asset-retirements"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.do(http.MethodPost, ui.NewRetirementPath, v), http.StatusServiceUnavailable)

	assetRetFormsRefused(t, x, st, b, token)
}

// assetRetFormsRefused: a reader barred from both forms; an asset not
// found or not one; a form without its key or its asset; who am I
// unavailable.
func assetRetFormsRefused(t *testing.T, x assetRetStub, st *stubbed, b *browser, token string) {
	t.Helper()
	x.may(permReadAssets)
	for _, path := range []string{ui.NewRetirementFor(x.press.String()), ui.NewTransferPath} {
		r := b.get(path)
		status(t, "a reader at "+path, r, http.StatusForbidden)
		holds(t, "a reader at "+path, r.page(t).mainText(), "You may not post asset documents")
	}
	status(t, "a reader's retirement", b.do(http.MethodPost, ui.NewRetirementPath, assetRetSent(token, x.press)), http.StatusForbidden)
	x.may(assetRetPermissions...)

	for name, tc := range map[string]struct {
		route, method, path string
		v                   url.Values
		want                int
	}{
		"an asset not one":   {"", http.MethodGet, ui.NewRetirementPath + "?asset=x", nil, http.StatusNotFound},
		"an asset not found": {"", http.MethodGet, ui.NewTransferFor(uuid.NewString()), nil, http.StatusNotFound},
		"a form of no asset": {"", http.MethodPost, ui.NewTransferPath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}},
			http.StatusBadRequest},
		"a form without its key":   {"", http.MethodPost, ui.NewRetirementPath, url.Values{"csrf_token": {token}}, http.StatusBadRequest},
		"a form's asset not found": {"", http.MethodPost, ui.NewRetirementPath, assetRetSent(token, uuid.New()), http.StatusNotFound},
		"form: who am I":           {"GET /v1/me", http.MethodGet, ui.NewRetirementPath, nil, http.StatusServiceUnavailable},
		"send: who am I":           {"GET /v1/me", http.MethodPost, ui.NewRetirementPath, assetRetSent(token, x.press), http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.route != "" {
				was := st.routes[tc.route]
				st.routes[tc.route] = answer(503, problemJSON(503, "platform.unavailable"))
				defer func() { st.routes[tc.route] = was }()
			}
			if tc.method == http.MethodGet {
				status(t, name, b.get(tc.path), tc.want)
				return
			}
			status(t, name, b.do(tc.method, tc.path, tc.v), tc.want)
		})
	}
}
