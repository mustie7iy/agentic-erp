package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/session"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// pendingJSON is a pending partner change's request the requester asked
// for, one step, no decision.
func pendingJSON(id, requester uuid.UUID) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"object_type":"partner_change","object_id":%q,"title":"Stubbed change","requester_id":%q,"status":"pending","current_step":1,
		"steps":[{"step_no":1,"role_id":%q,"required":1,"approvals":0}],"decisions":[]}`, id, u(), u(), requester, u())
}

// textarea is the text of the form's text area, "" for none.
func textarea(form *html.Node) string {
	kept := ""
	walk(form, func(n *html.Node) {
		if n.Data == "textarea" && n.FirstChild != nil {
			kept = n.FirstChild.Data
		}
	})
	return kept
}

// TestDraftAcrossStepUp: a decision the API answers with a step-up
// challenge sends the person to sign in again with what they wrote kept
// in their browser; back on the request's page after the sign-in it is in
// its form, not sent, and said so, once. Each decision keeps its own
// field; a long text in several scripts survives whole; another person
// signing in on the browser, another request's page, a draft past its ten
// minutes or one tampered with show nothing.
func TestDraftAcrossStepUp(t *testing.T) {
	id, own, meID := uuid.New(), uuid.New(), uuid.New()
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	closing, closed := uuid.New(), &atomic.Bool{} // a request someone else decides while the person signs in again
	closingAnswer := func(w http.ResponseWriter, r *http.Request) {
		if closed.Load() {
			answer(200, requestJSON(closing))(w, r)
			return
		}
		answer(200, pendingJSON(closing, uuid.New()))(w, r)
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                    answer(200, meAs(meID, permReadApprovals, permDecide, permCancelRequests, "partner.change.approve")),
		"GET /v1/principal-names":                       answer(200, `{"items":[]}`),
		"GET /v1/approval-requests/":                    answer(200, pendingJSON(id, uuid.New())),
		"GET /v1/approval-requests/" + own.String():     answer(200, pendingJSON(own, meID)),
		"GET /v1/approval-requests/" + closing.String(): closingAnswer,
		"POST /v1/approval-requests/":                   challenge,
	}}
	s, b, token := stubStack(t, st)
	long := strings.Repeat("𝄞", 2000) // 2,000 characters of four bytes each: the most three cookies hold
	for _, tc := range []struct {
		verb, action, text string
	}{{ui.VerbApprove, "/approve", "Checked <b>twice</b>\nagainst the budget"}, {ui.VerbReject, "/reject", long}, {ui.VerbWithdraw, "/cancel", "Raised twice"}} {
		t.Run(tc.verb, func(t *testing.T) {
			id := id
			if tc.verb == ui.VerbWithdraw {
				id = own // the person's own request
			}
			form := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {tc.text}}
			r := b.do(http.MethodPost, requestPath(id)+tc.action, form)
			if r.status != http.StatusOK || !strings.Contains(r.next(t), "acr=urn%3Aerp%3Amfa") {
				t.Fatalf("step-up: got %d to %q", r.status, r.next(t))
			}
			b.signIn() // a new session, the same person
			p := b.get(requestPath(id)).page(t)
			holds(t, "back", p.mainText(), "Your decision was not sent")
			if got := textarea(p.form(requestPath(id) + tc.action)); got != tc.text {
				t.Errorf("kept: got %d characters %.40q, want the %d written", len([]rune(got)), got, len([]rune(tc.text)))
			}
			if again := b.get(requestPath(id)).page(t); strings.Contains(again.mainText(), "Your decision was not sent") {
				t.Error("kept twice")
			}
			token = field(b.get(requestPath(id)).page(t).form("/logout"), "csrf_token")
		})
	}
	// The request decided by someone else while the person signed in
	// again: the text is shown as it was written, not lost, with no form.
	form := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {"Duplicate <i>order</i>"}}
	if r := b.do(http.MethodPost, requestPath(closing)+"/reject", form); r.status != http.StatusOK {
		t.Fatalf("step-up: got %d", r.status)
	}
	closed.Store(true)
	b.signIn()
	gone := b.get(requestPath(closing)).page(t)
	holds(t, "closed meanwhile", gone.mainText(), "it no longer takes this decision", "Duplicate <i>order</i>")
	if strings.Contains(gone.mainText(), "What you wrote is kept below") || len(gone.all("form", "decide")) != 0 {
		t.Errorf("closed meanwhile: got %q, want no form and no promise of one", gone.mainText())
	}
	token = field(b.get(requestPath(id)).page(t).form("/logout"), "csrf_token")
	keep := func() {
		t.Helper()
		form := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {"Mine"}}
		if r := b.do(http.MethodPost, requestPath(id)+"/approve", form); r.status != http.StatusOK {
			t.Fatalf("step-up: got %d", r.status)
		}
	}
	notKept := func(what string, path string) {
		t.Helper()
		if p := b.get(path).page(t); strings.Contains(p.mainText(), "Your decision was not sent") {
			t.Errorf("%s: the draft shown", what)
		}
	}
	keep()
	notKept("another request's page", requestPath(uuid.New()))
	if b.cookie(draftCookie+"0") == "" {
		t.Error("another request's page deleted the draft")
	}
	s.clock.Advance(signInTTL)
	notKept("past ten minutes", requestPath(id))
	if b.cookie(draftCookie+"0") != "" {
		t.Error("a draft past its time is kept")
	}
	s.clock.Advance(-signInTTL)
	keep()
	b.setCookie(draftCookie+"0", "x"+b.cookie(draftCookie+"0"))
	notKept("tampered with", requestPath(id))
	keep()
	b.setCookie(draftCookie+"0", "!")
	notKept("not base64", requestPath(id))
	keep()
	other := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, 'other', true, 'active', $2, $2)`, s.ten.ID, other, s.is.URL, "human|"+other.String())
	s.is.SignIn(authntest.User{Tenant: s.ten.ID, Subject: "human|" + other.String()})
	b.signIn()
	notKept("another person", requestPath(id))
}

