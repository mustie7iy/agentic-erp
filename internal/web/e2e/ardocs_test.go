package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The receivables documents of lane scrcoll against the real API: a
// tenant whose approver bills, receives and refunds in company 2000, its
// documents made through the API: customer C4711's posted invoices and
// credit memos, a draft, down payments in each status, a refund, receipts
// waiting, a payment whose credit on account was applied, and a credit
// memo request posted of a billed sales order.

// arDocPerms are what the approver may do in receivables and sales.
var arDocPerms = []string{"tenancy.org.read", "partner.supplier.read", "receivables.invoice.read", "receivables.invoice.write", "receivables.invoice.post",
	"receivables.payment.apply", "receivables.down_payment.request", "receivables.refund.request", "ledger.entry.read", "ledger.entry.post",
	"ledger.account.read", "sales.order.read", "sales.billing.read", "sales.billing.write", "sales.billing.post", "sales.credit_memo_request.read",
	"sales.credit_memo_request.write", "sales.credit_memo_request.approve", "collections.dispute.read"}

// withArDocs is withReceivables with the entries customer documents post,
// the customer down payments' account 260000 and the numbers down
// payments and refunds take.
func withArDocs(doc *config.Config) {
	withReceivables(doc)
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "260000", Name: "Down payments received", Type: config.Liability,
		CustomerReconciliation: true})
	de.AccountDetermination.CustomerDownPayment = "260000"
	for i, y := range fixture.Years() {
		first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
		doc.NumberRanges = append(doc.NumberRanges,
			config.NumberRange{Company: "2000", DocumentType: "journal_dr", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999},
			config.NumberRange{Company: "2000", DocumentType: "customer_down_payment", FiscalYear: y, Prefix: "AD", First: first, Last: first + 99999},
			config.NumberRange{Company: "2000", DocumentType: "customer_refund", FiscalYear: y, Prefix: "RF", First: first, Last: first + 99999})
	}
}

// arDocs is the stack and its documents' ids.
type arDocs struct {
	stack
	f                                         fixture.Env
	customer                                  uuid.UUID
	invoice, draft, memo, refundMemo          string // posted invoice, draft, credit memos (one for the request, one for the memo's refund)
	memoItem                                  string // the first credit memo's item, as the refund's form values it
	requested, cancelled, received, reversing string // down payments
	refund                                    string // requested
	receipt                                   string // a receipt waiting, for the requested down payment
	payment, paymentNumber                    string // a payment whose credit on account was applied once
	creditRequest                             string // a credit memo request posted, its number
	creditRequestID                           string
	creditMemoNumber                          string // the request's credit memo, the reference its refund takes
	invoiceEntry, memoEntry                   string
}

func newArDocs(t *testing.T) arDocs {
	t.Helper()
	f := fixture.NewWith(t, nil, withArDocs, append(arDocPerms, fixture.StatementPermissions...)...)
	objects := blobstore.Dir{Root: t.TempDir()}
	s := arDocs{f: f, customer: f.Customer(t, "C4711", "Northwind Traders")}
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, s.customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	s.documents(t)
	receipts := s.receipts(t, objects, 4)
	s.receipt = receipts[0]
	s.downPayments(t, receipts[1], receipts[2])
	s.applied(t, receipts[3])
	s.creditRequested(t)
	s.stack = stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = objects })
	return s
}

