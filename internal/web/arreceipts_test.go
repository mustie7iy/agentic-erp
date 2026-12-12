package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// arReceiptPermissions are what arReceiptStack's people hold besides the
// stack's own: the statements' (to import, match and post the line that is
// the receipt), the receivables' reads and application, and the ledger's
// reads and manual postings (the customer's invoices).
var arReceiptPermissions = append([]string{permReadReceivables, permApplyArReceipts, permReadEntries, "ledger.entry.post", "ledger.entry.park"},
	fixture.StatementPermissions...)

// withIncomingPayments is the configuration of arReceiptStack's tenant: company
// 2000 keeps its customers' items on reconciliation account 120000; house
// bank MAIN posts its statements to 102000 and its incoming payments to
// 103000, open-item managed; lines of up to 50.00 post without approval;
// incoming payments and their clearing entries are numbered.
func withIncomingPayments(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts,
		config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true},
		config.Account{Number: "102000", Name: "Bank - Deutsche Bank", Type: config.Asset},
		config.Account{Number: "103000", Name: "Bank incoming - Deutsche Bank", Type: config.Asset, OpenItems: true})
	for i := range de.ChartOfAccounts {
		if de.ChartOfAccounts[i].Number == "100000" {
			de.ChartOfAccounts[i].OpenItems = true
		}
	}
	de.HouseBank.MainGLAccount, de.HouseBank.IncomingGLAccount = "102000", "103000"
	de.BankStatements = config.BankStatements{ApprovalTiers: []config.ApprovalTier{{UpTo: "50.00"}, {Steps: []config.ApprovalStep{{Role: "controller", Approvals: 1}}}}}
	for _, y := range fixture.Years() {
		first := int64(100000)
		if y != 2026 { // a range may not repeat another year's numbers
			first = 1000000
		}
		doc.NumberRanges = append(doc.NumberRanges,
			config.NumberRange{Company: "2000", DocumentType: "journal_dz", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "incoming_payment", FiscalYear: y, Prefix: "IP", First: first, Last: first + 899999})
	}
}

// arReceiptData is what arReceiptStack's tenant holds.
type arReceiptData struct {
	f         fixture.Env
	customer  uuid.UUID // C4711 Northwind Traders, set up in company 2000 on 120000
	invoice   string    // its invoice of EUR 40.00 posted on 10 April, its value in the form
	statement uuid.UUID // the statement whose line 1 is the receipt
	receipt   uuid.UUID // the receipt: line 1's posting, EUR 40.00 on 17 April, waiting on 103000
	viewer    pgtest.Actor
	outsider  pgtest.Actor
}