// TestObjectHiddenOrUnknown: a request's object the person may not read
// is not read, and the page says so; an object type the workspace does
// not summarise says that; a read the API cannot answer makes the page
// unavailable.
func TestObjectHiddenOrUnknown(t *testing.T) {
	id := uuid.New()
	for name, tc := range map[string]struct {
		me, object string
		read       http.HandlerFunc
		status     int
		want       string
	}{
		"hidden":      {meJSON(permReadApprovals), pendingJSON(id, uuid.New()), nil, http.StatusOK, "You may not read this object itself"},
		"unknown":     {meJSON(permReadApprovals), requestJSON(id), nil, http.StatusOK, "does not show this kind of object yet"},
		"unavailable": {meJSON(permReadApprovals, permReadSuppliers), pendingJSON(id, uuid.New()), answer(503, problemJSON(503, "platform.unavailable")), http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			st := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, tc.me), "GET /v1/principal-names": answer(200, `{"items":[]}`),
				"GET /v1/approval-requests/": answer(200, tc.object), "GET /v1/partner-changes/": tc.read}}
			_, b, _ := stubStack(t, st)
			r := b.get(requestPath(id))
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			// No summary, so no way to the object's page either.
			if strings.Contains(r.body, ui.SuppliersPath+"/") {
				t.Errorf("%s: the page links to a supplier's page, want none without the object read", name)
			}
		})
	}
}

