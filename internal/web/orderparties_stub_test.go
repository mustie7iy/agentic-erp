package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The bill-to party and the payer of a sales order and its documents
// (V251, lane scrdun), from a stub behind the real sign-in: what the form
// sends, what each page names, and whose credit an order is checked
// against.

// TestOrderEntryPartiesStubbed: a new order's bill-to party and payer are
// typed as its customer is and sent by their ids; left empty, the order
// sent names neither, so the API names them; one nobody has is said on
// its field and nothing is sent; the API's refusal of a party is said
// beside the party's field with what was typed kept; an order's change
// names both parties as kept.
func TestOrderEntryPartiesStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	billTo, payer := uuid.New(), uuid.New()
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldCurrency: "EUR", ui.FieldOrderEntryBillTo: billTo.String(), ui.FieldOrderEntryPayer: payer.String()}
	service := map[string]string{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2",
		ui.FieldOrderEntryUnit: "H", ui.FieldOrderEntryPrice: "90.00", ui.FieldOrderEntryAccount: "400000"}
	f := b.get(ui.NewSalesOrderPath).page(t)
	holds(t, "the new form", f.mainText(), "Bill-to party", "Payer", "The payer's credit limit is the one checked.")
	if v := formValues(f.form(ui.NewSalesOrderPath)); v.Get(ui.FieldOrderEntryBillTo) != "" || v.Get(ui.FieldOrderEntryPayer) != "" {
		t.Errorf("the new form's parties: got %q and %q, want both empty (the API names them)", v.Get(ui.FieldOrderEntryBillTo),
			v.Get(ui.FieldOrderEntryPayer))
	}
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service)); r.status != http.StatusSeeOther {
		t.Fatalf("the order with its parties: got %d, want it saved: %s", r.status, r.body)
	}
	sent := o.sentJSON(t, "POST /v1/sales-orders")
	if sent["bill_to_id"] != billTo.String() || sent["payer_id"] != payer.String() {
		t.Errorf("the order sent: got bill-to %v and payer %v, want %s and %s", sent["bill_to_id"], sent["payer_id"], billTo, payer)
	}
	delete(header, ui.FieldOrderEntryBillTo)
	delete(header, ui.FieldOrderEntryPayer)
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service)); r.status != http.StatusSeeOther {
		t.Fatalf("the order without parties: got %d, want it saved", r.status)
	}
	sent = o.sentJSON(t, "POST /v1/sales-orders")
	if _, named := sent["bill_to_id"]; named {
		t.Errorf("an order with no bill-to party typed: sent %v, want none (the API's default)", sent["bill_to_id"])
	}
	if _, named := sent["payer_id"]; named {
		t.Errorf("an order with no payer typed: sent %v, want none (the API's default)", sent["payer_id"])
	}

	header[ui.FieldOrderEntryBillTo], header[ui.FieldOrderEntryPayer] = billTo.String(), "BP9"
	o.routes["POST /v1/sales-orders"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"request.validation_failed",
		"errors":[{"field":"payer_id","code":"not_a_party","message":"not a payer of the customer"}]}`)
	refused := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service))
	status(t, "a payer that is none of the customer's", refused, http.StatusUnprocessableEntity)
	rp := refused.page(t)
	holds(t, "a payer that is none of the customer's", rp.mainText(), "The order was not saved",
		"The ERP did not take the order's bill-to party or payer.", "This customer is not one the order's customer's sales data in the company name")
	if v := formValues(rp.form(ui.NewSalesOrderPath)); v.Get(ui.FieldOrderEntryPayer) != "BP9" || v.Get(ui.FieldOrderEntryBillTo) != billTo.String() {
		t.Errorf("the parties typed: got %q and %q, want them kept", v.Get(ui.FieldOrderEntryPayer), v.Get(ui.FieldOrderEntryBillTo))
	}
	before := len(o.sent)
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	header[ui.FieldOrderEntryCustomer] = o.customer.String()
	unknown := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service))
	status(t, "a payer nobody has", unknown, http.StatusUnprocessableEntity)
	holds(t, "a payer nobody has", unknown.page(t).mainText(), "No customer has this number or a name that begins so.")
	if len(o.sent) != before {
		t.Error("a payer nobody has: the order was sent")
	}

	o.gives(t, o.stubSalesOrder("draft"))
	edit := b.get(ui.SalesOrderEditPath(o.order.String())).page(t)
	holds(t, "the order's change", edit.mainText(), "Bill-to party BP1 Northwind", "Payer BP9 Parent Corp")
	if v := formValues(edit.form(ui.SalesOrderEditPath(o.order.String()))); v.Has(ui.FieldOrderEntryPayer) || v.Has(ui.FieldOrderEntryBillTo) {
		t.Error("the order's change: offers its parties, which the API keeps as created")
	}
}

// TestSalesOrderPartiesStubbed: an order names its bill-to party and its
// payer, by id where the API gives no number or name; a blocked order's
// exposure is asked for its payer, named on it, and the limit linked is
// the payer's; the credit blocks name each order's payer and link its
// limit, the customer's where the API names none.
func TestSalesOrderPartiesStubbed(t *testing.T) {
	ss, b, _ := newSalesStub(t, salesEveryone...)
	billTo, payer := uuid.New(), uuid.New()
	ss.mu.Lock()
	ss.order.BillTo = gen.SalesOrderParty{PartnerID: billTo, PartnerNumber: "C8", PartnerName: "Contoso Billing"}
	ss.order.Payer = gen.SalesOrderParty{PartnerID: payer}
	ss.mu.Unlock()
	r := b.get(salesOrderPath(ss.id))
	status(t, "the order", r, http.StatusOK)
	holds(t, "the order", r.page(t).mainText(), "Bill-to party C8 Contoso Billing", "Payer "+payer.String(), "The payer's credit exposure")
	if !asked(ss.st, "customer_id", payer.String()) {
		t.Error("the exposure: not asked for the order's payer")
	}
	if !strings.Contains(r.body, `href="/customers/`+payer.String()+`/credit-limit"`) ||
		strings.Contains(r.body, `href="/customers/`+ss.customer.String()+`/credit-limit"`) {
		t.Error("the credit limit linked: want the payer's, not the customer's")
	}

	other := uuid.New()
	row := func(order string, payerID gen.OptUUID, number, name gen.OptString) gen.CreditBlockedSalesOrder {
		return gen.CreditBlockedSalesOrder{SalesOrderID: uuid.New(), DocumentNumber: order, Version: 1, OrderDate: salesDay, CustomerID: ss.customer,
			CustomerNumber: "C1", CustomerName: "Contoso", PayerID: payerID, PayerNumber: number, PayerName: name, BlockedAt: salesDay,
			BlockedOn: salesDay, AgeDays: 1}
	}
	worklist := gen.CreditBlockWorklist{Currency: "EUR", Today: salesDay, TimeZone: "Europe/Berlin", Items: []gen.CreditBlockedSalesOrder{
		row("SO7", gen.NewOptUUID(payer), gen.NewOptString("C9"), gen.NewOptString("Contoso Holding")),
		row("SO8", gen.NewOptUUID(other), gen.OptString{}, gen.OptString{}), row("SO9", gen.OptUUID{}, gen.OptString{}, gen.OptString{})}}
	ss.override.Store(salesOverride{"GET /v1/credit-block-worklist", answerOf(t, &worklist)})
	w := b.get("/credit-blocks")
	status(t, "the credit blocks", w, http.StatusOK)
	holds(t, "the credit blocks", w.page(t).mainText(), "Payer", "Contoso Holding C9", other.String())
	for _, want := range []uuid.UUID{payer, other, ss.customer} {
		if !strings.Contains(w.body, fmt.Sprintf(`href="/customers/%s/credit-limit"`, want)) {
			t.Errorf("the credit blocks' limits: got no link to %s's", want)
		}
	}
}

// TestDocumentPartiesStubbed: a billing document and the order a billing
// form bills name their bill-to party and payer, the payer by its id
// where the API gives no number or name; a credit memo request names its
// billing document's, and one without them names none; an invoice names
// the party sold to when its customer pays for another's order.
func TestDocumentPartiesStubbed(t *testing.T) {
	t.Parallel()
	bs, b, _ := newBillingStub(t)
	doc := b.get(billingDocumentPath(bs.open))
	status(t, "the billing document", doc, http.StatusOK)
	holds(t, "the billing document", doc.page(t).mainText(), "Bill-to party BP8 Northwind Billing", "Payer "+billingPayer.String())
	form := b.get("/billing/new?order=" + bs.order.String())
	holds(t, "the order billed", form.page(t).mainText(), "Bill-to party BP8 Northwind Billing", "Payer "+billingPayer.String())

	rs, rb, _ := newReturnsStub(t, returnsPerms...)
	holds(t, "a posted request", rb.get(rs.postPath).page(t).mainText(), "Bill-to party BP8 Northwind Billing", "Payer BP9 Parent Corp")
	if open := rb.get(rs.openPath).page(t).mainText(); strings.Contains(open, "Northwind Billing") || strings.Contains(open, "Parent Corp") {
		t.Error("a request the API names no parties of: got a party named")
	}

	id, company, soldTo := uuid.New(), uuid.New(), uuid.New()
	named := fmt.Sprintf(`,"sold_to_id":%q,"sold_to_number":"BP7","sold_to_name":"Northwind"`, soldTo)
	st := arDocStub(arEverything, arInvoiceJSON(id, company, "invoice", "draft", named), `{"items":[]}`, `{"items":[]}`, company)
	_, ab, _ := stubStack(t, st)
	holds(t, "an invoice another pays", ab.get(ui.ArInvoicePath(id.String())).page(t).mainText(), "Sold-to party BP7 Northwind")
	st.routes["GET /v1/customer-invoices/"] = answer(200, arInvoiceJSON(id, company, "invoice", "draft", fmt.Sprintf(`,"sold_to_id":%q`, soldTo)))
	holds(t, "a sold-to party without a name", ab.get(ui.ArInvoicePath(id.String())).page(t).mainText(), "Sold-to party "+soldTo.String())
	st.routes["GET /v1/customer-invoices/"] = answer(200, arInvoiceJSON(id, company, "invoice", "draft", ""))
	if own := ab.get(ui.ArInvoicePath(id.String())).page(t).mainText(); strings.Contains(own, "Sold-to party") {
		t.Error("an invoice of its own customer: names a sold-to party")
	}
}
