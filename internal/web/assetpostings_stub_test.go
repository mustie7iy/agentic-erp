package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// assetPostPermissions are those of an asset accountant who reads assets,
// entries, accounts and companies and posts.
var assetPostPermissions = []string{permReadAssets, permPostAssets, permReadEntries, permReadAccounts, permReadCompanies}

// assetPostStubIDs are the ids the stubbed tenant's documents name.
type assetPostStubIDs struct {
	company, other, asset, acq, imp, entry, by uuid.UUID
}

func newAssetPostStubIDs() assetPostStubIDs {
	u := uuid.New
	return assetPostStubIDs{company: u(), other: u(), asset: u(), acq: u(), imp: u(), entry: u(), by: u()}
}

var assetPostAt = time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

// assetPostCAD is an amount in Canadian dollars as the API writes it.
func assetPostCAD(amount string) gen.Money { return gen.Money{Amount: amount, Currency: "CAD"} }

// assetPostAcqOf is an acquisition of the milling machine, from a
// supplier invoice's line when fromLine, else against share capital,
// in the status.
func assetPostAcqOf(x assetPostStubIDs, id uuid.UUID, status string, fromLine bool) gen.AssetAcquisition {
	a := gen.AssetAcquisition{ID: id, Version: 1, CreatedAt: assetPostAt, CreatedBy: x.by, UpdatedAt: assetPostAt, LegalEntityID: x.company,
		CompanyCode: "2000", AssetID: x.asset, AssetNumber: "100001", AssetDescription: "CNC milling machine", ValueDate: assetPostAt,
		PostingDate: assetPostAt, FiscalYear: 2026, Amount: assetPostCAD("7000.00"), AmountLc: assetPostCAD("7000.00"),
		AmountGc: gen.Money{Amount: "4800.00", Currency: "EUR"}, Status: status,
		Entries: []gen.AssetDocumentEntry{{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading", FiscalYear: 2026, JournalEntryID: uuid.New(),
			DocumentNumber: "AA-12"}}}
	if fromLine {
		a.Source = gen.NewOptAssetAcquisitionSource(gen.AssetAcquisitionSource{FiscalYear: 2026, EntryID: x.entry, LineNo: 2, DocumentNumber: "RE-1",
			SourceContext: "payables", SupplierInvoice: gen.NewOptAssetSupplierInvoiceRef(gen.AssetSupplierInvoiceRef{DocumentNumber: "RE-1",
				SupplierReference: "LATHE-2", SupplierID: uuid.New(), SupplierName: "Tyrell"})})
		a.Text = gen.NewOptString("Two machines")
	} else {
		a.OffsetAccount = gen.NewOptAssetOffsetAccount(gen.AssetOffsetAccount{ID: uuid.New(), Number: "300000", Name: "Share capital"})
	}
	if status == "reversed" {
		a.Entries[0].ReversalJournalEntryID, a.Entries[0].ReversalDocumentNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("AA-13")
		a.Reversal = gen.NewOptAssetAcquisitionReversal(gen.AssetAcquisitionReversal{PostingDate: assetPostAt, Reason: "Wrong machine"})
	}
	return a
}

// assetPostAssetJSON is the milling machine, active, valued in CAD.
func assetPostAssetJSON(t *testing.T, x assetPostStubIDs) string {
	t.Helper()
	return mrpBody(t, &gen.Asset{ID: x.asset, Version: 3, CreatedAt: assetPostAt, CreatedBy: x.by, UpdatedAt: assetPostAt, LegalEntityID: x.company,
		CompanyCode: "2000", AssetNumber: "100001", ClassCode: "MACHINES", ClassName: "Machinery", Description: "CNC milling machine", Status: "active",
		Terms: []gen.AssetTerms{}, Values: []gen.AssetLedgerValues{{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading", Cost: assetPostCAD("7000.00"),
			CostGc: assetPostCAD("7000.00"), Accumulated: assetPostCAD("0.00"), AccumulatedGc: assetPostCAD("0.00"), NetBookValue: assetPostCAD("7000.00"),
			NetBookValueGc: assetPostCAD("7000.00")}}})
}

// assetPostWithETag answers body with the version as its ETag.
func assetPostWithETag(body, version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", version)
		answer(200, body)(w, r)
	}
}