// TestSummaries: every object's summary says what its type is about, its
// data as data; any answer that is no object has none.
func TestSummaries(t *testing.T) {
	srv, _ := testServer(t)
	ctx := i18n.With(context.Background(), srv.Catalog.Match("en"))
	day := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	eur := gen.Money{Amount: "12000.00", Currency: "EUR"}
	id, company := uuid.New(), uuid.New()
	for name, tc := range map[string]struct {
		res  any
		want []string
		link string
	}{
		"requisition": {&gen.GetRequisitionOKHeaders{Response: gen.Requisition{DocumentNumber: "PR-1", RequisitionDate: day, NeededBy: gen.NewOptDate(day),
			TotalAmount: eur, Items: make([]gen.RequisitionItem, 2), Status: "submitted"}}, []string{"Number PR-1", "Needed by 2026-10-22", "Total 12,000.00 EUR", "Items 2"}, ""},
		"partner change": {&gen.GetPartnerChangeOKHeaders{Response: gen.PartnerChange{Number: "PC-1", Kind: "update", PartnerID: id, Status: "pending", Reason: "<b>New</b>"}},
			[]string{"Kind of change update", "Reason given <b>New</b>"}, supplierPath(id)},
		"configuration": {&gen.GetChangeRequestOKHeaders{Response: gen.ChangeRequest{ID: id, Number: "CR-1", Title: "Tiers", Status: "pending_approval", Tier: 2}},
			[]string{"Title Tiers", "Approval tier 2"}, ui.ChangeRequestPath(id.String())},
		"invoice": {&gen.GetSupplierInvoiceOKHeaders{Response: gen.SupplierInvoice{ID: id, DocumentNumber: "5100", SupplierReference: "INV-9", InvoiceDate: day,
			GrossAmount: eur, Status: "on_hold", HoldReason: gen.NewOptString("Price")}}, []string{"Supplier's reference INV-9", "Held because Price"}, invoicePath(id)},
		"period": {&gen.FiscalPeriodHeaders{Response: gen.FiscalPeriod{ID: id, FiscalYear: 2026, Period: 9, StartDate: day, EndDate: day, Status: "locked"}},
			[]string{"Period 9 of 2026", "Locked"}, ui.PeriodsBase + "/" + id.String()},
		"entry": {&gen.GetParkedJournalEntryOKHeaders{Response: gen.ParkedJournalEntry{ID: id, DocumentType: "SA", PostingDate: day, Currency: "EUR",
			Reference: gen.NewOptString("REF-1"), HeaderText: gen.NewOptString("Accrual"), Lines: make([]gen.ParkedJournalLine, 2), Status: "pending_approval"}},
			[]string{"Document type SA", "Header text Accrual", "Lines 2"}, parkedPath(id)},
		"order": {&gen.GetPurchaseOrderOKHeaders{Response: gen.PurchaseOrder{DocumentNumber: "4500", OrderDate: day, TotalAmount: eur, Status: "pending_approval"}},
			[]string{"Number 4500", "Total 12,000.00 EUR"}, ""},
		"center change": {&gen.CenterChangeHeaders{Response: gen.CenterChange{ID: id, HierarchyID: gen.NewOptUUID(company), CostCenterID: gen.NewOptUUID(company),
			Kind: "place", Status: "applied", Reason: "Placed"}}, []string{"Kind of change place", "Status applied", "Reason given Placed"},
			ui.CenterChangePath(id.String())},
		"GR/IR clearing": {&gen.GrIrClearingHeaders{Response: gen.GrIrClearing{PurchaseOrderNumber: "4501", PostingDate: day, Total: eur, Status: "pending", Reason: "Closed"}},
			[]string{"Purchase order 4501", "Reason given Closed"}, ""},
		"payment run": {&gen.PaymentRunHeaders{Response: gen.PaymentRun{ID: id, DocumentNumber: "PR-9", RunDate: day, DueBy: day, TotalAmount: eur, Status: "proposed"}},
			[]string{"Number PR-9", "Paying what is due by 2026-10-22"}, runPath(id)},
		"tax return": {&gen.GetTaxReturnOKHeaders{Response: gen.TaxReturn{ID: id, ReturnName: "GST/HST return", RegistrationCode: "GST-1", Kind: "original",
			PeriodStart: day, PeriodEnd: day, ItemCount: 3, Status: "prepared"}},
			[]string{"Title GST/HST return", "Tax registration GST-1", "Kind of return original", "From 2026-10-22", "Items 3", "Status prepared"}, taxReturnPath(id)},
		"material change": {&gen.MaterialChangeHeaders{Response: gen.MaterialChange{ID: id, Number: "MC00000001", Kind: "create", MaterialID: company, MaterialNumber: "MA1",
			MaterialDescription: "Bracket", Status: "pending", Reason: "New"}}, []string{"Number MC00000001", "Kind of change create", "Title MA1 Bracket", "Reason given New"},
			ui.MaterialChangePath(id.String())},
		"material mass change": {&gen.GetMaterialMassChangeOKHeaders{Response: gen.MaterialMassChange{ID: id, Number: "MM00000001", Status: "pending",
			MaterialsChanged: 3, Reason: "Range"}}, []string{"Number MM00000001", "Items 3", "Status pending", "Reason given Range"}, ""},
		"credit limit change": {&gen.CreditLimitChangeHeaders{Response: gen.CreditLimitChange{Kind: "change", CustomerID: id, CustomerNumber: "BP1", CustomerName: "Northwind",
			LegalEntityID: company, CompanyCode: "3000", Limit: gen.Money{Amount: "7500.00", Currency: "CAD"}, LimitBefore: gen.NewOptMoney(gen.Money{Amount: "5000.00", Currency: "CAD"}),
			ValidFrom: gen.NewOptDate(day), ValidTo: gen.NewOptDate(day), Status: "pending"}},
			[]string{"Kind of change change", "Title BP1 Northwind, 3000", "Total before the change", "5,000.00", "Total after the change", "7,500.00",
				"From 2026-10-22", "To 2026-10-22", "Status pending"}, ui.CustomerCreditLimitIn(id.String(), company.String())},
		"inventory differences": {&gen.GetPhysicalInventoryDocumentOKHeaders{Response: gen.PhysicalInventoryDocument{ID: id, Number: "PI1", CompanyCode: "3000",
			PlantCode: "P100", StorageLocationCode: "SL01", Status: "pending_approval", DifferenceValue: gen.NewOptMoney(gen.Money{Amount: "60.02", Currency: "CAD"})}},
			[]string{"Number PI1", "Title 3000 P100/SL01", "Status pending_approval", "60.02"}, ui.CountPath(id.String())},
		"expense report": {&gen.GetExpenseReportOKHeaders{Response: gen.ExpenseReport{ID: id, DocumentNumber: "ER1", EmployeeNumber: "BP1", EmployeeName: "Ben Buyer",
			ReportDate: day, GrossAmount: eur, Lines: make([]gen.ExpenseReportLine, 2), Status: "submitted"}},
			[]string{"Number ER1", "Title BP1 Ben Buyer", "Total 12,000.00 EUR", "Items 2", "Status submitted"}, ""},
		"S&OP plan": {&gen.GetSopPlanOKHeaders{Response: gen.SopPlan{ID: id, LegalEntityID: company, CompanyCode: "3000", Number: 4, Status: "submitted",
			FirstDay: day, LastDay: day.AddDate(0, 2, 0), Months: 3, Lines: make([]gen.SopPlanLine, 6)}},
			[]string{"Number 4", "Title 3000", "From 2026-10-22", "To 2026-12-22", "Lines 6", "Status submitted"}, ui.SopPlanPath(id.String())},
	} {
		t.Run(name, func(t *testing.T) {
			sum, ok := summaryOf(tc.res)
			if !ok {
				t.Fatal("no summary")
			}
			var buf bytes.Buffer
			if err := ui.SummaryList(sum.Rows).Render(ctx, &buf); err != nil {
				t.Fatal(err)
			}
			doc, err := html.Parse(&buf)
			if err != nil {
				t.Fatal(err)
			}
			holds(t, name, text(doc), tc.want...)
			if sum.Link != tc.link {
				t.Errorf("link: got %q, want %q", sum.Link, tc.link)
			}
		})
	}
	if _, ok := summaryOf(&gen.GetRequisitionNotFound{}); ok {
		t.Error("a refusal summarised")
	}
}

