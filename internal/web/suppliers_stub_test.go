package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// supplierJSON is a business partner in the status, with further fields
// (extra: a leading comma each).
func supplierJSON(id uuid.UUID, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"number":"S0001","kind":"organization","name":"Tyrell","country_code":"AE","status":%q,"roles":["supplier"],"supplier_companies":[],
		"customer_companies":[],"addresses":[],"tax_identifiers":[],"extensions":{}%s}`, id, uuid.NewString(), status, extra)
}

// stubAccountsJSON is a page of a partner's bank accounts with a next
// page: an IBAN that ended, a Canadian account, and one of a scheme and
// purpose the workspace does not know.
func stubAccountsJSON(partner uuid.UUID) string {
	u := uuid.NewString
	account := func(extra string) string {
		return fmt.Sprintf(`{"id":%q,"valid_from":"2026-01-01","created_at":"2026-10-22T10:00:00Z","created_by":%q,"partner_id":%q,
			"bank_country_code":"DE","holder_name":"Tyrell","partner_change_id":%q%s}`, u(), u(), partner, u(), extra)
	}
	return `{"items":[` + account(`,"purpose":"payments","account_last4":"4321","account_scheme":"iban","bic":"COBADEFFXXX","valid_to":"2026-12-31"`) + `,` +
		account(`,"purpose":"payments","account_last4":"0007","account_scheme":"ca","institution_number":"003","transit_number":"12345"`) + `,` +
		account(`,"purpose":"escrow","account_last4":"9","account_scheme":"upi"`) + `],"next_page_token":"a2"}`
}

// stubChangesJSON is a page of a partner's changes with a next page: a
// pending one with its approval request, a warning and a possible
// duplicate, and an applied one of a kind and status the workspace does
// not know.
func stubChangesJSON(partner, request, duplicate uuid.UUID) string {
	u := uuid.NewString
	change := func(number, extra string) string {
		return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","number":%q,
			"partner_id":%q,"requested_by":%q%s}`, u(), u(), number, partner, u(), extra)
	}
	return `{"items":[` + change("PC-2", fmt.Sprintf(`,"kind":"create","status":"pending","reason":"New supplier","payload":{"name":"Tyrell","addresses":[]},
		"workflow_request_id":%q,"warnings":[{"code":"partner.duplicate_bank_account","message":"The account is used by S0002."}],
		"possible_duplicates":[{"partner_id":%q,"number":"S0002","name":"Tyrel","matched":["name_and_country","phonetic"]}]`, request, duplicate)) + `,` +
		change("PC-1", `,"kind":"merge","status":"expired","reason":"Old","payload":{},"warnings":[],"possible_duplicates":[],"applied_at":"2026-10-23T08:00:00Z"`) +
		`],"next_page_token":"c2"}`
}

// supplierForm is the form a supplier's page posts to the verb, nil when
// it offers none.
func supplierForm(p page, id uuid.UUID, verb string) *html.Node {
	return offeredForm(p, supplierPath(id)+"/"+verb)
}