// assetPostClearingJSON is a page of the worklist: a supplier invoice's
// line with something left onto one asset, and a reversed manual line
// whose reversal offers the asset its amount, with a next page.
func assetPostClearingJSON(t *testing.T, x assetPostStubIDs) string {
	t.Helper()
	cad := assetPostCAD
	return mrpBody(t, &gen.AssetClearingItemPage{Items: []gen.AssetClearingItem{
		{FiscalYear: 2026, EntryID: x.entry, LineNo: 2, PostingDate: assetPostAt, DocumentNumber: "RE-1", SourceContext: "payables",
			SupplierInvoice: gen.NewOptAssetSupplierInvoiceRef(gen.AssetSupplierInvoiceRef{DocumentNumber: "RE-1", SupplierReference: "LATHE-2",
				SupplierID: uuid.New(), SupplierName: "Tyrell"}), AccountID: uuid.New(), AccountNumber: "169000", AccountName: "Asset clearing",
			Amount: cad("12000.00"), AmountLc: cad("12000.00"), AmountGc: cad("12000.00"), Used: cad("7000.00"), UsedLc: cad("7000.00"), UsedGc: cad("7000.00"),
			Remaining: cad("5000.00"), RemainingLc: cad("5000.00"), RemainingGc: cad("5000.00"),
			Acquisitions: []gen.AssetClearingAcquisition{{ID: x.acq, AssetID: x.asset, AssetNumber: "100001", Amount: cad("7000.00"), Status: "posted"}}},
		{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1, PostingDate: assetPostAt, DocumentNumber: "SA-9", SourceContext: "ledger", AccountID: uuid.New(),
			AccountNumber: "169000", AccountName: "Asset clearing", Amount: cad("100.00"), AmountLc: cad("100.00"), AmountGc: cad("100.00"),
			Used: cad("100.00"), UsedLc: cad("100.00"), UsedGc: cad("100.00"), Remaining: cad("0.00"), RemainingLc: cad("0.00"), RemainingGc: cad("0.00"),
			SourceReversed: true, Acquisitions: []gen.AssetClearingAcquisition{},
			Reversal: gen.NewOptAssetClearingReversal(gen.AssetClearingReversal{FiscalYear: 2026, EntryID: uuid.New(), LineNo: 1, PostingDate: assetPostAt,
				DocumentNumber: "SA-10", Acquisitions: []gen.AssetClearingAcquisition{},
				Offers: []gen.AssetClearingOffer{{AssetID: x.asset, AssetNumber: "100001", AssetDescription: "CNC milling machine",
					Amount: cad("-100.00")}}})}}, NextPageToken: gen.NewOptString("c2")})
}

// assetPostImpOf is a loss on the machine in the leading ledger.
func assetPostImpOf(x assetPostStubIDs, kind string) gen.AssetImpairment {
	return gen.AssetImpairment{ID: x.imp, LegalEntityID: x.company, CompanyCode: "2000", AssetID: x.asset, AssetNumber: "100001",
		AssetDescription: "CNC milling machine", LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading", Kind: kind, ValueDate: assetPostAt,
		PostingDate: assetPostAt, FiscalYear: 2026, Period: 11, Amount: assetPostCAD("1000.00"), AmountGc: assetPostCAD("1000.00"),
		CarryingAmount: assetPostCAD("4958.33"), CarryingAmountAfter: assetPostCAD("3958.33"), UnimpairedAmount: assetPostCAD("4958.33"),
		Text: gen.NewOptString("Damaged"), Entries: []gen.AssetDocumentEntry{{LedgerID: uuid.New(), LedgerCode: "0L", LedgerName: "Leading",
			FiscalYear: 2026, JournalEntryID: uuid.New(), DocumentNumber: "AA-20"}}, CreatedAt: assetPostAt, CreatedBy: x.by}
}

