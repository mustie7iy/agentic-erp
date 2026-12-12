package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// arCustomer is the number of arInvoiceStack's customer.
const arCustomer = "BP70000001"

// arReceivables gives company 2000 the output tax code A1 (19%) on
// account 230000, the customer reconciliation account 120000 and the
// number ranges of the entries customer invoices, credit memos and debit
// memos post, as the receivables context's own tests set them up.
func arReceivables(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "230000", Name: "Output tax", Type: config.Liability},
		config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
	for _, y := range fixture.Years() {
		for _, dt := range []string{"journal_dr", "journal_dg", "journal_dd"} {
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: dt, FiscalYear: y, First: 100000, Last: 999999})
		}
	}
	de.TaxCodes = append(de.TaxCodes, config.TaxCode{Code: "A1", Description: "Output tax A1", Direction: config.TaxOutput,
		Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput, Account: "230000",
			Rates: []config.TaxRate{{RatePercent: "19", ValidFrom: "2026-01-01"}}}}})
}

// arInvoiceStack is the workspace in front of a configured tenant whose
// approver enters, posts and reverses customer documents in company 2000:
// a customer set up there on 120000 with the payment term NT30, as an
// approved partner change would.
func arInvoiceStack(t *testing.T) (*stack, fixture.Env) {
	t.Helper()
	var env fixture.Env
	s := newStack(t, stackOptions{extend: arReceivables, permissions: []string{permReadReceivables, permWriteArInvoices, permPostArInvoices,
		permReadEntries, permReadAccounts}, seed: func(f fixture.Env) {
		env = f
		id := uuid.Must(uuid.NewV7())
		pgtest.Exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
			VALUES ($1, $2, $3, 'organization', 'Northwind Traders', 'DE', 'active', $4, $4)`, f.Tenant.ID, id, arCustomer, f.Tenant.Human.ID)
		pgtest.Exec(t, `INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $2, 'customer', $3)`, f.Tenant.ID, id, f.Tenant.Human.ID)
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, id, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	}})
	return s, env
}

// arEnter posts the new document's form as the browser's person: the
// fields given over a fresh key and the form's token.
func arEnter(b *browser, fields url.Values) response {
	b.s.t.Helper()
	form := formTo(b.get(ui.NewArInvoicePath).page(b.s.t), ui.NewArInvoicePath)
	fields.Set("csrf_token", field(form, "csrf_token"))
	fields.Set("idempotency_key", field(form, "idempotency_key"))
	return b.do(http.MethodPost, ui.NewArInvoicePath, fields)
}

// arDocument is a document's form: company 2000's, of the customer on
// 20 March 2026 in EUR, one line of 1,000.00 on 400000 taxed by code.
func arDocument(f fixture.Env, kind, reference, code string) url.Values {
	return url.Values{"legal_entity_id": {f.DE.String()}, "kind": {kind}, "customer": {arCustomer}, "reference_number": {reference},
		"invoice_date": {"2026-03-20"}, "currency": {"EUR"}, "line_text": {"Consulting"}, "line_account": {"400000"}, "line_amount": {"1000.00"},
		"line_tax_code": {code}, "line_tax_jurisdiction": {""}}
}

// arAct posts the document page's form to its action segment with the
// fields given.
func arAct(b *browser, path, seg string, more url.Values) response {
	b.s.t.Helper()
	f := formTo(b.get(path).page(b.s.t), path+"/"+seg)
	if f == nil {
		b.s.t.Fatalf("the %s form: not on %s", seg, path)
	}
	v := url.Values{"csrf_token": {field(f, "csrf_token")}, "if_match": {field(f, "if_match")}, "idempotency_key": {field(f, "idempotency_key")}}
	for k, vs := range more {
		v[k] = vs
	}
	return b.do(http.MethodPost, path+"/"+seg, v)
}

// arDone is the document's page a done action redirected to.
func arDone(t *testing.T, name string, r response, done string) string {
	t.Helper()
	if r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), ui.ArInvoicesPath+"/") || !strings.HasSuffix(r.location(), "?done="+done) {
		t.Fatalf("%s: got %d to %q, want the document's page saying %s", name, r.status, r.location(), done)
	}
	return strings.TrimSuffix(r.location(), "?done="+done)
}

// TestArInvoices: against the real API, the list is empty until the
// person enters an invoice; a tax code the company does not have is
// refused by the API, said with the line kept; the invoice is entered
// as a draft with the tax the API calculated, posted, and offers a credit
// memo for it; the memo, entered from that link, is posted and reversed
// with its reason; the list shows both. Each route calls only what its
// inventory lists.
func TestArInvoices(t *testing.T) {
	t.Parallel()
	s, f := arInvoiceStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	empty := b.get(ui.ArInvoicesPath)
	status(t, "the list, empty", empty, http.StatusOK)
	holds(t, "the list, empty", empty.page(t).mainText(), "No customer invoices here")
	inventoried(t, "GET "+ui.ArInvoicesPath, rec.take())

	status(t, "the form", b.get(ui.NewArInvoicePath+"?legal_entity_id="+f.DE.String()), http.StatusOK)
	inventoried(t, "GET "+ui.NewArInvoicePath, rec.take())
	refused := arEnter(b, arDocument(f, "invoice", "", "ZZ"))
	status(t, "a tax code the company lacks", refused, http.StatusUnprocessableEntity)
	holds(t, "a tax code the company lacks", refused.page(t).mainText(), "The ERP refused the document", "Tax code ZZ")
	holds(t, "a tax code the company lacks", refused.body, `value="Consulting"`)
	inventoried(t, "POST "+ui.NewArInvoicePath, rec.take())

	invoice := arDone(t, "the invoice entered", arEnter(b, arDocument(f, "invoice", "", "A1")), "created")
	rec.take()
	draft := b.get(invoice)
	status(t, "the draft", draft, http.StatusOK)
	inventoried(t, "GET "+ui.ArInvoicesPath+"/{id}", rec.take())
	holds(t, "the draft", draft.page(t).mainText(), "Draft", "Northwind Traders", "Consulting", "1,000.00", "190.00", "1,190.00")
	rec.take()
	arDone(t, "the invoice posted", arAct(b, invoice, ui.ArInvoicePost, nil), "posted")
	inventoried(t, "POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoicePost, rec.take())
	posted := b.get(invoice).page(t)
	holds(t, "the posted invoice", posted.mainText(), "Posted", "NT30", "Its journal entry", "Enter a credit memo for this invoice")
	var memoForm string
	for _, a := range posted.all("a", "") {
		if href := attrOf(a, "href"); strings.HasPrefix(href, ui.NewArInvoicePath+"?") {
			memoForm = href
		}
	}
	mf := b.get(memoForm).page(t)
	reference := field(formTo(mf, ui.NewArInvoicePath), "reference_number")
	if reference == "" {
		t.Fatalf("the credit memo's form from %q: got no invoice credited, want the posted invoice's number", memoForm)
	}

	memo := arDone(t, "the memo entered", arEnter(b, arDocument(f, "credit_memo", reference, "A1")), "created")
	arDone(t, "the memo posted", arAct(b, memo, ui.ArInvoicePost, nil), "posted")
	rec.take()
	arDone(t, "the memo reversed", arAct(b, memo, ui.ArInvoiceReverse, url.Values{"comment": {"Entered twice"}}), "reversed")
	inventoried(t, "POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceReverse, rec.take())
	holds(t, "the reversed memo", b.get(memo).page(t).mainText(), "Credit memo", "Reversed", "Entered twice", "Its reversal entry", reference)
	holds(t, "the list", b.get(ui.ArInvoicesPath+"?legal_entity_id="+f.DE.String()).page(t).mainText(), "Credit memo", "Reversed", "Invoice", "Posted")
}
