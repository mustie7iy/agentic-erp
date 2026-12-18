package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// salesOrderComponents are the lane salesorders's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func salesOrderComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"SalesOrders":                 SalesOrders(signedIn(), salesOrderList(true)),
		"sales orders plain":          salesOrdersPage(salesOrderList(false)),
		"sales orders invalid":        salesOrdersPage(SalesOrderList{Invalid: true}),
		"sales orders refused":        salesOrdersPage(SalesOrderList{Refusal: &r, Filters: SalesOrderFilters{Customer: "c1"}}),
		"sales order unknown":         salesOrderState(Label{Raw: "on_hold"}, Label{Raw: "audit"}),
		"SalesOrder":                  SalesOrder(signedIn(), salesOrderPage(true)),
		"sales order plain":           salesOrderDocument(salesOrderPage(false)),
		"sales order refusals":        salesOrderDocument(SalesOrderPage{DeliveriesRefusal: &r, BillingRefusal: &r, ExposureRefusal: &r}),
		"SalesOrderChangesScreen":     SalesOrderChangesScreen(signedIn(), salesOrderChanges(true)),
		"sales order changes":         salesOrderChangesDocument(salesOrderChanges(false)),
		"sales order no changes":      salesOrderChangesDocument(SalesOrderChangesPage{}),
		"sales order changes refused": salesOrderChangesDocument(SalesOrderChangesPage{Refusal: &r}),
		"CreditBlocks":                CreditBlocks(signedIn(), creditBlockList(true)),
		"credit blocks plain":         creditBlocksPage(creditBlockList(false)),
		"credit blocks invalid":       creditBlocksPage(CreditBlockList{Invalid: true}),
		"credit blocks no company":    creditBlocksPage(CreditBlockList{NoCompany: true}),
		"credit blocks refused":       creditBlocksPage(CreditBlockList{Refusal: &r, Customer: "c1"}),
	}
}

// salesOrderRow is an order of the list: blocked and asked for a day, or
// plain.
func salesOrderRow(full bool) SalesOrderRow {
	r := SalesOrderRow{Path: "/sales-orders/1", Number: "SO1", Date: day, Customer: PartyName{Number: "C1", Name: "Contoso"}, Company: "2000 Acme GmbH", Net: Money{"1200.00", "EUR"},
		Status: Label{Key: i18n.SalesOrderStatusDraft}, Credit: Label{Key: i18n.SalesOrderCreditNone, Raw: "none"}}
	if full {
		r.Status, r.Credit, r.Requested = Label{Key: i18n.SalesOrderStatusConfirmed}, Label{Key: i18n.SalesOrderCreditBlocked, Raw: "blocked"}, &day
	}
	return r
}

// salesOrderList is the orders' list: everything, or a page of one order.
func salesOrderList(full bool) SalesOrderList {
	if !full {
		return SalesOrderList{Rows: []SalesOrderRow{salesOrderRow(false)}, Filters: SalesOrderFilters{Customer: "c1"}}
	}
	return SalesOrderList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: SalesOrdersPath, Current: true}}, New: true, More: "/sales-orders?page=t",
		Filters: SalesOrderFilters{Status: "confirmed", Number: "SO1", Customer: "c1", CustomerName: "Contoso", Companies: []Option{{Value: "e1", Text: "Acme", Selected: true}, {Value: "e2", Text: "Beta"}},
			Credit: []LabelOption{{Value: "none", Label: Label{Key: i18n.SalesOrderCreditNone}}, {Value: "blocked", Label: Label{Key: i18n.SalesOrderCreditBlocked}, Selected: true}}},
		Rows: []SalesOrderRow{salesOrderRow(true), salesOrderRow(false)}}
}