// enter enters a customer document of the kind of EUR net, posted when
// post, and returns it.
func (s *arDocs) enter(t *testing.T, kind, net string, post bool) map[string]any {
	t.Helper()
	doc, tag := s.f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "kind": %q,
		"invoice_date": "2026-04-01", "currency": "EUR", "items": [{"description": "Consulting", "account_id": %q,
		"net_amount": {"amount": %q, "currency": "EUR"}}]}`, s.f.DE, s.customer, kind, s.f.Account(t, "2000", "400000"), net), "")
	if post {
		doc, _ = s.f.Must(200, "POST", "/v1/customer-invoices/"+doc["id"].(string)+":post", `{"posting_date": "2026-04-01"}`, tag)
	}
	return doc
}

// itemOf is the customer's line of a posted document's entry, as a form
// values it.
func (s *arDocs) itemOf(t *testing.T, entry string) string {
	t.Helper()
	var year, line int
	pgtest.Scan(t, `SELECT fiscal_year, line_no FROM ledger.journal_line WHERE tenant_id = $1 AND journal_entry_id = $2 AND partner_id = $3`,
		[]any{s.f.Tenant.ID, entry, s.customer}, &year, &line)
	return fmt.Sprintf("%d:%s:%d", year, entry, line)
}

// documents makes the customer documents: an invoice of 40.00 posted,
// one of 25.00 left a draft, and two credit memos of 10.00 posted, the
// second refunded by a refund requested.
func (s *arDocs) documents(t *testing.T) {
	t.Helper()
	inv := s.enter(t, "invoice", "40.00", true)
	s.invoice, s.invoiceEntry = inv["id"].(string), inv["journal_entry_id"].(string)
	s.draft = s.enter(t, "invoice", "25.00", false)["id"].(string)
	memo := s.enter(t, "credit_memo", "10.00", true)
	s.memo, s.memoEntry = memo["id"].(string), memo["journal_entry_id"].(string)
	s.memoItem = s.itemOf(t, s.memoEntry)
	refunded := s.enter(t, "credit_memo", "10.00", true)
	ref := strings.Split(s.itemOf(t, refunded["journal_entry_id"].(string)), ":")
	r, _ := s.f.Must(201, "POST", "/v1/customer-refunds", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
		"items": [{"fiscal_year": %s, "journal_entry_id": %q, "line_no": %s}]}`, s.f.DE, s.customer, ref[0], ref[1], ref[2]), "")
	s.refund = r["id"].(string)
	s.refundMemo = s.enter(t, "credit_memo", "10.00", true)["id"].(string)
}

// receipts imports n statements of a line of EUR 40.00 each, posted as
// incoming, and returns their receipts waiting.
func (s *arDocs) receipts(t *testing.T, objects blobstore.Dir, n int) []string {
	t.Helper()
	var out []string
	for i := range n {
		ref := fmt.Sprintf("R%d", i+1)
		opening, closing := fmt.Sprintf("%d,00", 40*i), fmt.Sprintf("%d,00", 40*(i+1))
		statement := s.f.ImportStatement(t, objects, fixture.MT940(ref, fmt.Sprint(i+1), opening, "260416", closing, "260417",
			":61:2604170417C40,00NTRFNONREF//"+ref+"\n:86:/NAME/CUSTOMER 4711/REMI/ADVANCE\n"))[0]
		path := "/v1/bank-statements/" + statement.String()
		_, tag := s.f.Must(200, "GET", path, "", "")
		_, tag = s.f.Must(201, "POST", path+"/lines/1:match", `{"incoming": true, "reason": "Customer 4711 paid."}`, tag)
		s.f.Must(200, "POST", path+"/lines/1:post", `{}`, tag)
		page, _ := s.f.Must(200, "GET", "/v1/unapplied-receipts?legal_entity_id="+s.f.DE.String(), "", "")
		for _, it := range apitest.List(t, page, "items") {
			if m := it.(map[string]any); m["bank_statement_id"] == statement.String() {
				out = append(out, m["journal_entry_id"].(string))
			}
		}
	}
	if len(out) != n {
		t.Fatalf("the receipts waiting: got %d, want %d", len(out), n)
	}
	return out
}