// TestSuppliersStubbed: the API's rarer answers, from a stub behind the
// real sign-in: a list with a next page and values the workspace does
// not know, its filters refused before the API; a supplier with all its
// data, masked as the API masks it, a page more of bank accounts and of
// changes, a company and principals that cannot be named; the decision
// each status offers, and none without the permission.
func TestSuppliersStubbed(t *testing.T) {
	t.Parallel()
	active, blocked, pending, request, duplicate, company := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	full := fmt.Sprintf(`,"legal_name":"Tyrell Corp. FZE","language":"en","roles":["supplier","carrier"],
		"supplier_companies":[{"legal_entity_id":%q,"reconciliation_account_id":%q,"payment_term_code":"NT30","is_posting_blocked":true,"is_payment_blocked":false,
			"payment_methods":["T"],"withholding_tax_codes":["W1"],"planning_group":"DOMESTIC"}],
		"addresses":[{"purpose":"legal","line1":"1 Main St","line2":"Floor 2","city":"Dubai","postal_code":"00000","region":"Dubai","country_code":"AE",
			"valid_from":"2026-01-01","valid_to":"2026-12-31"},{"purpose":"billing","line1":"2 Side St","city":"Sharjah","country_code":"AE","valid_from":"2027-01-01"}],
		"tax_identifiers":[{"scheme":"AE_VAT_TRN","value_last4":"0003"}],
		"legal_registration":{"type":"TL","identifier_last4":"7890","authority":"DED","passport_country":"AE"},
		"group_company_id":%q,"group_company":{"id":%q,"code":"2000","name":"Acme Holding"},
		"personal_data_blocked_at":"2026-11-01T00:00:00Z"`, company, uuid.New(), company, company)
	partner := func(id uuid.UUID, status, extra string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"3"`)
			answer(200, supplierJSON(id, status, extra))(w, r)
		}
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                   answer(200, meJSON(permReadSuppliers, permCreateSuppliers, permChangeSuppliers, permReadApprovals)),
		"GET /v1/principal-names":                      answer(500, problemJSON(500, "platform.internal")),
		"GET /v1/business-partners":                    answer(200, `{"items":[`+supplierJSON(active, "archived", `,"kind":"cooperative"`)+`],"next_page_token":"s2"}`),
		"GET /v1/business-partners/" + active.String(): partner(active, "active", full),
		"GET /v1/business-partners/" + active.String() + "/bank-accounts":  answer(200, stubAccountsJSON(active)),
		"GET /v1/business-partners/" + blocked.String():                    partner(blocked, "blocked", fmt.Sprintf(`,"group_company_id":%q,"personal_data_deleted_at":"2026-11-02T00:00:00Z"`, company)),
		"GET /v1/business-partners/" + blocked.String() + "/bank-accounts": answer(200, `{"items":[]}`),
		"GET /v1/business-partners/" + pending.String():                    answer(200, supplierJSON(pending, "pending", "")),
		"GET /v1/business-partners/" + pending.String() + "/bank-accounts": answer(200, `{"items":[]}`),
		"GET /v1/partner-changes": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("partner_id") != active.String() {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			answer(200, stubChangesJSON(active, request, duplicate))(w, r)
		},
	}}
	_, b, _ := stubStack(t, st)
	l := b.get("/suppliers?status=archived&name_prefix=Ty&number=S0001&page=s1").page(t)
	holds(t, "the list", l.mainText(), "S0001 Tyrell AE cooperative archived", "New supplier")
	if more := nextPageOf(l, 0); more != "/suppliers?name_prefix=Ty&number=S0001&page=s2&status=archived" {
		t.Errorf("next page: got %q", more)
	}
	sent := st.queries[len(st.queries)-1]
	for key, want := range map[string]string{"role": "supplier", "status": "archived", "name_prefix": "Ty", "number": "S0001", "page_token": "s1", "order_by": "number"} {
		if got := sent.Get(key); got != want {
			t.Errorf("the list's %s: got %q, want %q", key, got, want)
		}
	}
	asked := len(st.queries)
	for path, want := range map[string]string{"/suppliers?name_prefix=T": "Enter 2 to 100 characters", "/suppliers?number=" + strings.Repeat("9", 21): "at most 20 characters"} {
		r := b.get(path)
		status(t, path, r, http.StatusBadRequest)
		holds(t, path, r.page(t).mainText(), want)
	}
	if got := len(st.queries) - asked; got != 2 { // who the person is, for each page
		t.Errorf("filters that are not valid: %d calls, want none of the list", got)
	}

	p := b.get(supplierPath(active) + "?done=block").page(t)
	holds(t, "the supplier", p.mainText(), "Supplier S0001 Active", "Name Tyrell", "Legal name Tyrell Corp. FZE", "Language en", "Supplier carrier",
		"Company of the group 2000 Acme Holding", "The supplier is blocked.", "Personal data blocked", "2026-11-01",
		company.String()+" NT30 T W1 DOMESTIC Yes No", "Legal address 1 Main St Floor 2 Dubai 00000 Dubai AE 2026-01-01 2026-12-31",
		"billing 2 Side St Sharjah – – AE 2027-01-01 –", "AE_VAT_TRN •••• 0003", "Trade licence", "•••• 7890", "DED",
		"•••• 4321 IBAN COBADEFFXXX DE Tyrell Payments 2026-01-01 2026-12-31", "•••• 0007 Canadian account 003 12345", "•••• 9 upi – DE Tyrell escrow",
		"PC-2 New partner Waiting for approval New supplier addresses name Unknown 2026-10-22 – Open the approval request",
		"PC-1 merge expired Old – Unknown 2026-10-22 2026-10-23 –", "Change PC-2: raised when it was requested",
		"partner.duplicate_bank_account The account is used by S0002.", "Possible duplicate S0002 Tyrel Same name and country phonetic")
	links := map[string]bool{}
	walk(p.doc, func(n *html.Node) {
		if n.Data == "a" {
			links[attrOf(n, "href")] = true
		}
	})
	for _, want := range []string{supplierPath(active) + "?accounts_page=a2", supplierPath(active) + "?changes_page=c2", "/approvals/" + request.String(),
		supplierPath(duplicate)} {
		if !links[want] {
			t.Errorf("link %q: not on the supplier's page", want)
		}
	}
	b.get(supplierPath(active) + "?accounts_page=a2&changes_page=c2")
	tokens := map[string]bool{}
	for _, q := range st.queries {
		tokens[q.Get("page_token")] = true
	}
	if !tokens["a2"] || !tokens["c2"] {
		t.Errorf("the next pages asked: got %v, want a2 and c2", tokens)
	}
	if f := supplierForm(p, active, ui.SupplierBlock); f == nil || field(f, "if_match") != `"3"` {
		t.Error("an active supplier: its block is not offered at its version")
	}
	if supplierForm(p, active, ui.SupplierUnblock) != nil {
		t.Error("an active supplier: its unblocking is offered")
	}
	u := b.get(supplierPath(blocked)).page(t)
	holds(t, "the blocked supplier", u.mainText(), "Supplier S0001 Blocked", "Company of the group "+company.String(), "Personal data deleted", "2026-11-02",
		"Ask to unblock the supplier", "This supplier is set up in no company you may see.", "This supplier has no bank account.",
		"No change to this supplier was requested.")
	if supplierForm(u, blocked, ui.SupplierUnblock) == nil || supplierForm(u, blocked, ui.SupplierBlock) != nil {
		t.Error("a blocked supplier: want its unblocking offered, not its block")
	}
	w := b.get(supplierPath(pending)).page(t)
	if len(w.all("form", "")) != 1 { // the sign-out's
		t.Error("a pending supplier: a decision is offered")
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadSuppliers))
	r := b.get(supplierPath(active)).page(t)
	if supplierForm(r, active, ui.SupplierBlock) != nil || strings.Contains(r.mainText(), "Open the approval request") {
		t.Error("a reader: the block or the approval request is offered")
	}
	if strings.Contains(b.get("/suppliers").page(t).mainText(), "New supplier") {
		t.Error("a reader: a new supplier is offered")
	}
}

// TestSupplierDecisionsStubbed: a decision without a reason stays on the
// page and is not sent; sent, it carries the reason, the supplier's
// version and the form's key, and the page says it is done; refused, the
// page says why in the screen's words and keeps what was typed; a form
// that is not the page's is refused before the API.
func TestSupplierDecisionsStubbed(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	var mu sync.Mutex
	var got []string
	record := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			sent, _ := io.ReadAll(r.Body) // a test's own stub
			mu.Lock()
			got = append(got, r.URL.Path+" "+r.Header.Get("If-Match")+" "+r.Header.Get("Idempotency-Key")+" "+string(sent))
			mu.Unlock()
			answer(status, body)(w, r)
		}
	}
	change := fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","number":"PC-3",
		"kind":"block","partner_id":%q,"payload":{},"reason":"Fraud","warnings":[],"possible_duplicates":[],"status":"applied","requested_by":%q}`,
		uuid.New(), uuid.New(), id, uuid.New())
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadSuppliers, permChangeSuppliers)),
		"GET /v1/principal-names":    answer(200, `{"items":[]}`),
		"GET /v1/partner-changes":    answer(200, `{"items":[]}`),
		"GET /v1/business-partners/": answer(200, supplierJSON(id, "active", "")),
		"GET /v1/business-partners/" + id.String() + "/bank-accounts": answer(200, `{"items":[]}`),
		"POST /v1/business-partners/" + id.String() + ":block":        record(200, change),
		"POST /v1/business-partners/" + id.String() + ":unblock":      record(409, problemJSON(409, "partner.change_pending")),
	}}
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}, "comment": {reason}}
	}
	path := supplierPath(id)
	r := b.do(http.MethodPost, path+"/block", form("  "))
	status(t, "a block without a reason", r, http.StatusUnprocessableEntity)
	holds(t, "a block without a reason", r.page(t).mainText(), "Enter the reason.")
	if len(got) != 0 {
		t.Errorf("a block without a reason: sent %v", got)
	}
	r = b.do(http.MethodPost, path+"/block", form("Fraud alert"))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=block" {
		t.Errorf("a block: got %d to %q, want the supplier's page saying so", r.status, r.location())
	}
	if want := "/v1/business-partners/" + id.String() + `:block "3" ` + key + ` {"reason":"Fraud alert"}`; len(got) != 1 || got[0] != want {
		t.Errorf("a block: sent %v, want %q", got, want)
	}
	// The page offers the block (the stub's supplier is active), so what was
	// typed for the unblocking has no form to stay in: the refusal is said.
	r = b.do(http.MethodPost, path+"/unblock", form("Cleared"))
	status(t, "an unblocking refused", r, http.StatusConflict)
	holds(t, "an unblocking refused", r.page(t).mainText(), "The decision was refused", "already waiting for approval", "partner.change_pending")
	st.routes["POST /v1/business-partners/"+id.String()+":block"] = answer(412, problemJSON(412, "request.version_mismatch"))
	r = b.do(http.MethodPost, path+"/block", form("Fraud alert"))
	status(t, "a block of an older version", r, http.StatusPreconditionFailed)
	holds(t, "a block of an older version", r.page(t).mainText(), "changed since you opened the page")
	if f := supplierForm(r.page(t), id, ui.SupplierBlock); f == nil || !strings.Contains(text(f), "Fraud alert") {
		t.Error("a block refused: the reason typed is not kept in its form")
	}
	for name, values := range map[string]url.Values{
		"no version": {"csrf_token": {token}, "idempotency_key": {key}, "comment": {"x"}},
		"no key":     {"csrf_token": {token}, "if_match": {`"3"`}, "comment": {"x"}},
	} {
		if r := b.do(http.MethodPost, path+"/block", values); r.status != http.StatusBadRequest {
			t.Errorf("a form with %s: got %d, want 400", name, r.status)
		}
	}
}