// salesOrderHead is an order's header: a confirmed order blocked for
// credit from a quotation, or a draft.
func salesOrderHead(full bool) SalesOrderHeader {
	h := SalesOrderHeader{ID: "1", Number: "SO1", Company: "2000 Acme GmbH", Customer: "C1 Contoso", CustomerID: "c1", Currency: "EUR", PaymentTerm: "NT30",
		Date: day, Net: Money{"1200.00", "EUR"}, Status: Label{Key: i18n.SalesOrderStatusDraft}, Credit: Label{Key: i18n.SalesOrderCreditNone, Raw: "none"}}
	if full {
		h.Status, h.Credit = Label{Key: i18n.SalesOrderStatusConfirmed}, Label{Key: i18n.SalesOrderCreditBlocked, Raw: "blocked"}
		h.Requested, h.Quotation, h.QuotationPath, h.Plant, h.Changes, h.CustomerPath = &day, "QT1", "/quotations/q1", "1000 Plant", 2, "/customers/c1"
	}
	return h
}

// salesOrderPage is an order's page: blocked, cancelled and released at
// once (every notice), with its actions, exposure, deliveries, billing
// and the delivery's form refused; or a draft with nothing more.
func salesOrderPage(full bool) SalesOrderPage {
	if !full {
		return SalesOrderPage{Header: salesOrderHead(false), Items: []SalesOrderItem{{No: 1, Description: "Consulting", Unit: "H", Quantity: "10",
			Delivered: "0", Billed: "0", Price: Money{"120.00", "EUR"}, PriceUnit: 1, Net: Money{"1200.00", "EUR"}}}}
	}
	r := refusal()
	limit := Money{"1000.00", "EUR"}
	actions := []SalesOrderAction{}
	for _, verb := range []string{SalesOrderRelease, SalesOrderReject, SalesOrderCancel, SalesOrderConfirm} {
		actions = append(actions, SalesOrderAction{Verb: verb, Action: "/sales-orders/1/" + verb, CSRF: "c", ETag: `"3"`, Key: "k"})
	}
	actions[1].Reason, actions[1].ReasonError = "", i18n.ActionReasonNeeded
	return SalesOrderPage{Header: salesOrderHead(true), Done: i18n.SalesOrderDoneConfirmed, Refusal: &r, Edit: "/sales-orders/1/edit",
		Bill: "/billing/new?order=1", Ship: "/outbound-deliveries/new?order=1", Revenue: "/revenue-contracts/new?order=1", Audit: "/audit/1",
		Items: []SalesOrderItem{{No: 1, Key: "SVC", Description: "Consulting", Unit: "H", Quantity: "10", Confirmed: "10", Delivered: "4", Billed: "2",
			Price: Money{"120.00", "EUR"}, PriceUnit: 10, Net: Money{"120.00", "EUR"}, TaxCode: "A1", Removed: true, Rejected: true}},
		Deliveries: []SalesOrderDelivery{{No: 1, Date: day, Outbound: "80000001", OutboundPath: "/outbound-deliveries/d1", Document: "4900000001",
			DocumentPath: "/stock-movements/m1", ReversalDocument: "4900000002", Reversed: &day,
			Items: []SalesOrderDeliveryItem{{No: 1, Description: "Consulting", Quantity: "4", Unit: "H"}}},
			{No: 2, Date: day, Items: []SalesOrderDeliveryItem{{No: 1, Description: "Consulting", Quantity: "1", Unit: "H"}}}}, DeliveriesMore: "/sales-orders/1?page=t",
		Billing: []SalesOrderBilling{{Path: "/billing/b1", Number: "BD1", Date: day, Net: Money{"240.00", "EUR"}, Status: Label{Key: i18n.SalesOrderBillingPosted}, Invoice: "INV1"}},
		Exposure: &SalesOrderExposure{Currency: "EUR", OpenItems: Money{"500.00", "EUR"}, OpenOrders: Money{"800.00", "EUR"}, Exposure: Money{"1300.00", "EUR"},
			Limit: &limit, Available: &Money{"-300.00", "EUR"}, HasLimit: true, OpenItemCount: 2, OpenOrderCount: 1, LimitPath: "/customers/c1/credit-limit"},
		Cancelled: &SalesOrderCancelled{By: "Carla", Reason: "Customer withdrew", At: &day},
		Released:  &SalesOrderReleased{By: "Dana", At: &day},
		Actions:   actions,
		Deliver: &SalesOrderDeliveryForm{Action: "/sales-orders/1/deliveries", CSRF: "c", Key: "k", Date: "2026-13-01", DateError: i18n.ActionDateInvalid,
			LinesError: i18n.SalesOrderDeliverNone, Lines: []SalesOrderDeliveryLine{{No: 1, Description: "Consulting", Unit: "H", Quantity: "-1",
				Error: i18n.SalesOrderDeliverQuantityInvalid}}}}
}