// TestCreditLimitLinkNeedsWrite: a credit limit change's summary links to
// the form that sets the limit only for a person who may set one; a
// person who reads limits alone, as an approver may, sees no link to a
// page that would refuse them.
func TestCreditLimitLinkNeedsWrite(t *testing.T) {
	read := objectReads["credit_limit_change"]
	for name, tc := range map[string]struct {
		perms []string
		want  string
	}{
		"reader":       {[]string{permReadCredit}, ""},
		"limit setter": {[]string{permReadCredit, permWriteCredit}, "/customers/c/credit-limit"},
	} {
		t.Run(name, func(t *testing.T) {
			m := me{permissions: map[string]bool{}}
			for _, p := range tc.perms {
				m.permissions[p] = true
			}
			sum := read.shown(&ui.ObjectSummary{Link: "/customers/c/credit-limit", LinkText: i18n.ObjectOpenCreditLimit}, m)
			if sum.Link != tc.want {
				t.Errorf("link: got %q, want %q", sum.Link, tc.want)
			}
			if (sum.LinkText != "") != (tc.want != "") {
				t.Errorf("link text: got %q, want one exactly with a link", sum.LinkText)
			}
		})
	}
	// A type whose read opens its page keeps its link for its reader.
	if got := objectReads["tax_return"].shown(&ui.ObjectSummary{Link: "/tax/returns/r"}, me{}); got.Link != "/tax/returns/r" {
		t.Errorf("a tax return's link: got %q, want it kept", got.Link)
	}
}

// draftServer is a server that seals drafts, at a time the test moves.
func draftServer(t *testing.T) (*Server, *time.Time, *bytes.Buffer) {
	t.Helper()
	sealer, err := session.NewSealer(bytes.Repeat([]byte("k"), session.MinSecret))
	if err != nil {
		t.Fatal(err)
	}
	s, logs := testServer(t)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s.Store, s.Now = &session.Store{Sealer: sealer}, func() time.Time { return now }
	return s, &now, logs
}