// arReceiptStack is the workspace in front of a configured tenant whose
// approver applies incoming payments in company 2000: customer C4711's
// invoice of EUR 40.00, posted by hand to its reconciliation account, and
// a receipt of EUR 40.00 that a statement line matched as incoming posted,
// all made through the API; a person who may only read receivables and
// one who may read nothing.
func arReceiptStack(t *testing.T) (*stack, *arReceiptData) {
	t.Helper()
	d := &arReceiptData{}
	objects := blobstore.Dir{Root: t.TempDir()}
	s := newStack(t, stackOptions{permissions: arReceiptPermissions, extend: withIncomingPayments, objects: objects, seed: func(f fixture.Env) {
		d.f = f
		d.customer = f.Customer(t, "C4711", "Northwind Traders")
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, d.customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
		entry, _ := f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-10", "posting_date": "2026-04-10",
			"currency": "EUR", "reference": "AR-2026-118", "header_text": "Invoice AR-2026-118", "lines": [
			{"account_id": %q, "partner_id": %q, "amount": {"amount": "40.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-40.00", "currency": "EUR"}}]}`,
			f.DE, f.Account(t, "2000", "120000"), d.customer, f.Account(t, "2000", "400000")), "")
		d.invoice = fmt.Sprintf("2026:%s:1", apitest.String(t, entry, "id"))
		d.statement, d.receipt = postedReceipt(t, f, objects, "R1", "40,00")
		d.viewer = roleHolder(t, f, "viewer", permReadReceivables, "tenancy.org.read")
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// postedReceipt imports a statement of house bank MAIN, its reference
// ref, whose one line is a credit of the amount on 17 April from customer
// 4711, matches the line as an incoming payment and posts it: the receipt
// waits on the incoming payments clearing account. It returns the
// statement and the receipt's journal entry.
func postedReceipt(t *testing.T, f fixture.Env, objects blobstore.Dir, ref, amount string) (statement, receipt uuid.UUID) {
	t.Helper()
	statement = f.ImportStatement(t, objects, fixture.MT940(ref, "1", "0,00", "260416", amount, "260417",
		":61:2604170417C"+amount+"NTRFNONREF//"+ref+"\n:86:/NAME/CUSTOMER 4711/REMI/AR-2026-118\n"))[0]
	path := "/v1/bank-statements/" + statement.String()
	_, tag := f.Must(200, "GET", path, "", "")
	_, tag = f.Must(201, "POST", path+"/lines/1:match", `{"incoming": true, "reason": "Customer 4711 paid AR-2026-118."}`, tag)
	f.Must(200, "POST", path+"/lines/1:post", `{}`, tag)
	page, _ := f.Must(200, "GET", "/v1/unapplied-receipts?legal_entity_id="+f.DE.String(), "", "")
	for _, it := range apitest.List(t, page, "items") {
		if m := it.(map[string]any); m["bank_statement_id"] == statement.String() {
			return statement, uuid.MustParse(m["journal_entry_id"].(string))
		}
	}
	t.Fatalf("the receipt of statement %s: not among the unapplied receipts %v", ref, page)
	return statement, uuid.Nil
}

// arFormPath is the form applying the stack's receipt to customer
// C4711's items.
func (d *arReceiptData) arFormPath() string {
	return "/receipts/new?" + url.Values{"legal_entity_id": {d.f.DE.String()}, "receipt": {d.receipt.String()}, "receipt_date": {"2026-04-17"},
		"customer": {"C4711"}}.Encode()
}

// applyAs posts the new payment's form as the browser's person with the
// items given, on account when onAccount; it returns the answer.
func applyAs(b *browser, d *arReceiptData, onAccount bool, items ...string) response {
	b.s.t.Helper()
	form := formTo(b.get(d.arFormPath()).page(b.s.t), "/receipts/new")
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")}, "legal_entity_id": {d.f.DE.String()},
		"receipt": {d.receipt.String()}, "receipt_date": {"2026-04-17"}, "customer": {"C4711"}, "date": {"2026-04-18"}, "item": items}
	if onAccount {
		v.Set("on_account", "on")
	}
	return b.do(http.MethodPost, "/receipts/new", v)
}

// arSendForm posts the page's form to action with its hidden fields and
// the values given.
func arSendForm(b *browser, p page, action string, more url.Values) response {
	b.s.t.Helper()
	f := formTo(p, action)
	if f == nil {
		b.s.t.Fatalf("the form to %s: not on the page", action)
	}
	v := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}}
	if m := field(f, "if_match"); m != "" {
		v.Set("if_match", m)
	}
	for k, vs := range more {
		v[k] = vs
	}
	return b.do(http.MethodPost, action, v)
}

// TestArReceipts: against the real API, the person finds the receipt to
// apply with its statement line, opens the form from it and lists
// customer C4711's invoice; leaving the rest on account when the invoice
// takes it all is refused by the API, said with the choice kept; the
// invoice is paid and the payment's page says so, and the receipt is no
// longer to apply; the payment is reset and the receipt waits again; it
// is then left whole on the customer's account, and that credit pays the
// invoice through the payment's own form; the payment is not reset while
// that application holds. Each route calls only what its inventory lists.
func TestArReceipts(t *testing.T) {
	t.Parallel()
	s, d := arReceiptStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	empty := b.get("/receipts")
	status(t, "the list, empty", empty, http.StatusOK)
	holds(t, "the list, empty", empty.page(t).mainText(), "No incoming payment is applied yet.")
	inventoried(t, "GET /receipts", rec.take())

	waiting := b.get("/receipts/unapplied?legal_entity_id=" + d.f.DE.String())
	status(t, "the receipts to apply", waiting, http.StatusOK)
	inventoried(t, "GET /receipts/unapplied", rec.take())
	wp := waiting.page(t)
	holds(t, "the receipts to apply", wp.mainText(), "MAIN", "R1, line 1", "40.00 EUR", "Apply")
	if !linked(wp, statementPath(d.statement)) {
		t.Error("the receipt: got no link to its statement")
	}
	apply := "/receipts/new?" + url.Values{"legal_entity_id": {d.f.DE.String()}, "receipt": {d.receipt.String()}, "receipt_date": {"2026-04-17"}}.Encode()
	if !linked(wp, apply) {
		t.Fatalf("the receipt: got no link to %s", apply)
	}

	form := b.get(d.arFormPath())
	status(t, "the form", form, http.StatusOK)
	inventoried(t, "GET /receipts/new", rec.take())
	if offered, _ := itemBoxes(form.page(t)); len(offered) != 1 || offered[0] != d.invoice {
		t.Fatalf("the customer's items: got %v, want its invoice", offered)
	}
	rec.take()
	refused := applyAs(b, d, true, d.invoice)
	status(t, "nothing left on account", refused, http.StatusUnprocessableEntity)
	inventoried(t, "POST /receipts/new", rec.take())
	holds(t, "nothing left on account", refused.page(t).mainText(), "The receipt was not applied", "receivables.nothing_left_on_account")
	if _, ticked := itemBoxes(refused.page(t)); len(ticked) != 1 {
		t.Errorf("the choice after the refusal: got %v ticked, want the invoice kept", ticked)
	}

	paid := applyAs(b, d, false, d.invoice)
	if paid.status != http.StatusSeeOther || !strings.HasSuffix(paid.location(), "?done=applied") {
		t.Fatalf("applied: got %d to %q, want the payment's page", paid.status, paid.location())
	}
	rec.take()
	pp := b.get(paid.location())
	status(t, "the payment", pp, http.StatusOK)
	inventoried(t, "GET /receipts/{id}", rec.take())
	holds(t, "the payment", pp.page(t).mainText(), "The receipt is applied.", "C4711 Northwind Traders", "AR-2026-118", "40.00 EUR", "R1, line 1")
	holds(t, "the receipts to apply, after", b.get("/receipts/unapplied?legal_entity_id="+d.f.DE.String()).page(t).mainText(), "No receipt waits to be applied")
	rec.take()
	path := strings.TrimSuffix(paid.location(), "?done=applied")
	reset := arSendForm(b, pp.page(t), path+"/reset", url.Values{"comment": {"Applied to the wrong invoice."}})
	if reset.status != http.StatusSeeOther || reset.location() != path+"?done=reset" {
		t.Fatalf("reset: got %d to %q, want the payment's page", reset.status, reset.location())
	}
	inventoried(t, "POST /receipts/{id}/reset", rec.take())
	holds(t, "the reset payment", b.get(reset.location()).page(t).mainText(), "The payment is reset", "Applied to the wrong invoice.")

	onAccount := applyAs(b, d, true)
	if onAccount.status != http.StatusSeeOther {
		t.Fatalf("left on account: got %d, want the payment's page", onAccount.status)
	}
	second := strings.TrimSuffix(onAccount.location(), "?done=applied")
	sp := b.get(second).page(t)
	holds(t, "the credit on account", sp.mainText(), "Left on account 40.00 EUR", "Still open on account 40.00 EUR")
	rec.take()
	af := b.get(second + "/apply")
	status(t, "the credit's form", af, http.StatusOK)
	inventoried(t, "GET /receipts/{id}/apply", rec.take())
	applied := arSendForm(b, af.page(t), second+"/apply", url.Values{"item": {d.invoice}})
	if applied.status != http.StatusSeeOther {
		t.Fatalf("the credit applied: got %d, want the payment's page", applied.status)
	}
	inventoried(t, "POST /receipts/{id}/apply", rec.take())
	after := b.get(second).page(t)
	holds(t, "the credit applied", after.mainText(), "AR-2026-118")
	held := arSendForm(b, after, second+"/reset", url.Values{"comment": {"Wrong customer."}})
	status(t, "a reset while the credit is applied", held, http.StatusConflict)
	holds(t, "a reset while the credit is applied", held.page(t).mainText(), "The payment was not reset", "Undo those applications first.")
	holds(t, "the list", b.get("/receipts").page(t).mainText(), "Northwind Traders C4711 40.00 EUR Applied", "Reset")
}

// TestArReceiptsAsOthers: a person who may only read sees the lists and
// a payment without anything to do, and the form tells them they cannot
// apply; a person who may read nothing is told why on each page, and the
// row is not in their navigation.
func TestArReceiptsAsOthers(t *testing.T) {
	t.Parallel()
	s, d := arReceiptStack(t)
	viewer := s.as(d.viewer)
	waiting := viewer.get("/receipts/unapplied?legal_entity_id=" + d.f.DE.String())
	status(t, "the viewer's receipts", waiting, http.StatusOK)
	holds(t, "the viewer's receipts", waiting.page(t).mainText(), "40.00 EUR")
	if strings.Contains(waiting.body, `href="/receipts/new`) {
		t.Error("the viewer is offered the form")
	}
	barred := viewer.get(d.arFormPath())
	status(t, "the viewer's form", barred, http.StatusForbidden)
	holds(t, "the viewer's form", barred.page(t).mainText(), "You cannot apply incoming payments")
	outsider := s.as(d.outsider)
	for path, says := range map[string]string{"/receipts": "The incoming payments could not be shown", "/receipts/unapplied?legal_entity_id=" + d.f.DE.String(): "The receipts to apply could not be shown",
		d.arFormPath(): "You cannot apply incoming payments"} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), says)
		for _, a := range r.page(t).all("a", "erp-sidenav-item") {
			if attrOf(a, "href") == "/receipts" {
				t.Error("the outsider's navigation offers the incoming payments")
			}
		}
	}
}