// downPayments requests four down payments of EUR 40.00: one left
// requested, one to cancel, one received with the first receipt (to
// clear) and one with the second (to reverse).
func (s *arDocs) downPayments(t *testing.T, first, second string) {
	t.Helper()
	request := func() (string, string) {
		dp, tag := s.f.Must(201, "POST", "/v1/customer-down-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
			"amount": {"amount": "40.00", "currency": "EUR"}, "due_date": "2026-04-15"}`, s.f.DE, s.customer), "")
		return dp["id"].(string), tag
	}
	s.requested, _ = request()
	s.cancelled, _ = request()
	for _, r := range []struct {
		id      *string
		receipt string
	}{{&s.received, first}, {&s.reversing, second}} {
		id, tag := request()
		s.f.Must(200, "POST", "/v1/customer-down-payments/"+id+":receive", fmt.Sprintf(`{"receipt_journal_entry_id": %q, "posting_date": "2026-04-17"}`,
			r.receipt), tag)
		*r.id = id
	}
}

// applied applies the receipt left on account by a payment to an invoice
// of EUR 40.00 posted as a journal entry, dated today (the payment
// posts today, and a clearing is never dated before its items).
func (s *arDocs) applied(t *testing.T, receipt string) {
	t.Helper()
	made, tag := s.f.Must(201, "POST", "/v1/incoming-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "receipt_journal_entry_id": %q,
		"on_account": true, "items": []}`, s.f.DE, s.customer, receipt), "")
	s.payment, s.paymentNumber = made["id"].(string), made["document_number"].(string)
	e, _ := s.f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-10", "posting_date": "2026-04-10",
		"currency": "EUR", "reference": "AR-2026-120", "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": "40.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-40.00", "currency": "EUR"}}]}`, s.f.DE, s.f.Account(t, "2000", "120000"), s.customer,
		s.f.Account(t, "2000", "400000")), "")
	s.f.Must(201, "POST", "/v1/incoming-payments/"+s.payment+"/applications", fmt.Sprintf(`{"items": [{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1}]}`, apitest.String(t, e, "id")), tag)
}

// creditRequested bills a delivered sales order of the customer and posts
// a credit memo request of EUR 5.00 of it, which posts its credit memo.
func (s *arDocs) creditRequested(t *testing.T) {
	t.Helper()
	order := s.f.SalesOrder(t, s.f.DE, s.customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Net: 2000, Quantity: "1"})
	doc, tag := s.f.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q, "billing_date": "2026-03-20"}`, order), "")
	s.f.Must(200, "POST", "/v1/billing-documents/"+doc["id"].(string)+":post", `{"posting_date": "2026-03-20"}`, tag)
	r, _ := s.f.Must(201, "POST", "/v1/credit-memo-requests", fmt.Sprintf(`{"billing_document_id": %q, "reason": "Goodwill",
		"items": [{"billing_item_no": 1, "net_amount": {"amount": "5.00", "currency": "EUR"}}]}`, doc["id"]), "")
	id := r["id"].(string)
	s.f.Must(200, "POST", "/v1/credit-memo-requests/"+id+":release", "", `"1"`)
	posted, _ := s.f.Must(200, "POST", "/v1/credit-memo-requests/"+id+":post", `{"posting_date": "2026-03-25"}`, `"2"`)
	s.creditRequest, s.creditRequestID, s.creditMemoNumber = posted["document_number"].(string), id, fmt.Sprint(posted["customer_invoice_number"])
}

// checkArDocPages checks the documents' lists and pages, the request
// forms and the pages lane scrcoll added decisions to, in the languages
// at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkArDocPages(t *testing.T, s arDocs, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	de := "?legal_entity_id=" + s.f.DE.String()
	paths := []string{"/customer-down-payments", "/customer-down-payments/" + s.requested, "/customer-down-payments/" + s.received,
		"/customer-down-payments/new" + de, "/customer-refunds", "/customer-refunds/" + s.refund, "/customer-refunds/new" + de + "&customer=C4711",
		"/credit-memo-refunds/new" + de, "/bad-debt-reliefs", "/customer-invoices/" + s.memo, "/customer-invoices/" + s.draft + "/edit",
		"/receipts/" + s.payment}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestArDocsInTheBrowser: the receivables documents in English and