// assetPostStubbed is the API of the tenant: companies 2000 and 2100,
// the machine, acquisitions posted from a line and reversed against an
// account with a next page, the worklist, impairments, the ledgers and
// the accounts, and who posted.
func assetPostStubbed(t *testing.T, x assetPostStubIDs, permissions ...string) *stubbed {
	t.Helper()
	acqs := mrpBody(t, &gen.AssetAcquisitionPage{Items: []gen.AssetAcquisition{assetPostAcqOf(x, x.acq, "posted", true),
		assetPostAcqOf(x, uuid.New(), "reversed", false)}, NextPageToken: gen.NewOptString("q2")})
	imps := mrpBody(t, &gen.AssetImpairmentPage{Items: []gen.AssetImpairment{assetPostImpOf(x, "loss"), assetPostImpOf(x, "written_down")},
		NextPageToken: gen.NewOptString("i2")})
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+masterEntityJSON(x.company, "2000", "active")+`,`+
			masterEntityJSON(x.other, "2100", "active")+`]}`),
		"GET /v1/legal-entities/":      answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"America/Toronto"}`, x.company)),
		"GET /v1/assets/":              assetPostWithETag(assetPostAssetJSON(t, x), `"3"`),
		"GET /v1/assets":               answer(200, `{"items":[`+assetPostAssetJSON(t, x)+`]}`),
		"GET /v1/asset-acquisitions":   answer(200, acqs),
		"GET /v1/asset-acquisitions/":  assetPostWithETag(mrpBody(t, ptr(assetPostAcqOf(x, x.acq, "posted", true))), `"1"`),
		"GET /v1/asset-clearing-items": answer(200, assetPostClearingJSON(t, x)),
		"GET /v1/asset-impairments":    answer(200, imps),
		"GET /v1/asset-impairments/":   answer(200, mrpBody(t, ptr(assetPostImpOf(x, "loss")))),
		"GET /v1/ledgers":              answer(200, `{"items":[`+ledgerJSON(uuid.New(), "2L", false, x.company)+`,`+ledgerJSON(uuid.New(), "0L", true, x.company)+`]}`),
		"GET /v1/accounts":             answer(200, `{"items":[`+masterAccountJSON(uuid.New(), "300000", "equity", "active")+`]}`),
		"GET /v1/principal-names":      answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Carla","kind":"human"}]}`, x.by)),
	}}
}

// ptr is a pointer to v, as mrpBody marshals.
func ptr[T any](v T) *T { return &v }