// salesOrderChanges is a page of an order's changes: one of every value
// with a next page, or one of the net value alone.
func salesOrderChanges(full bool) SalesOrderChangesPage {
	plain := SalesOrderChange{No: 1, Version: 2, At: day, By: Name{Text: "Carla"}, NetBefore: Money{"100.00", "EUR"}, NetAfter: Money{"120.00", "EUR"},
		CreditBefore: Label{Key: i18n.SalesOrderCreditNone}, CreditAfter: Label{Key: i18n.SalesOrderCreditNone}}
	if !full {
		return SalesOrderChangesPage{Header: salesOrderHead(false), Changes: []SalesOrderChange{plain}}
	}
	every := plain
	every.Reason, every.DateBefore, every.TermBefore, every.TermAfter = "Customer asked", &day, "NT30", "NT60"
	every.CreditAfter = Label{Key: i18n.SalesOrderCreditBlocked}
	every.Items = []SalesOrderChangeItem{{No: 1, Change: Label{Key: i18n.SalesOrderItemChanged}, QuantityBefore: "1", QuantityAfter: "2", Unit: "EA",
		NetBefore: Money{"100.00", "EUR"}, NetAfter: Money{"120.00", "EUR"}, Reason: "Too late"}}
	return SalesOrderChangesPage{Header: salesOrderHead(true), Changes: []SalesOrderChange{every, plain}, More: "/sales-orders/1/changes?page=t"}
}

// creditBlockList is the worklist: everything with a customer chosen by
// name, or one order of a customer chosen by id alone.
func creditBlockList(full bool) CreditBlockList {
	row := CreditBlockRow{Path: "/sales-orders/1", Number: "SO1", Customer: PartyName{Number: "C1", Name: "Contoso"}, Date: day, BlockedOn: day, Age: 3}
	if !full {
		return CreditBlockList{Rows: []CreditBlockRow{row}, Customer: "c1"}
	}
	gross := Money{"1428.00", "USD"}
	full1 := row
	full1.Gross, full1.CompanyGross, full1.LimitPath = &gross, &Money{"1300.00", "EUR"}, "/customers/c1/credit-limit"
	return CreditBlockList{Companies: []Option{{Value: "e1", Text: "Acme", Selected: true}}, Customer: "c1", CustomerName: "Contoso", Today: &day,
		TimeZone: "Europe/Berlin", Rows: []CreditBlockRow{full1, row}, More: "/credit-blocks?page=t"}
}

// TestSalesOrderForms: each form of an order's page posts the CSRF token
// first, then the order's version (If-Match) where it changes the order,
// its idempotency key and its own fields, in this order; a delivery
// sends each line's item and unit before the quantities typed. Its
// button keeps its id and submits.
func TestSalesOrderForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	act := func(verb string) templ.Component {
		return salesOrderActionForm(SalesOrderAction{Verb: verb, Action: "/o/" + verb, CSRF: "c", ETag: `"3"`, Key: "k"})
	}
	deliver := salesOrderDeliverForm(SalesOrderDeliveryForm{Action: "/o/deliveries", CSRF: "c", Key: "k",
		Lines: []SalesOrderDeliveryLine{{No: 1, Unit: "H"}, {No: 2, Unit: "EA"}}})
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
		button string
	}{
		"confirm": {act(SalesOrderConfirm), "/o/confirm", decide, "order-confirm-button"},
		"cancel":  {act(SalesOrderCancel), "/o/cancel", decide + " comment", "order-cancel-button"},
		"release": {act(SalesOrderRelease), "/o/release-credit", decide, "order-release-credit-button"},
		"reject":  {act(SalesOrderReject), "/o/reject-credit", decide + " comment", "order-reject-credit-button"},
		"deliver": {deliver, "/o/deliveries", "csrf_token idempotency_key item_no unit item_no unit date quantity quantity", "deliver-button"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "type"); got != "submit" {
				t.Errorf("button: got type %q, want submit", got)
			}
		})
	}
}