// French.
func TestArDocsInTheBrowser(t *testing.T) {
	checkArDocPages(t, newArDocs(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestArDocsInPseudoLocalesInTheBrowser: the receivables documents in
// both pseudo-locales.
func TestArDocsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkArDocPages(t, newArDocs(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// arHeld is a document as the API holds it: the fields named, an amount
// by its figure, in order.
func arHeld(t *testing.T, s arDocs, path string, fields ...string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, path)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		v := body[f]
		if m, ok := v.(map[string]any); ok {
			v = m["amount"]
		}
		out = append(out, fmt.Sprint(v))
	}
	return strings.Join(out, " ")
}

// arAll is the customer's documents of a list as the API holds them, those
// whose field is value: the fields named of each, in the API's order.
func arAll(t *testing.T, s arDocs, list, field, value string, fields ...string) string {
	t.Helper()
	var out []string
	for _, d := range apiItems(t, s.stack, s.ten.Human, list+"?page_size=100&customer_id="+s.customer.String()) {
		v := d[field]
		if m, isMoney := v.(map[string]any); isMoney {
			v = m["amount"]
		}
		if fmt.Sprint(v) == value {
			out = append(out, arHeld(t, s, list+"/"+fmt.Sprint(d["id"]), fields...))
		}
	}
	return strings.Join(out, ",")
}

// downPaymentHeld is a down payment's status and its clearings in force.
func downPaymentHeld(t *testing.T, s arDocs, id string) string {
	t.Helper()
	_, body := apiRead(t, s.stack, s.ten.Human, "/v1/customer-down-payments/"+id)
	active := 0
	clearings, _ := body["clearings"].([]any) // a down payment never cleared holds none
	for _, c := range clearings {
		if m, _ := c.(map[string]any); m["status"] == "active" {
			active++
		}
	}
	return fmt.Sprintf("%v %d", body["status"], active)
}

// TestRoundTripsOfArDocs: a down payment requested (refused first for an
// amount that is none), received (a posting date that is none), cleared
// against the invoice (an amount that is none), its clearing reversed,
// another reversed and another cancelled (no reason); a refund of the
// credit memo requested (a reference too long), another cancelled (no
// reason); a credit memo refunded from its page (a reference too long)
// and a credit memo request's (a number that names none); the draft
// changed (an amount that is none); the payment's application undone (no
// reason).
func TestRoundTripsOfArDocs(t *testing.T) {
	endToEnd(t)
	s := newArDocs(t)
	v := visiting(t, s.stack)
	// The due date's fiscal year must be open: the fixture's periods are
	// of 2026, so a date fixed in it, not one counted from today.
	de, day, due := s.f.DE.String(), daysFromNow(0), "2026-04-22"
	dp := func(id string) string { return "/customer-down-payments/" + id }
	roundTrip(t, v, trip{route: "POST /customer-down-payments/new", page: dp("new") + "?legal_entity_id=" + de, form: "coll-form",
		wrong: map[string]string{"customer": "C4711", "amount": "lots", "currency": "EUR", "due_date": due}, field: "amount",
		right: map[string]string{"amount": "40.00"},
		read: func(t *testing.T) string {
			t.Helper()
			return arAll(t, s, "/v1/customer-down-payments", "due_date", due, "status", "amount")
		},
		want: "requested 40.00", done: "It is requested.", shown: []string{"40.00", due}, list: "/customer-down-payments?status=requested", listed: []string{due}})
	roundTrip(t, v, trip{route: "POST /customer-down-payments/{id}/receive", page: dp(s.requested), form: "ar-receive",
		wrong: map[string]string{"receipt": s.receipt, "posting_date": "soon"}, field: "posting_date", right: map[string]string{"posting_date": day},
		read: func(t *testing.T) string {
			t.Helper()
			return arHeld(t, s, "/v1"+dp(s.requested), "status", "receipt_journal_entry_id")
		},
		want: "received " + s.receipt, done: "The receipt is applied as the down payment.", shown: []string{"Received"},
		list: "/customer-down-payments?status=received"})
	roundTrip(t, v, trip{route: "POST /customer-down-payments/{id}/clear", page: dp(s.received), form: "ar-clear",
		wrong: map[string]string{"invoice": s.invoice, "amount": "lots"}, field: "amount", right: map[string]string{"amount": "40.00"},
		read: func(t *testing.T) string { t.Helper(); return downPaymentHeld(t, s, s.received) },
		want: "cleared 1", done: "The down payment is cleared against the invoice.", shown: []string{"Cleared", "In force"},
		list: "/customer-down-payments?status=cleared", listed: []string{"Cleared"}})
	roundTrip(t, v, trip{route: "POST /customer-down-payments/{id}/reverse-clearing", page: dp(s.received), form: "ar-reverse-clearing",
		read: func(t *testing.T) string { t.Helper(); return downPaymentHeld(t, s, s.received) },
		want: "received 0", done: "The clearing is reversed.", shown: []string{"Received", "Reversed"}, list: "/customer-down-payments?status=received",
		listed: []string{"Received"}})
	reason := func(id, path, field string) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return arHeld(t, s, "/v1"+path, "status", field) }
	}
	roundTrip(t, v, trip{route: "POST /customer-down-payments/{id}/reverse", page: dp(s.reversing), form: "ar-reverse",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "Paid to the wrong company"},
		read: reason(s.reversing, dp(s.reversing), "reversal_reason"), want: "reversed Paid to the wrong company", done: "The down payment is reversed.",
		shown: []string{"Paid to the wrong company"}, list: "/customer-down-payments?status=reversed", listed: []string{"Reversed"}})
	roundTrip(t, v, trip{route: "POST /customer-down-payments/{id}/cancel", page: dp(s.cancelled), form: "ar-cancel",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "Not needed any more"},
		read: reason(s.cancelled, dp(s.cancelled), "cancel_reason"), want: "cancelled Not needed any more", done: "It is cancelled.",
		shown: []string{"Not needed any more"}, list: "/customer-down-payments?status=cancelled", listed: []string{"Cancelled"}})

	refund := "/customer-refunds/" + s.refund
	roundTrip(t, v, trip{route: "POST /customer-refunds/{id}/cancel", page: refund, form: "ar-cancel",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "The customer buys again"},
		read: reason(s.refund, refund, "cancel_reason"), want: "cancelled The customer buys again", done: "It is cancelled.",
		shown: []string{"The customer buys again"}, list: "/customer-refunds?status=cancelled", listed: []string{"Cancelled"}})
	refunds := func(field, value string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return arAll(t, s, "/v1/customer-refunds", field, value, "status", "amount", "reference")
		}
	}
	long := strings.Repeat("x", 41)
	roundTrip(t, v, trip{route: "POST /customer-refunds/new", page: "/customer-refunds/new?legal_entity_id=" + de + "&customer=C4711", form: "coll-form",
		wrong: map[string]string{"item": s.memoItem, "reference": long}, field: "reference", right: map[string]string{"reference": "Overpaid"},
		read: refunds("reference", "Overpaid"), want: "requested 10.00 Overpaid", done: "It is requested.", shown: []string{"Overpaid", "10.00"},
		list: "/customer-refunds?status=requested", listed: []string{"10.00"}})
	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/refund", page: "/customer-invoices/" + s.refundMemo, form: "ar-refund",
		wrong: map[string]string{"reference": long}, field: "reference", right: map[string]string{"reference": "Memo refund"},
		read: refunds("reference", "Memo refund"), want: "requested 10.00 Memo refund", done: "It is requested.", shown: []string{"Memo refund"},
		list: "/customer-refunds?status=requested", listed: []string{"10.00"}})
	roundTrip(t, v, trip{route: "POST /credit-memo-refunds/new", page: "/credit-memo-refunds/new?legal_entity_id=" + de, form: "coll-form",
		wrong: map[string]string{"request": "CMR-NONE"}, field: "request", right: map[string]string{"request": s.creditRequest},
		read: refunds("amount", "5.00"), want: "requested 5.00 " + s.creditMemoNumber, done: "It is requested.", shown: []string{"5.00"},
		list: "/customer-refunds?status=requested", listed: []string{"5.00"}})

	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/edit", page: "/customer-invoices/" + s.draft + "/edit", form: "arinvoice-form",
		press: "arinvoice-send-form", wrong: map[string]string{"line_amount": "ten"}, field: "line_amount", right: map[string]string{"line_amount": "30.00"},
		read: func(t *testing.T) string {
			t.Helper()
			return arHeld(t, s, "/v1/customer-invoices/"+s.draft, "status", "net_amount")
		},
		want: "draft 30.00", done: "The draft is changed.", shown: []string{"30.00"}, list: "/customer-invoices?status=draft"})

	undone := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/incoming-payments/"+s.payment)
		var out []string
		apps, _ := body["applications"].([]any) // a payment without applications holds none
		for _, a := range apps {
			m, _ := a.(map[string]any)
			r, _ := m["reset"].(map[string]any) // an application in force holds none
			out = append(out, fmt.Sprint(m["application_no"], " ", r["reason"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /receipts/{id}/applications/{no}/reset", page: "/receipts/" + s.payment, form: "arreceipt-undo",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Applied to the wrong invoice"},
		read: undone, want: "1 Applied to the wrong invoice", done: "The application is undone.", shown: []string{"Reset"},
		list: "/receipts", listed: []string{s.paymentNumber}})
}

