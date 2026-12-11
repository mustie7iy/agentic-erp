package ui

import (
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// TestSalesPagesWeigh: every list of the Sales screens at the 25 rows its
// handler asks the API for; every document with 25 items and the ten a
// document's handler asks for at a time of its cards (an order's
// deliveries, billing documents and changes, a quotation's revisions and
// orders, a dunning run's notices); a quotation's revision with its 25
// items, as it opens (no new line); and every new document's form at ten
// lines (it opens with two) stays under purchasingBudget bytes of HTML
// as served (icons by reference to the sprite), in the shell of a person
// who holds every permission (the longest navigation). A form's line of
// ds.EditLines weighs 2.6 to 2.9 KB, so the order's and the quotation's
// forms weigh 91 to 95 KB at 25 lines, before the accounts' suggestions:
// the design system's, as the journal's and the purchase order's forms
// are the same, a finding left for January (docs/tracker.json).
func TestSalesPagesWeigh(t *testing.T) {
	const rows = 25
	s := signedIn()
	s.Nav = NavFor(func(string) bool { return true })
	for name, page := range map[string]templ.Component{
		"customers":            Customers(s, grownList(supplierList(true), rows)),
		"a customer":           CustomerDocument(s, grownCustomer(rows)),
		"a credit limit":       CustomerLimitDocument(s, grownLimit(rows)),
		"quotations":           Quotations(s, grownQuotations(rows)),
		"a quotation":          Quotation(s, grownQuotation(rows)),
		"a quotation's change": QuotationFormPage(s, grownRevision(rows)),
		"a quotation's form":   QuotationFormPage(s, grownQuotationForm(10)),
		"sales orders":         SalesOrders(s, grownOrders(rows)),
		"a sales order":        SalesOrder(s, grownOrder(rows)),
		"an order's changes":   SalesOrderChangesScreen(s, grownOrderChanges(rows)),
		"credit blocks":        CreditBlocks(s, grownBlocks(rows)),
		"a sales order's form": OrderEntryPage(s, grownOrderEntry(10)),
		"prices":               SalesPrices(s, grownPrices(rows)),
		"billing documents":    BillingDocuments(s, grownBillingList(rows)),
		"a billing document":   BillingDocument(s, grownBilling(rows)),
		"customer invoices":    ArInvoices(s, grownArInvoices(rows)),
		"a customer invoice":   ArInvoice(s, grownArInvoice(rows)),
		"an invoice's form":    NewArInvoice(s, grownArInvoiceForm(10)),
		"incoming payments":    ArReceipts(s, grownArReceipts(rows)),
		"unapplied receipts":   ArUnapplied(s, ArUnappliedList{Rows: grown([]ArUnappliedRow{arUnappliedRow(true), arUnappliedRow(false)}, rows)}),
		"a payment's form":     NewArReceipt(s, grownArReceiptForm(rows)),
		"an incoming payment":  ArReceipt(s, grownArReceipt(rows)),
		"aging":                ReceivablesAging(s, grownAging(rows)),
		"a statement":          ReceivablesStatement(s, grownStatement(rows)),
		"collections":          Collections(s, grownWorklist(rows)),
		"dunning runs":         DunningRuns(s, grownDunningList(rows)),
		"a dunning run":        DunningRun(s, grownDunningRun(rows)),
		"disputes":             Disputes(s, grownDisputes(rows)),
		"a dispute":            Dispute(s, grownDispute(rows)),
	} {
		t.Run(name, func(t *testing.T) {
			got := len(markupOf(t, ds.WithIconSprite(locale(t), "/static/img/icons.0123456789ab.svg"), page))
			t.Logf("%s: %d bytes", name, got)
			if got > purchasingBudget {
				t.Errorf("%s at %d rows: got %d bytes of HTML, want at most %d", name, rows, got, purchasingBudget)
			}
		})
	}
}

// The pages of TestSalesPagesWeigh, each its lane's fullest fixture with
// its rows or lines grown to n.

func grownList(l SupplierList, n int) SupplierList { l.Rows = grown(l.Rows, n); return l }

func grownCustomer(n int) CustomerPage {
	p := customerPage(true)
	p.Companies, p.Limits, p.Sales = grown(p.Companies, n), grown(p.Limits, n), grown(p.Sales, n)
	return p
}

func grownLimit(n int) CustomerLimitPage {
	p := limitPage(true)
	p.Changes = grown(p.Changes, 10)
	return p
}

func grownQuotations(n int) QuotationList {
	l := quotationList(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownQuotation(n int) QuotationPage {
	p := quotationPage(true)
	p.Items, p.Revisions, p.Orders = grown(p.Items, n), grown(p.Revisions, 10), grown(p.Orders, 10)
	return p
}

func grownRevision(n int) QuotationForm {
	f := quotationForm(true)
	f.Items, f.Lines = grown(f.Items, n), nil
	return f
}

func grownQuotationForm(n int) QuotationForm {
	f := quotationForm(false)
	f.Lines = grown(f.Lines, n)
	return f
}

func grownOrders(n int) SalesOrderList {
	l := salesOrderList(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownOrder(n int) SalesOrderPage {
	p := salesOrderPage(true)
	plain := p.Items[0]
	plain.Removed, plain.Rejected = false, false
	p.Items = append(p.Items, plain)
	p.Items, p.Deliveries, p.Billing = grown(p.Items, n), grown(p.Deliveries, 10), grown(p.Billing, 10)
	return p
}

func grownOrderChanges(n int) SalesOrderChangesPage {
	p := salesOrderChanges(true)
	p.Changes = grown(p.Changes, 10)
	return p
}

func grownBlocks(n int) CreditBlockList {
	l := creditBlockList(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownOrderEntry(n int) OrderEntryForm {
	f := orderEntryEditOf()
	f.Lines = grown(f.Lines, n)
	return f
}

func grownPrices(n int) SalesPriceList { l := salesPriceListOf(); l.Rows = grown(l.Rows, n); return l }

func grownBillingList(n int) BillingList { l := billingList(true); l.Rows = grown(l.Rows, n); return l }

func grownBilling(n int) BillingPage { p := billingPage(true); p.Items = grown(p.Items, n); return p }

func grownArInvoices(n int) ArInvoiceList {
	l := arInvoiceList(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownArInvoice(n int) ArInvoicePage {
	p := arInvoicePage(true)
	p.Items = grown(p.Items, n)
	return p
}

func grownArInvoiceForm(n int) ArInvoiceForm {
	f := arInvoiceForm(true)
	f.Lines = grown(f.Lines, n)
	return f
}

func grownArReceipts(n int) ArReceiptList { l := arReceiptList(); l.Rows = grown(l.Rows, n); return l }

func grownArReceiptForm(n int) ArReceiptForm {
	f := arCreditForm(true)
	f.Items = grown(f.Items, n)
	return f
}

func grownArReceipt(n int) ArReceiptPage {
	p := arReceiptPageOf(true)
	p.Items = grown(p.Items, n)
	return p
}

func grownAging(n int) ReceivableAgingPage {
	p := receivableAgingPage("")
	p.Aging.Rows = grown(p.Aging.Rows, n)
	return p
}

func grownStatement(n int) ReceivableStatementPage {
	p := receivableStatementPage(true)
	p.Statement.Lines = grown(p.Statement.Lines, n)
	return p
}

func grownWorklist(n int) CollectionWorklist {
	l := worklistView(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownDunningList(n int) DunningList {
	l := dunningListView(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownDunningRun(n int) DunningRunPage {
	p := dunningRunView(true)
	p.Notices, p.DisputedItems = grown(p.Notices, 10), grown(p.DisputedItems, n)
	return p
}

func grownDisputes(n int) DisputeList {
	l := disputeListView(true)
	l.Rows = grown(l.Rows, n)
	return l
}

func grownDispute(n int) DisputePage {
	p := disputePageView(true)
	p.Case.Items = grown(p.Case.Items, n)
	return p
}