// keepFor keeps d for p as a form's answer does and returns the cookies
// it sets.
func keepFor(s *Server, p *person, d formDraft) []*http.Cookie {
	rec := httptest.NewRecorder()
	s.keepDraft(rec, httptest.NewRequest(http.MethodPost, d.Path, nil), p, d)
	return rec.Result().Cookies()
}

// readOn reads the draft the cookies hold on the page at path as p, and
// reports whether the answer deleted it.
func readOn(s *Server, p *person, path string, cookies []*http.Cookie) (formDraft, bool, bool) {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		if c.MaxAge >= 0 {
			r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	rec := httptest.NewRecorder()
	d, ok := s.keptDraft(rec, r, p)
	deleted := 0
	for _, c := range rec.Result().Cookies() {
		if strings.HasPrefix(c.Name, draftCookie) && c.MaxAge < 0 {
			deleted++
		}
	}
	return d, ok, deleted == draftChunks
}

// TestFormDraft: a form kept across a step-up sign-in opens on its own
// page for its person once, with only the fields its form keeps (never
// the CSRF token, the key, the version or the confirmation); another
// person, another tenant, a draft past its ten minutes, one tampered
// with, one not base64 and one sealed but not a draft's are dropped, and
// another page leaves it for its own; a draft too long for its cookies is
// not kept.
func TestFormDraft(t *testing.T) {
	s, now, logs := draftServer(t)
	ada := &person{Session: session.Session{TenantID: uuid.New(), Subject: "ada"}}
	path := "/users/" + uuid.NewString() + "/roles/new"
	typed := map[string]string{ui.FieldUserRole: uuid.NewString(), ui.FieldUserFrom: "2099-01-01", ui.FieldUserTo: "",
		ui.CSRFField: "csrf", ui.FieldIdempotency: uuid.NewString(), ui.FieldIfMatch: `"3"`, ui.FieldAgentAdminConfirm: "true"}
	cookies := keepFor(s, ada, formDraft{Path: path, Form: draftUserRole, Version: `"7"`, Fields: typed})
	t.Run("its page, once", func(t *testing.T) {
		d, ok, deleted := readOn(s, ada, path, cookies)
		want := map[string]string{ui.FieldUserRole: typed[ui.FieldUserRole], ui.FieldUserFrom: "2099-01-01", ui.FieldUserTo: ""}
		if !ok || d.Form != draftUserRole || d.Path != path || !maps.Equal(d.Fields, want) {
			t.Errorf("got %v %+v, want the role's form with %v alone", ok, d, want)
		}
		if !d.keptAt(`"7"`) || d.keptAt(`"8"`) {
			t.Errorf("the version: got %q, want the one it was typed at, sealed beside the fields", d.Version)
		}
		if !deleted {
			t.Error("read: got the draft left, want it deleted (read once)")
		}
	})
	for name, tc := range map[string]struct {
		as          *person
		path        string
		later       time.Duration
		cookies     func() []*http.Cookie
		wantDeleted bool
	}{
		"another person":   {as: &person{Session: session.Session{TenantID: ada.TenantID, Subject: "bea"}}, path: path, wantDeleted: true},
		"another tenant":   {as: &person{Session: session.Session{TenantID: uuid.New(), Subject: "ada"}}, path: path, wantDeleted: true},
		"another page":     {as: ada, path: path + "x", wantDeleted: false},
		"past ten minutes": {as: ada, path: path, later: signInTTL, wantDeleted: true},
		"tampered with":    {as: ada, path: path, cookies: func() []*http.Cookie { return flipped(cookies) }, wantDeleted: true},
		"not base64":       {as: ada, path: path, cookies: func() []*http.Cookie { return []*http.Cookie{{Name: draftCookie + "0", Value: "!!"}} }, wantDeleted: true},
		"sealed, no draft": {as: ada, path: path, cookies: func() []*http.Cookie { return sealedPlain(s, ada, "not a draft") }, wantDeleted: true},
		"no draft at all":  {as: ada, path: path, cookies: func() []*http.Cookie { return nil }, wantDeleted: false},
		"just in its time": {as: ada, path: path, later: signInTTL - time.Second, wantDeleted: true},
	} {
		t.Run(name, func(t *testing.T) {
			*now = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC).Add(tc.later)
			sent := cookies
			if tc.cookies != nil {
				sent = tc.cookies()
			}
			_, ok, deleted := readOn(s, tc.as, tc.path, sent)
			if wantOK := name == "just in its time"; ok != wantOK {
				t.Errorf("opened: got %v, want %v", ok, wantOK)
			}
			if deleted != tc.wantDeleted {
				t.Errorf("deleted: got %v, want %v", deleted, tc.wantDeleted)
			}
		})
	}
	*now = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	t.Run("too long for its cookies", func(t *testing.T) {
		long := keepFor(s, ada, formDraft{Path: ui.AIPolicyEditPath, Form: draftAIPolicy,
			Fields: map[string]string{ui.FieldAgentAdminModels: strings.Repeat("m", draftChunk*draftChunks)}})
		for _, c := range long {
			if c.MaxAge >= 0 {
				t.Errorf("cookie %s: got it set, want every one deleted", c.Name)
			}
		}
		holds(t, "the log", logs.String(), "a form too long for its cookies is not kept")
	})
	t.Run("a comment of 2,000 <", func(t *testing.T) {
		text, at := strings.Repeat("<", 2000), ui.ApprovalsPath+"/"+uuid.NewString()
		d, ok, _ := readOn(s, ada, at, keepFor(s, ada, formDraft{Path: at, Form: ui.VerbReject, Fields: map[string]string{ui.FieldComment: text}}))
		if !ok || d.Fields[ui.FieldComment] != text {
			t.Errorf("got %v with %d characters, want the 2,000 kept", ok, len(d.Fields[ui.FieldComment]))
		}
	})
	t.Run("a form no draft keeps", func(t *testing.T) {
		d, ok, _ := readOn(s, ada, path, keepFor(s, ada, formDraft{Path: path, Form: "unknown", Fields: typed}))
		if !ok || len(d.Fields) != 0 {
			t.Errorf("got %v %v, want it opened with no field", ok, d.Fields)
		}
	})
}