// stubCompanyJSON is a page of the one company.
func stubCompanyJSON(company uuid.UUID) string {
	return fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"code":"3000","name":"Acme FZE","country_code":"AE","local_currency":"AED","fiscal_calendar_id":%q,"status":"active","extensions":{}}]}`,
		company, uuid.New(), uuid.New())
}

// supplierValues are the new supplier's form with everything filled.
func supplierValues(token string, company uuid.UUID) url.Values {
	return url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
		ui.FieldSupplierKind: {"organization"}, ui.FieldSupplierFullName: {" Tyrell "}, ui.FieldSupplierLegalName: {"Tyrell Corp. FZE"},
		ui.FieldSupplierCountry: {"ae"}, ui.FieldSupplierLanguage: {"EN"}, ui.FieldSupplierReason: {"Onboarding"},
		ui.FieldCompany: {company.String()}, ui.FieldSupplierAccount: {"211000"}, ui.FieldSupplierTerm: {"nt30"},
		ui.FieldSupplierLine1: {"1 Main St"}, ui.FieldSupplierLine2: {"Floor 2"}, ui.FieldSupplierCity: {"Dubai"}, ui.FieldSupplierPostalCode: {"00000"},
		ui.FieldSupplierRegion: {"Dubai"}, ui.FieldSupplierAddressFrom: {"2026-01-01"},
		ui.FieldSupplierTaxCountry: {"AE"}, ui.FieldSupplierTaxScheme: {"ae_vat_trn"}, ui.FieldSupplierTaxValue: {"100234567890003"},
		ui.FieldSupplierBankScheme: {"iban"}, ui.FieldSupplierBankNumber: {"DE89 3704 0044 0532 0130 00"}, ui.FieldSupplierBankBIC: {"cobadeffxxx"},
		ui.FieldSupplierBankInst: {"003"}, ui.FieldSupplierBankTransit: {"12345"}, ui.FieldSupplierBankCountry: {"de"},
		ui.FieldSupplierBankHolder: {"Tyrell"}, ui.FieldSupplierBankFrom: {"2026-02-01"}}
}

// TestNewSupplierStubbed: the form sends what the contract takes, folded
// (codes in capitals), its reconciliation account looked up by number,
// and goes to the new supplier's page; the supplier alone is sent
// without the optional groups; a refusal marks the fields it names, asks
// for the confirmation of a duplicate tax number, which is then sent,
// and never writes the tax identifier or the account number back.
func TestNewSupplierStubbed(t *testing.T) {
	t.Parallel()
	created, company, account := uuid.New(), uuid.New(), uuid.New()
	var mu sync.Mutex
	var bodies []string
	record := func(respond http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			sent, _ := io.ReadAll(r.Body) // a test's own stub
			mu.Lock()
			bodies = append(bodies, string(sent))
			mu.Unlock()
			respond(w, r)
		}
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadSuppliers, permCreateSuppliers, permReadCompanies, permReadAccounts)),
		"GET /v1/legal-entities": answer(200, stubCompanyJSON(company)),
		"GET /v1/accounts": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("number") != "211000" || r.URL.Query().Get("legal_entity_id") != company.String() {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
				"chart_id":%q,"number":"211000","name":"Payables","account_type":"liability","is_balance_sheet":true,"reconciliation_kind":"supplier","status":"active",
				"company_settings":[]}]}`,
				account, uuid.New(), uuid.New()))(w, r)
		},
		"POST /v1/business-partners": record(answer(201, supplierJSON(created, "pending", ""))),
	}}
	_, b, token := stubStack(t, st)
	empty := b.get("/suppliers/new").page(t)
	holds(t, "the empty form", empty.mainText(), "New supplier", "The supplier", "Company data", "Acme FZE", "Legal address", "Tax identifier", "Bank account",
		"Request the supplier")
	if strings.Contains(empty.mainText(), "Create it although") {
		t.Error("the empty form: asks to confirm a duplicate")
	}

	r := b.do(http.MethodPost, "/suppliers/new", supplierValues(token, company))
	if r.status != http.StatusSeeOther || r.location() != supplierPath(created)+"?done=created" {
		t.Fatalf("the form: got %d to %q, want the new supplier's page: %s", r.status, r.location(), r.body)
	}
	want := fmt.Sprintf(`{"kind":"organization","name":"Tyrell","legal_name":"Tyrell Corp. FZE","country_code":"AE","language":"en","roles":["supplier"],`+
		`"supplier_companies":[{"legal_entity_id":%q,"reconciliation_account_id":%q,"payment_term_code":"NT30"}],`+
		`"addresses":[{"purpose":"legal","line1":"1 Main St","line2":"Floor 2","city":"Dubai","postal_code":"00000","region":"Dubai","country_code":"AE","valid_from":"2026-01-01"}],`+
		`"tax_identifiers":[{"scheme":"AE_VAT_TRN","value":"100234567890003"}],`+
		`"bank_accounts":[{"account_number":"DE89370400440532013000","account_scheme":"iban","institution_number":"003","transit_number":"12345",`+
		`"bic":"COBADEFFXXX","bank_country_code":"DE","holder_name":"Tyrell","valid_from":"2026-02-01"}],"reason":"Onboarding"}`, company, account)
	if len(bodies) != 1 || bodies[0] != want {
		t.Errorf("the request: got %v, want %s", bodies, want)
	}
	alone := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, ui.FieldSupplierKind: {"person"}, ui.FieldSupplierFullName: {"Rick"},
		ui.FieldSupplierCountry: {"AE"}, ui.FieldSupplierReason: {"Contractor"}, ui.FieldSupplierBankScheme: {"iban"}}
	b.do(http.MethodPost, "/suppliers/new", alone)
	if want := `{"kind":"person","name":"Rick","country_code":"AE","roles":["supplier"],"reason":"Contractor"}`; len(bodies) != 2 || bodies[1] != want {
		t.Errorf("the supplier alone: got %v, want %s", bodies, want)
	}

	st.routes["POST /v1/business-partners"] = record(answer(409, problemJSON(409, "partner.duplicate_tax_number")))
	r = b.do(http.MethodPost, "/suppliers/new", supplierValues(token, company))
	status(t, "a duplicate tax number", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "a duplicate tax number", p.mainText(), "The supplier was not requested", "Another partner already has this tax registration number",
		"Create it although another partner has this tax registration number")
	for _, secret := range []string{"100234567890003", "DE89370400440532013000"} {
		if strings.Contains(r.body, secret) {
			t.Errorf("the form sent back: holds %q", secret)
		}
	}
	if f := p.form("/suppliers/new"); field(f, ui.FieldSupplierFullName) != "Tyrell" || formValues(f).Get(ui.FieldSupplierCountry) != "AE" || field(f, "idempotency_key") == "" {
		t.Error("the form sent back: the name or the country is not kept, or it has no key")
	}
	st.routes["POST /v1/business-partners"] = record(answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"request.validation_failed",
		"errors":[{"field":"bank_accounts[0].account_number","code":"partner.invalid_iban","message":"x"},{"field":"elsewhere","code":"x","message":"x"}]}`))
	confirmed := supplierValues(token, company)
	confirmed.Set(ui.FieldSupplierConfirm, "true")
	r = b.do(http.MethodPost, "/suppliers/new", confirmed)
	status(t, "a refused field", r, http.StatusUnprocessableEntity)
	holds(t, "a refused field", r.page(t).mainText(), "Check these fields", "The service refused this value.", "Create it although")
	if last := bodies[len(bodies)-1]; !strings.Contains(last, `"confirm_duplicate":true`) {
		t.Errorf("the confirmation: not sent in %s", last)
	}
	for _, q := range st.queries {
		for name, values := range q {
			if strings.Contains(strings.Join(values, " "), "100234567890003") || strings.Contains(strings.Join(values, " "), "DE8937") {
				t.Errorf("a secret in a query: %s", name)
			}
		}
	}
}

// TestNewSupplierRefusedBeforeTheAPI: what the contract would refuse is
// said on its field and nothing is sent: a field a group needs, a value
// not of its shape or too long, a date that is none, an account the
// company's chart does not hold or that may not be looked up; a group
// with nothing filled is left out and asks for nothing.
func TestNewSupplierRefusedBeforeTheAPI(t *testing.T) {
	company := uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadSuppliers, permCreateSuppliers, permReadCompanies)),
		"GET /v1/accounts":       answer(200, `{"items":[]}`),
		"GET /v1/legal-entities": answer(500, problemJSON(500, "platform.internal")),
		"POST /v1/business-partners": func(w http.ResponseWriter, _ *http.Request) {
			t.Error("the API was called")
			w.WriteHeader(http.StatusInternalServerError)
		},
	}}
	_, b, token := stubStack(t, st)
	if strings.Contains(b.get("/suppliers/new").page(t).mainText(), "Company data") {
		t.Error("a person who may read no company: the company's data is offered")
	}
	st.routes["GET /v1/legal-entities"] = answer(200, stubCompanyJSON(company))
	with := func(changes ...string) url.Values {
		v := supplierValues(token, company)
		for i := 0; i < len(changes); i += 2 {
			v.Set(changes[i], changes[i+1])
		}
		return v
	}
	for name, tc := range map[string]struct {
		values url.Values
		wants  []string
	}{
		"nothing": {url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}, []string{"Check these fields", "Enter this value."}},
		"shapes": {with(ui.FieldSupplierCountry, "UAE", ui.FieldSupplierLanguage, "eng", ui.FieldSupplierTerm, "net 30", ui.FieldSupplierTaxScheme, "TRN",
			ui.FieldSupplierBankBIC, "COBA", ui.FieldSupplierBankInst, "3", ui.FieldSupplierBankTransit, "1", ui.FieldSupplierBankNumber, "123",
			ui.FieldCompany, "x"), []string{"This value does not have the form described under the field."}},
		"too long": {with(ui.FieldSupplierFullName, strings.Repeat("é", 201)), []string{"This value does not have the form"}},
		"dates":    {with(ui.FieldSupplierAddressFrom, "1 Jan", ui.FieldSupplierBankFrom, "2026-02-30"), []string{"Enter a date as year-month-day"}},
		"a group half filled": {with(ui.FieldSupplierLine1, "", ui.FieldSupplierTaxScheme, "", ui.FieldSupplierBankHolder, "", ui.FieldSupplierTerm, ""),
			[]string{"Enter this value."}},
		"an account the chart does not hold": {with(), []string{"No account of the company's chart has this number."}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, "/suppliers/new", tc.values)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.wants...)
		})
	}
	st.routes["GET /v1/accounts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.do(http.MethodPost, "/suppliers/new", with())
	status(t, "an account that may not be looked up", r, http.StatusUnprocessableEntity)
	holds(t, "an account that may not be looked up", r.page(t).mainText(), "You may not look this up")
	if r := b.do(http.MethodPost, "/suppliers/new", url.Values{"csrf_token": {token}}); r.status != http.StatusBadRequest {
		t.Errorf("a form without its key: got %d, want 400", r.status)
	}
}

// TestNewSupplierBarred: a person who may read suppliers but not request
// them gets no form at /suppliers/new: 403 and the notice, nothing read
// for it, and what they post is neither looked up nor sent.
func TestNewSupplierBarred(t *testing.T) {
	called := func(what string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			t.Errorf("%s: called for a person who may not request suppliers", what)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadSuppliers, permReadCompanies, permReadAccounts)),
		"GET /v1/legal-entities":     called("listLegalEntities"),
		"GET /v1/accounts":           called("listAccounts"),
		"POST /v1/business-partners": called("createBusinessPartner"),
	}}
	_, b, token := stubStack(t, st)
	for name, r := range map[string]response{
		"the form": b.get("/suppliers/new"),
		"a send":   b.do(http.MethodPost, "/suppliers/new", supplierValues(token, uuid.New())),
	} {
		t.Run(name, func(t *testing.T) {
			status(t, name, r, http.StatusForbidden)
			p := r.page(t)
			holds(t, name, p.mainText(), "You cannot request suppliers", "You may read suppliers but not request new ones.")
			if n := len(p.all("form", "erp-form")); n != 0 {
				t.Errorf("forms: got %d, want none", n)
			}
			if strings.Contains(r.body, "Tyrell") {
				t.Error("what was sent is written back into a page without a form")
			}
		})
	}
}

// TestSuppliersRefusedInPlace: a supplier's bank accounts and changes the
// API refuses are said in their place, the rest of the page shown; the
// list it refuses says so in the list's place.
func TestSuppliersRefusedInPlace(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permReadSuppliers)),
		"GET /v1/business-partners":  forbidden,
		"GET /v1/business-partners/": answer(200, supplierJSON(id, "active", "")),
		"GET /v1/business-partners/" + id.String() + "/bank-accounts": forbidden,
		"GET /v1/partner-changes":                                     forbidden,
	}}
	_, b, _ := stubStack(t, st)
	r := b.get(supplierPath(id))
	status(t, "the supplier", r, http.StatusOK)
	p := r.page(t)
	for _, want := range []string{"accounts-refusal-title", "changes-refusal-title"} {
		found := false
		walk(p.doc, func(n *html.Node) { found = found || attrOf(n, "id") == want })
		if !found {
			t.Errorf("no refusal %s in its place", want)
		}
	}
	holds(t, "the supplier", p.mainText(), "Supplier S0001 Active", "You do not have the permission this needs.")
	l := b.get("/suppliers")
	status(t, "the list refused", l, http.StatusForbidden)
	holds(t, "the list refused", l.page(t).mainText(), "The suppliers could not be shown", "identity.permission_missing")
}

// TestSuppliersUnavailable: an API that cannot answer, limits the rate or
// fails makes a page unavailable, never a half page; its 401 signs the
// person in again, back to the page a form was sent from; a supplier it
// refuses is said on a page of its own, one it does not know is not
// found.
func TestSuppliersUnavailable(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	me := answer(200, meJSON(permReadSuppliers, permCreateSuppliers, permChangeSuppliers))
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	limited := answer(429, problemJSON(429, "request.rate_limited"))
	partner, none := answer(200, supplierJSON(id, "active", "")), answer(200, `{"items":[]}`)
	path, accounts := supplierPath(id), "GET /v1/business-partners/"+id.String()+"/bank-accounts"
	back := "return=%2Fsuppliers%2F" + id.String()
	for name, tc := range map[string]struct {
		routes   map[string]http.HandlerFunc
		method   string
		path     string
		status   int
		location string
	}{
		"list: who am I, 401":     {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, "/suppliers", http.StatusSeeOther, "return=%2Fsuppliers"},
		"list: rate limited":      {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/business-partners": limited}, http.MethodGet, "/suppliers", http.StatusServiceUnavailable, ""},
		"supplier: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, path, http.StatusSeeOther, back},
		"supplier: unavailable":   {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/business-partners/": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable, ""},
		"supplier: refused":       {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/business-partners/": answer(403, problemJSON(403, "identity.permission_missing"))}, http.MethodGet, path, http.StatusForbidden, ""},
		"supplier: unknown":       {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/business-partners/": answer(404, problemJSON(404, "request.not_found"))}, http.MethodGet, path, http.StatusNotFound, ""},
		"supplier: accounts 503":  {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/business-partners/": partner, accounts: unavailable}, http.MethodGet, path, http.StatusServiceUnavailable, ""},
		"supplier: changes 503":   {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/business-partners/": partner, accounts: none, "GET /v1/partner-changes": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable, ""},
		"supplier: no id":         {map[string]http.HandlerFunc{}, http.MethodGet, "/suppliers/x", http.StatusNotFound, ""},
		"decision: no id":         {map[string]http.HandlerFunc{}, http.MethodPost, "/suppliers/x/block", http.StatusNotFound, ""},
		"decision: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, path + "/block", http.StatusOK, back},
		"decision: rate limited":  {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/business-partners/": limited}, http.MethodPost, path + "/unblock", http.StatusServiceUnavailable, ""},
		"form: who am I, 401":     {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, "/suppliers/new", http.StatusSeeOther, "return=%2Fsuppliers%2Fnew"},
		"new: who am I, 401":      {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, "/suppliers/new", http.StatusOK, "return=%2Fsuppliers"},
		"new: unavailable":        {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/business-partners": unavailable}, http.MethodPost, "/suppliers/new", http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				r = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()}, "comment": {"Why"},
					ui.FieldSupplierKind: {"organization"}, ui.FieldSupplierFullName: {"Tyrell"}, ui.FieldSupplierCountry: {"AE"}, ui.FieldSupplierReason: {"New"}})
			}
			if r.status != tc.status || !strings.HasSuffix(r.next(t), tc.location) {
				t.Errorf("got %d to %q, want %d to %q", r.status, r.next(t), tc.status, tc.location)
			}
		})
	}
}