// TestSalesOrderOnePrimary: an order's page has at most one primary
// button: its confirmation or its release, never a destructive action.
func TestSalesOrderOnePrimary(t *testing.T) {
	sp := salesOrderPage(true)
	sp.Actions = sp.Actions[:3] // released or rejected: never confirmed as well
	got := markup(t, salesOrderDocument(sp))
	if n := strings.Count(got, "erp-btn--primary"); n != 1 {
		t.Fatalf("primary buttons: got %d, want 1", n)
	}
	if !strings.Contains(got, "erp-btn--danger") {
		t.Errorf("the page: got no danger button for the rejection and the cancellation")
	}
}

// TestSalesOrderTones: each status and credit block has its tone, an
// unknown one none.
func TestSalesOrderTones(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"confirmed": {salesOrderTone(Label{Key: i18n.SalesOrderStatusConfirmed}), ds.Success},
		"draft":     {salesOrderTone(Label{Key: i18n.SalesOrderStatusDraft}), ds.Info},
		"cancelled": {salesOrderTone(Label{Key: i18n.SalesOrderStatusCancelled}), ds.Neutral},
		"blocked":   {creditTone(Label{Key: i18n.SalesOrderCreditBlocked}), ds.Warning},
		"rejected":  {creditTone(Label{Key: i18n.SalesOrderCreditRejected}), ds.Danger},
		"released":  {creditTone(Label{Key: i18n.SalesOrderCreditReleased}), ds.Success},
		"unknown":   {creditTone(Label{Raw: "audit"}), ds.Neutral},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("tone: got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestSalesPaths: the addresses the Sales lanes link to each other by (a
// customer and its credit limit, a quotation, an order and its form, the
// billing of an order, a billing document, a customer invoice, an incoming
// payment, a customer's statement, a dunning run, a dispute) are the ones
// their routes are registered at.
func TestSalesPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"customer":         {CustomerPath("c1"), "/customers/c1"},
		"new customer":     {NewCustomerPath, "/customers/new"},
		"credit limit":     {CustomerCreditLimitPath("c1"), "/customers/c1/credit-limit"},
		"quotation":        {QuotationPath("q1"), "/quotations/q1"},
		"new quotation":    {NewQuotationPath, "/quotations/new"},
		"order":            {SalesOrderPath("o1"), "/sales-orders/o1"},
		"new order":        {NewSalesOrderPath, "/sales-orders/new"},
		"order's form":     {SalesOrderEditPath("o1"), "/sales-orders/o1/edit"},
		"credit blocks":    {CreditBlocksPath, "/credit-blocks"},
		"prices":           {SalesPricesPath, "/sales-prices"},
		"new price":        {NewSalesPricePath, "/sales-prices/new"},
		"billing document": {BillingDocumentPath("b1"), "/billing/b1"},
		"bill an order":    {NewBillingFor("o 1"), "/billing/new?order=o+1"},
		"invoice":          {ArInvoicePath("i1"), "/customer-invoices/i1"},
		"new invoice":      {NewArInvoicePath, "/customer-invoices/new"},
		"payment":          {ArReceiptPath("p1"), "/receipts/p1"},
		"new payment":      {NewArReceiptPath, "/receipts/new"},
		"unapplied":        {UnappliedArReceiptsPath, "/receipts/unapplied"},
		"aging":            {ReceivablesAgingPath, "/receivables/aging"},
		"statement":        {ReceivablesStatementFor("c 1", ""), "/receivables/statement?customer=c+1"},
		"statement in":     {ReceivablesStatementFor("c 1", "le 1"), "/receivables/statement?customer=c+1&legal_entity_id=le+1"},
		"collections":      {CollectionsPath, "/collections"},
		"dunning run":      {DunningRunPath("d1"), "/dunning/d1"},
		"dispute":          {DisputePath("x1"), "/disputes/x1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