// flipped are the draft's cookies with one character of the first changed
// to another of base64url's, so the sealed value differs whatever it was.
func flipped(cookies []*http.Cookie) []*http.Cookie {
	out := make([]*http.Cookie, 0, len(cookies))
	for _, c := range cookies {
		c := *c
		if c.Name == draftCookie+"0" {
			other := byte('A')
			if c.Value[0] == 'A' {
				other = 'B'
			}
			c.Value = string(other) + c.Value[1:]
		}
		out = append(out, &c)
	}
	return out
}

// sealedPlain is a draft's cookie holding plain sealed for p as a draft
// is, but not one.
func sealedPlain(s *Server, p *person, plain string) []*http.Cookie {
	return []*http.Cookie{{Name: draftCookie + "0", Value: base64.RawURLEncoding.EncodeToString(s.Store.Sealer.Seal(draftAAD(p), []byte(plain)))}}
}

// TestDraftsHoldNoSecret: no form's draft keeps the CSRF token, the
// idempotency key, the version as a field, the AI policy's confirmation of
// a widening or a field named as a secret; every form of access
// administration the API asks a step-up for has its draft, the AI
// policy's every field of its form but the confirmation.
func TestDraftsHoldNoSecret(t *testing.T) {
	never := []string{ui.CSRFField, ui.FieldIdempotency, ui.FieldIfMatch, ui.FieldAgentAdminConfirm}
	for form, fields := range draftFields {
		for _, f := range fields {
			lower := strings.ToLower(f)
			if slices.Contains(never, f) || strings.Contains(lower, "secret") || strings.Contains(lower, "password") ||
				strings.Contains(lower, "token") || strings.Contains(lower, "credential") {
				t.Errorf("%s keeps %q, want no token, key, version, confirmation or secret", form, f)
			}
		}
	}
	if got, want := len(draftFields[draftAIPolicy]), len(agentAdminFormFields)-1; got != want {
		t.Errorf("the AI policy's draft: got %d fields, want the form's %d but the confirmation", got, want)
	}
	for _, form := range []string{draftUserRole, draftUserBlock, draftUserBind, draftUserUnbind, draftAIPolicy} {
		if len(draftFields[form]) == 0 {
			t.Errorf("%s: got no fields kept, want its form's", form)
		}
	}
}

// TestUserKeptOtherForm: a draft on a person's page that is neither the
// block's nor the binding's removal fills in nothing.
func TestUserKeptOtherForm(t *testing.T) {
	if got := userKept(formDraft{Form: draftUserRole, Fields: map[string]string{ui.FieldUserReason: "x"}}); got != (userShown{}) {
		t.Errorf("got %+v, want nothing filled in", got)
	}
}