// arRelief is the stack of a tenant whose approver claims a bad debt's
// GST back in Canada (ADR-0049 As built, bad debt relief): company 3000,
// Maple Inc (CAD), selling with GO5, GST at 5%, its adjustment code GA
// (input GST, the GST34's line 107), and customer C4711's invoice of CAD
// 105.00 posted in March, of which a dispute case wrote 60.00 off in
// April (company 2000, German, has no relief to claim).
type arRelief struct {
	stack
	f       fixture.Env
	invoice string
}

// withMaple is company 3000 as company 2000 with its customer account,
// its payment differences and exchange differences accounts, its
// customer documents' number ranges, GO5 and GA, and its GST34
// registration on the Canadian pack.
func withMaple(doc *config.Config) {
	c := *doc.Company("2000")
	c.Code, c.Name, c.Currency, c.Country = fixture.MapleCompany.Code, fixture.MapleCompany.Name, "CAD", "CA"
	c.ChartOfAccounts = slices.Clone(c.ChartOfAccounts)
	for _, a := range []config.Account{{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true},
		{Number: "230000", Name: "Output tax", Type: config.Liability}, {Number: "140000", Name: "Input tax", Type: config.Asset},
		{Number: "680000", Name: "Payment differences", Type: config.Expense}, {Number: "420000", Name: "Exchange gains", Type: config.Revenue},
		{Number: "630000", Name: "Exchange losses", Type: config.Expense}} {
		if !slices.ContainsFunc(c.ChartOfAccounts, func(have config.Account) bool { return have.Number == a.Number }) {
			c.ChartOfAccounts = append(c.ChartOfAccounts, a)
		}
	}
	c.AccountDetermination.PaymentDifferenceExpense = "680000"
	c.AccountDetermination.FXGain, c.AccountDetermination.FXLoss = "420000", "630000"
	gst := func(code, direction, kind, account, rate string) config.TaxCode {
		key := config.KeyOutput
		if direction == config.TaxInput {
			key = config.KeyInput
		}
		return config.TaxCode{Code: code, Description: code, Direction: direction, Kind: kind, Components: []config.TaxComponent{{Key: "gst",
			Jurisdiction: "CA", AccountKey: key, Account: account, Rates: []config.TaxRate{{RatePercent: rate, ValidFrom: "2026-01-01"}}}}}
	}
	c.TaxCodes = append(slices.Clone(c.TaxCodes), gst("GO5", config.TaxOutput, "", "230000", "5"), gst("GA", config.TaxInput, config.TaxAdjustment, "140000", "0"))
	c.TaxRegistrations = []config.TaxRegistration{{Code: "GSTHST", Authority: "CRA", Number: "123456782 RT 0001", ReturnType: "GST34",
		Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01"}}
	doc.Packs = append(doc.Packs, config.PackAdoption{Company: c.Code, Country: "CA", Version: "2026.12", AppliedOn: "2026-01-01"})
	for _, y := range fixture.Years() {
		for _, kind := range []string{"journal_dr", "journal_dz", "journal_dg"} {
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: c.Code, DocumentType: kind, FiscalYear: y, First: 100000, Last: 999999})
		}
	}
	doc.Companies = append(doc.Companies, c)
}