// assetPostForm is a form's fields with the token, a key and the pairs.
func assetPostForm(token string, more ...string) url.Values {
	v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// TestAssetPostListsStubbed: the acquisitions' list with its statuses, a
// reversed one against an offset account, a next page and the way to the
// worklist; a date that is not one; the list refused; the impairments'
// list with a kind the workspace does not know; the worklist of the
// company named with an offer of a reversed line, of a company not
// chosen among two, a year that is not one, refused; the API down on
// each.
func TestAssetPostListsStubbed(t *testing.T) {
	t.Parallel()
	x := newAssetPostStubIDs()
	st := assetPostStubbed(t, x, assetPostPermissions...)
	_, b, _ := stubStack(t, st)

	acq := b.get(ui.AcquisitionsPath + "?status=posted")
	status(t, "the acquisitions", acq, http.StatusOK)
	holds(t, "the acquisitions", acq.page(t).mainText(), "100001", "RE-1", "300000", "Posted", "Reversed", "7,000.00 CAD")
	for _, want := range []string{"page=q2", `href="/asset-clearing-items"`, `href="/asset-impairments"`} {
		if !strings.Contains(acq.body, want) {
			t.Errorf("the acquisitions: got no %s", want)
		}
	}
	status(t, "a date that is not one", b.get(ui.AcquisitionsPath+"?from=2026-13-01"), http.StatusBadRequest)

	imps := b.get(ui.ImpairmentsPath + "?status=loss&legal_entity_id=" + x.company.String())
	status(t, "the impairments", imps, http.StatusOK)
	holds(t, "the impairments", imps.page(t).mainText(), "Impairment loss", "written_down", "4,958.33 CAD", "3,958.33 CAD")
	status(t, "an impairment's filter not valid", b.get(ui.ImpairmentsPath+"?asset=x"), http.StatusBadRequest)

	work := b.get(ui.ClearingItemsPath + "?legal_entity_id=" + x.company.String())
	status(t, "the worklist", work, http.StatusOK)
	holds(t, "the worklist", work.page(t).mainText(), "Tyrell LATHE-2", "5,000.00 CAD", "Manual entry", "Entry reversed", "Take off asset 100001, up to")
	for _, want := range []string{"source=" + x.entry.String() + "%3A2", "asset=" + x.asset.String(), "page=c2"} {
		if !strings.Contains(work.body, want) {
			t.Errorf("the worklist: got no %s", want)
		}
	}
	holds(t, "no company chosen", b.get(ui.ClearingItemsPath).page(t).mainText(), "Choose a company to see its clearing lines.")
	status(t, "a year that is not one", b.get(ui.ClearingItemsPath+"?fiscal_year=26&legal_entity_id="+x.company.String()), http.StatusBadRequest)
	status(t, "a company that is not one", b.get(ui.ClearingItemsPath+"?legal_entity_id=x"), http.StatusBadRequest)

	_, reader, _ := stubStack(t, assetPostStubbed(t, x, permReadAssets))
	ro := reader.get(ui.AcquisitionsPath)
	if strings.Contains(ro.body, "assetpost-acquire") {
		t.Error("a reader: got the way to acquire offered")
	}

	for path, route := range map[string]string{ui.AcquisitionsPath: "GET /v1/asset-acquisitions", ui.ImpairmentsPath: "GET /v1/asset-impairments",
		ui.ClearingItemsPath + "?legal_entity_id=" + x.company.String(): "GET /v1/asset-clearing-items"} {
		st.routes[route] = answer(403, problemJSON(403, "identity.permission_missing"))
		status(t, "refused at "+path, b.get(path), http.StatusForbidden)
		st.routes[route] = answer(500, problemJSON(500, "platform.internal"))
		status(t, "the API down at "+path, b.get(path), http.StatusServiceUnavailable)
	}
}

// TestAssetPostDocumentsStubbed: an acquisition's page from a line with
// its reversal offered; one reversed against an account, offered
// nothing; the reversal sent with the acquisition's version, done; its
// reason missing said with the key kept; refused said with a fresh key;
// an impairment's page; documents not found, refused, the API down.
func TestAssetPostDocumentsStubbed(t *testing.T) {
	t.Parallel()
	x := newAssetPostStubIDs()
	st := assetPostStubbed(t, x, assetPostPermissions...)
	_, b, token := stubStack(t, st)
	path := ui.AcquisitionPath(x.acq.String())

	doc := b.get(path + "?done=posted")
	status(t, "the acquisition", doc, http.StatusOK)
	holds(t, "the acquisition", doc.page(t).mainText(), "The acquisition is posted", "Tyrell", "LATHE-2", "4,800.00 EUR", "AA-12", "Carla", "Supplier invoice")
	rv := formByID(t, doc.page(t), "assetpost-reverse")
	if got := field(rv, "if_match"); got != `"1"` {
		t.Errorf("the reversal: got If-Match %q, want the acquisition's version", got)
	}

	var sent sentCall
	st.routes["POST /v1/asset-acquisitions/"] = receive(&sent, 200, mrpBody(t, ptr(assetPostAcqOf(x, x.acq, "reversed", true))))
	v := formValues(rv)
	v.Set(ui.FieldAssetPostReason, "Wrong machine")
	done := b.do(http.MethodPost, ui.AcquisitionReversePath(x.acq.String()), v)
	if done.status != http.StatusSeeOther || done.location() != path+"?done=reversed" {
		t.Fatalf("reversed: got %d to %q, want 303 to the acquisition", done.status, done.location())
	}
	if sent.body != `{"reason":"Wrong machine"}` || sent.ifMatch != `"1"` || sent.key != v.Get("idempotency_key") {
		t.Errorf("reverseAssetAcquisition: got %s at %s with key %s, want the reason at the page's version with the form's key", sent.body, sent.ifMatch, sent.key)
	}

	v = assetPostForm(token, "if_match", `"1"`, ui.FieldPostingDate, "soon")
	missing := b.do(http.MethodPost, ui.AcquisitionReversePath(x.acq.String()), v)
	status(t, "no reason", missing, http.StatusUnprocessableEntity)
	holds(t, "no reason", missing.page(t).mainText(), "Enter a date as YYYY-MM-DD.")
	if got := field(formByID(t, missing.page(t), "assetpost-reverse"), "idempotency_key"); got != v.Get("idempotency_key") {
		t.Errorf("no reason: got key %q, want the form's kept", got)
	}

	st.routes["POST /v1/asset-acquisitions/"] = answer(409, problemJSON(409, "assets.later_movements"))
	v = assetPostForm(token, "if_match", `"1"`, ui.FieldAssetPostReason, "Wrong machine")
	refused := b.do(http.MethodPost, ui.AcquisitionReversePath(x.acq.String()), v)
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The acquisition was not reversed", "A retirement or transfer posted on the asset since")
	if got := field(formByID(t, refused.page(t), "assetpost-reverse"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: got key %q, want a fresh one", got)
	}
	st.routes["POST /v1/asset-acquisitions/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API down at the reversal", b.do(http.MethodPost, ui.AcquisitionReversePath(x.acq.String()), v), http.StatusServiceUnavailable)
	status(t, "a reversal without a version", b.do(http.MethodPost, ui.AcquisitionReversePath(x.acq.String()), assetPostForm(token)),
		http.StatusBadRequest)

	imp := b.get(ui.ImpairmentPath(x.imp.String()) + "?done=impaired")
	status(t, "the impairment", imp, http.StatusOK)
	holds(t, "the impairment", imp.page(t).mainText(), "The impairment is posted.", "Impairment loss", "4,958.33 CAD", "3,958.33 CAD", "Damaged", "AA-20")

	reversed := assetPostStubbed(t, x, assetPostPermissions...)
	reversed.routes["GET /v1/asset-acquisitions/"] = answer(200, mrpBody(t, ptr(assetPostAcqOf(x, x.acq, "reversed", false))))
	_, rb, _ := stubStack(t, reversed)
	r := rb.get(path)
	holds(t, "reversed", r.page(t).mainText(), "300000 Share capital", "Wrong machine", "AA-13")
	if strings.Contains(r.body, "assetpost-reverse") {
		t.Error("reversed: got the reversal offered again")
	}

	gone, barred, down := uuid.NewString(), uuid.NewString(), uuid.NewString()
	st.routes["GET /v1/asset-acquisitions/"+gone] = answer(404, problemJSON(404, "request.not_found"))
	st.routes["GET /v1/asset-acquisitions/"+barred] = answer(403, problemJSON(403, "identity.permission_missing"))
	st.routes["GET /v1/asset-acquisitions/"+down] = answer(500, problemJSON(500, "platform.internal"))
	st.routes["GET /v1/asset-impairments/"+gone] = answer(404, problemJSON(404, "request.not_found"))
	for name, tc := range map[string]struct {
		path string
		want int
	}{
		"acquisition not an id": {ui.AcquisitionPath("x"), http.StatusNotFound},
		"acquisition not found": {ui.AcquisitionPath(gone), http.StatusNotFound},
		"acquisition refused":   {ui.AcquisitionPath(barred), http.StatusForbidden},
		"acquisition API down":  {ui.AcquisitionPath(down), http.StatusServiceUnavailable},
		"impairment not an id":  {ui.ImpairmentPath("x"), http.StatusNotFound},
		"impairment not found":  {ui.ImpairmentPath(gone), http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status(t, name, b.get(tc.path), tc.want)
		})
	}
	status(t, "the reversal of no document", b.do(http.MethodPost, ui.AcquisitionReversePath("x"), assetPostForm(token, "if_match", `"1"`)),
		http.StatusNotFound)
}

// TestAssetPostWhoamiStubbed: with the person's own read failing, every
// page and form answers the API's failure and posts nothing; an
// acquisition named by neither a line nor an account shows neither.
func TestAssetPostWhoamiStubbed(t *testing.T) {
	t.Parallel()
	x := newAssetPostStubIDs()
	st := assetPostStubbed(t, x, assetPostPermissions...)
	bare := assetPostAcqOf(x, x.acq, "posted", false)
	bare.OffsetAccount = gen.OptAssetOffsetAccount{}
	st.routes["GET /v1/asset-acquisitions/"] = assetPostWithETag(mrpBody(t, &bare), `"1"`)
	_, b, token := stubStack(t, st)
	holds(t, "neither", b.get(ui.AcquisitionPath(x.acq.String())).page(t).mainText(), "CNC milling machine")

	st.routes["GET /v1/me"] = answer(500, problemJSON(500, "platform.internal"))
	for _, path := range []string{ui.AcquisitionsPath, ui.ImpairmentsPath, ui.ClearingItemsPath, ui.AcquisitionPath(x.acq.String()),
		ui.ImpairmentPath(x.imp.String())} {
		status(t, "me down at "+path, b.get(path), http.StatusServiceUnavailable)
	}
	for _, path := range []string{ui.AcquisitionReversePath(x.acq.String()), ui.NewImpairmentFor(x.asset.String())} {
		status(t, "me down at "+path, b.do(http.MethodPost, path, assetPostForm(token, "if_match", `"1"`, ui.FieldAssetPostReason, "r")),
			http.StatusServiceUnavailable)
	}
}
