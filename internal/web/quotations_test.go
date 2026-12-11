package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// quotationPermissions are the sales representative's: quotations read
// and written, the orders made from them read and made, and the accounts
// and customers the form suggests.
var quotationPermissions = []string{permReadQuotations, permWriteQuotations, permReadSalesOrdersQuotations, permCreateSalesOrdersQuotations,
	permReadAccounts}

// withReceivables gives company 2000 the customer reconciliation account
// 120000 its customers are set up on.
func withReceivables(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
}

// quotationStack is the workspace in front of a configured tenant with a
// customer, BP70000001 Northwind Traders, set up in company 2000 on
// 120000 with the payment term NT30, as an approved partner change
// would leave it.
func quotationStack(t *testing.T) *stack {
	t.Helper()
	return newStack(t, stackOptions{permissions: quotationPermissions, extend: withReceivables, seed: func(f fixture.Env) {
		customer := f.Customer(t, "BP70000001", "Northwind Traders")
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	}})
}

// newQuotationVia makes a quotation of one item on the form, as typed,
// and returns its page's path.
func newQuotationVia(t *testing.T, b *browser, rec *recorded, company string) string {
	t.Helper()
	rec.take()
	form := formValues(b.get(ui.NewQuotationPath + "?legal_entity_id=" + company).page(t).form(ui.NewQuotationPath))
	inventoried(t, "GET /quotations/new", rec.take())
	form.Set("customer", "BP70000001")
	for name, v := range map[string]string{"item_description": "Machined bracket", "item_quantity": "120", "item_unit": "EA", "item_unit_price": "12.50",
		"item_account": "400000"} {
		form[name] = []string{v, ""}
	}
	r := b.do(http.MethodPost, ui.NewQuotationPath, form)
	inventoried(t, "POST /quotations/new", rec.take())
	status(t, "a quotation made", r, http.StatusSeeOther)
	return strings.TrimSuffix(r.location(), "?done=created")
}

// TestQuotationsFlow: a quotation made on the form, priced by the API,
// revised (an item's quantity), accepted, and a second one declined; the
// list shows them by status, and the accepted one leads to the sales
// order's form; every page calls what the inventory lists.
func TestQuotationsFlow(t *testing.T) {
	s := quotationStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	company := s.f.DE.String()
	path := newQuotationVia(t, b, rec, company)
	p := b.get(path + "?done=created").page(t)
	inventoried(t, "GET /quotations/{id}", rec.take())
	holds(t, "the quotation made", p.mainText(), "The quotation was made.", "BP70000001 Northwind Traders", "Machined bracket", "1,500.00", "Open", "Entered")

	revise := formValues(b.get(path + "/" + ui.QuotationRevise).page(t).form(path + "/" + ui.QuotationRevise))
	inventoried(t, "GET /quotations/{id}/revise", rec.take())
	revise.Set("revised_quantity_1", "150")
	revise.Set("comment", "The customer asks for 150 brackets.")
	r := b.do(http.MethodPost, path+"/"+ui.QuotationRevise, revise)
	inventoried(t, "POST /quotations/{id}/revise", rec.take())
	status(t, "revised", r, http.StatusSeeOther)
	p = b.get(r.location()).page(t)
	holds(t, "the quotation revised", p.mainText(), "The quotation was revised", "1,875.00", "The customer asks for 150 brackets.", "Quantity changed")
	rec.take()

	decline := p.form(path + "/" + ui.QuotationDecline)
	r = postForm(b, p.form(path+"/"+ui.QuotationAccept), path+"/"+ui.QuotationAccept, nil)
	inventoried(t, "POST /quotations/{id}/accept", rec.take())
	status(t, "accepted", r, http.StatusSeeOther)
	p = b.get(r.location()).page(t)
	holds(t, "the quotation accepted", p.mainText(), "The customer's acceptance was recorded.", "Accepted", "No sales order made from it yet")
	if !strings.Contains(p.raw, `href="`+ui.NewSalesOrderPath+`"`) {
		t.Error("the accepted quotation: got no way to the sales order's form")
	}
	rec.take()
	r = postForm(b, decline, path+"/"+ui.QuotationDecline, nil)
	inventoried(t, "POST /quotations/{id}/decline", rec.take())
	status(t, "declined once accepted", r, http.StatusPreconditionFailed)
	holds(t, "declined once accepted", r.page(t).mainText(), "The quotation changed since you opened this page")

	second := newQuotationVia(t, b, rec, company)
	r = postForm(b, b.get(second).page(t).form(second+"/"+ui.QuotationDecline), second+"/"+ui.QuotationDecline, nil)
	rec.take()
	status(t, "declined", r, http.StatusSeeOther)
	holds(t, "the quotation declined", b.get(r.location()).page(t).mainText(), "The customer's decline was recorded.", "Declined")
	rec.take()
	l := b.get("/quotations?status=accepted").page(t)
	inventoried(t, "GET /quotations", rec.take())
	holds(t, "the accepted quotations", l.mainText(), "Northwind Traders", "1,875.00")
	if strings.Contains(l.mainText(), "1,500.00") {
		t.Error("the accepted quotations: got the declined one, want it filtered out")
	}
	if got := b.get(quotationPath(uuid.New())); got.status != http.StatusNotFound {
		t.Errorf("a quotation that is not there: got %d, want 404", got.status)
	}
	holds(t, "an accepted quotation revised", b.get(path+"/"+ui.QuotationRevise).page(t).mainText(), "Only an open quotation is revised.")
}