func newArRelief(t *testing.T) arRelief {
	t.Helper()
	f := fixture.NewWith(t, []fixture.Company{fixture.MapleCompany}, withMaple, "tenancy.org.read", "partner.supplier.read", "receivables.invoice.read",
		"receivables.invoice.write", "receivables.invoice.post", "ledger.entry.read", "collections.dispute.read", "collections.dispute.write",
		"collections.dispute.resolve", "tax.registration.read")
	var le uuid.UUID
	pgtest.Scan(t, `SELECT id FROM tenancy.legal_entity WHERE tenant_id = $1 AND code = '3000'`, []any{f.Tenant.ID}, &le)
	// The group currency is EUR: a CAD posting is translated at this rate.
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'CAD', 'EUR', '2026-01-01', 0.25, 'test', $2)`, f.Tenant.ID, f.Tenant.Human.ID)
	customer := f.Customer(t, "C4711", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, le, f.Account(t, "3000", "120000"), f.Tenant.Human.ID)
	inv, tag := f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "invoice_date": "2026-03-10",
		"currency": "CAD", "items": [{"account_id": %q, "net_amount": {"amount": "100.00", "currency": "CAD"}, "tax_code": "GO5"}]}`,
		le, customer, f.Account(t, "3000", "400000")), "")
	posted, _ := f.Must(200, "POST", "/v1/customer-invoices/"+inv["id"].(string)+":post", `{"posting_date": "2026-03-10"}`, tag)
	c, ctag := f.Must(201, "POST", "/v1/dispute-cases", fmt.Sprintf(`{"legal_entity_id": %q, "items": [{"fiscal_year": 2026, "journal_entry_id": "%v",
		"line_no": 1, "disputed_amount": {"amount": "60.00", "currency": "CAD"}}], "reason": "The customer is insolvent"}`, le, posted["journal_entry_id"]), "")
	f.Must(200, "POST", "/v1/dispute-cases/"+c["id"].(string)+":resolve", `{"resolution": "write_off", "reason": "Uncollectable",
		"posting_date": "2026-04-15"}`, ctag)
	return arRelief{f: f, invoice: inv["id"].(string), stack: stackFor(t, f.Tenant, f.Approver)}
}

// TestArReliefInTheBrowser: the written-off invoice's page with its
// relief's form, in English and in Arabic's pseudo-locale.
func TestArReliefInTheBrowser(t *testing.T) {
	s := newArRelief(t)
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	for _, l := range []lang{{"", "en", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			path := "/customer-invoices/" + s.invoice
			t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
				checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
			})
		}
	}
}

// TestRoundTripsOfABadDebtRelief: the written-off invoice's GST claimed
// back from its page (refused first without a tax code).
func TestRoundTripsOfABadDebtRelief(t *testing.T) {
	endToEnd(t)
	s := newArRelief(t)
	v := visiting(t, s.stack)
	reliefs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/bad-debt-reliefs?customer_invoice_id="+s.invoice) {
			w, _ := r["written_off_amount"].(map[string]any) // every relief holds it
			x, _ := r["tax_amount"].(map[string]any)         // every relief holds it
			out = append(out, fmt.Sprint(r["tax_code"], " ", w["amount"], " ", x["amount"]))
		}
		return strings.Join(out, ",")
	}
	writeOff := ""
	for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/dispute-cases?status=accepted") {
		writeOff = fmt.Sprint(c["write_off_journal_entry_id"])
	}
	roundTrip(t, v, trip{route: "POST /customer-invoices/{id}/bad-debt-relief", page: "/customer-invoices/" + s.invoice, form: "ar-bad-debt-relief",
		wrong: map[string]string{"write_off": writeOff, "tax_code": ""}, field: "tax_code", right: map[string]string{"tax_code": "GA"},
		read: reliefs, want: "GA 60.00 2.86", done: "The relief is posted.", shown: []string{"GA", "60.00", "2.86"},
		list: "/bad-debt-reliefs?customer_invoice_id=" + s.invoice, listed: []string{"60.00", "2.86"}})
}
