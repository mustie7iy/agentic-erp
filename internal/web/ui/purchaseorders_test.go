package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// purchaseOrderComponents are the lane orders's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func purchaseOrderComponents() map[string]templ.Component {
	r := refusal()
	refused := POSection{Shown: true, Error: &r}
	return map[string]templ.Component{
		"PurchaseOrders":        PurchaseOrders(signedIn(), poList(true)),
		"orders plain":          purchaseOrdersPage(poList(false)),
		"orders refused":        purchaseOrdersPage(POList{Refusal: &r}),
		"orders filter invalid": purchaseOrdersPage(POList{Invalid: true}),
		"orders date invalid":   purchaseOrdersPage(POList{Filters: POFilters{From: "x", FromError: i18n.FilterDateInvalid, ToError: i18n.FilterDateInvalid}}),
		"PODocument":            PODocument(signedIn(), poPage(true)),
		"order plain":           purchaseOrderDocument(poPage(false)),
		"order lists refused":   purchaseOrderDocument(POPage{ReceiptsList: refused, DownList: refused, ChangesList: refused}),
		"POMatch":               POMatch(signedIn(), poMatchPage(true)),
		"match plain":           purchaseOrderMatch(poMatchPage(false)),
		"match lists refused":   purchaseOrderMatch(POMatchPage{Positions: &r, ReceiptsList: refused, InvoicesList: refused}),
	}
}

// poList is the list: everything, or a page of one order whose supplier
// and company could not be named.
func poList(full bool) POList {
	row := PORow{Path: "/purchasing/orders/1", Number: "4500000001", Date: day, Status: Label{Key: i18n.POStatusReleased},
		Total: Money{Amount: "135.00", Currency: "EUR"}}
	if !full {
		return POList{Rows: []PORow{row}}
	}
	rows := []PORow{row}
	for _, st := range []Label{{Key: i18n.POStatusDraft}, {Key: i18n.POStatusPending}, {Key: i18n.POStatusClosed}, {Key: i18n.POStatusCancelled}, {Raw: "archived"}} {
		r := row
		r.Status, r.Company, r.Supplier = st, "Acme GmbH", Supplier{ID: "s1", Number: "S0001", Name: "Tyrell"}
		rows = append(rows, r)
	}
	return POList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: PurchaseOrdersPath, Current: true}}, New: NewPurchaseOrderPath,
		Filters: POFilters{Status: "released", Number: "45", From: "2026-01-01", To: "2026-12-31", Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}},
		Rows:    rows, More: "/purchasing/orders?page=t"}
}

// poActionsAll are the three decisions, the two that are confirmed
// refused for their box.
func poActionsAll() []POAction {
	a := POAction{Action: "/purchasing/orders/1/x", CSRF: "c", ETag: `"3"`, Key: "k"}
	release, closing, cancel := a, a, a
	release.Verb, closing.Verb, cancel.Verb = PORelease, POClose, POCancel
	closing.ConfirmError, cancel.ConfirmError = i18n.POConfirmRequired, i18n.POConfirmRequired
	return []POAction{release, closing, cancel}
}

// poReceiptRows are goods movements against an order: a receipt linked
// to its page and a reversal.
func poReceiptRows() []POReceipt {
	return []POReceipt{{Path: "/purchasing/receipts/1", Number: "5000000001", Movement: "101", Quantity: "4", Unit: "EA", Date: day, Item: 1},
		{Path: "/purchasing/receipts/2", Number: "5000000002", Movement: "102", Quantity: "1", Unit: "EA", Date: day, Item: 1}}
}

// poPage is an order: with everything, or plain.
func poPage(full bool) POPage {
	eur := func(amount string) Money { return Money{Amount: amount, Currency: "EUR"} }
	pp := POPage{Header: POHeader{Number: "4500000001", Currency: "EUR", Term: "NT30", Status: Label{Key: i18n.POStatusDraft}, Date: day, Created: day,
		Total: eur("135.00"), Revision: 1, CreatedBy: Name{Text: "Avery"}},
		Items: []POItem{{No: 1, Per: 1, Description: "Paper", Quantity: "10", Unit: "EA", Price: eur("12.00")}}}
	if !full {
		return pp
	}
	valuation := Label{Key: i18n.POValuationGRIR}
	pp.Header.Supplier, pp.Header.Valuation, pp.Header.Delivered = Supplier{ID: "s1", Number: "S0001", Name: "Tyrell", Path: "/suppliers/s1"}, &valuation, true
	pp.Header.Requisition, pp.Header.Contract, pp.Header.Approval = "/purchasing/requisitions/1", "/purchasing/contracts/1", "/approvals/1"
	pp.Header.Plant, pp.Header.PlantCompany, pp.Header.Issue, pp.Header.IssueDate = "P100 Hamburg", "1000", "4900000001", &day
	pp.Items = append(pp.Items, POItem{No: 2, Per: 100, Description: "Toner", Quantity: "5", Unit: "KG", Price: eur("3.00"), TaxCode: "V1", Delivery: &day,
		Plant: "P200", Storage: "S001"})
	pp.Links = POLinks{Edit: "/e", Match: "/m", Document: "/d", Changes: "/c", NewChange: "/n", Receive: "/r", Return: "/t", Invoices: "/m#i"}
	pp.Actions = poActionsAll()
	pp.Receipts, pp.ReceiptsList = poReceiptRows(), POSection{Shown: true, More: "/purchasing/orders/1?receipts_page=r"}
	pp.DownList = POSection{Shown: true, More: "/purchasing/orders/1?down_page=d"}
	for _, st := range []Label{{Key: i18n.PODownOpen}, {Key: i18n.PODownPaid}, {Key: i18n.PODownCleared}, {Key: i18n.PODownCancelled}, {Raw: "held"}} {
		pp.DownPayments = append(pp.DownPayments, PODownPayment{Number: "DP-1", Reference: "Advance", Status: st, Amount: eur("50.00"), Due: day})
	}
	pp.ChangesList = POSection{Shown: true}
	for i, st := range []Label{{Key: i18n.POChangeStatusPending}, {Key: i18n.POChangeStatusApplied}, {Key: i18n.POChangeStatusRejected}, {Key: i18n.POChangeStatusDraft}, {Raw: "expired"}} {
		pp.Changes = append(pp.Changes, POChangeRow{Path: "/purchasing/orders/1/changes/1", Reason: "More paper", Status: st, Base: 1, Revision: []*int32{nil, new(int32(2))}[i%2],
			Before: eur("135.00"), After: eur("159.00"), At: day})
	}
	pp.Done, pp.Refusal = i18n.PODoneReleased, new(refusal())
	return pp
}

// poMatchPage is an order's match: with everything, or plain (no GR/IR
// position, no list the person may read).
func poMatchPage(full bool) POMatchPage {
	mp := POMatchPage{Order: "/purchasing/orders/1", Number: "4500000001", Status: Label{Key: i18n.POStatusReleased},
		Items: []POMatchItem{{No: 1, Description: "Paper", Unit: "EA", Ordered: "10"}}}
	if !full {
		return mp
	}
	balance, amount := Money{Amount: "-12.00", Currency: "EUR"}, Money{Amount: "36.00", Currency: "EUR"}
	mp.Items = append(mp.Items, POMatchItem{No: 2, Description: "Toner", Unit: "KG", Ordered: "5", Received: "4", Open: "1", Invoiced: "3", InvoicedUnit: "KG",
		Balance: &balance, Completed: true})
	mp.Receipts, mp.ReceiptsList = poReceiptRows(), POSection{Shown: true, More: "/purchasing/orders/1/match?receipts_page=r"}
	mp.InvoicesList = POSection{Shown: true, More: "/purchasing/orders/1/match?invoices_page=i"}
	mp.Invoices = []POInvoiceLine{
		{Path: "/invoices/1", Number: "SI100001", Reference: "INV-7", Quantity: "3", Unit: "KG", Date: day, Status: Label{Key: i18n.InvoiceStatusPosted}, Item: 2,
			Amount: &amount},
		{Path: "/invoices/2", Number: "SI100002", Reference: "INV-8", Date: day, Status: Label{Raw: "archived"}}}
	return mp
}

// TestPOForms: an order's decisions are real forms posting the CSRF
// token first, the order's version as If-Match and their own
// idempotency key, each with one submit button named by id; a closing
// and a cancellation ask for their box besides, the release for none,
// and only the release is the page's primary action.
func TestPOForms(t *testing.T) {
	kinds := map[string]string{PORelease: "erp-btn--primary", POCancel: "erp-btn--danger"}
	for _, a := range poActionsAll() {
		t.Run(a.Verb, func(t *testing.T) {
			form := find(parse(t, locale(t), poActionForm(a)), "form")
			if got, _ := attr(form, "action"); got != a.Action {
				t.Errorf("action: got %q, want %q", got, a.Action)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			want := "csrf_token if_match idempotency_key"
			if POConfirms(a.Verb) {
				want += " " + FieldPOConfirm
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != want {
				t.Errorf("fields: got %q, want %q", got, want)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" || values[FieldIfMatch] != `"3"` {
				t.Errorf("hidden fields: got %v, want the token, the key and the version read", values)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != "po-"+a.Verb+"-button" {
				t.Errorf("button: got id %q", got)
			}
			if got, _ := attr(button, "type"); got != "submit" {
				t.Errorf("button: got type %q, want submit", got)
			}
			class, _ := attr(button, "class")
			for _, kind := range []string{"erp-btn--primary", "erp-btn--danger"} {
				if got, want := strings.Contains(class, kind), kinds[a.Verb] == kind; got != want {
					t.Errorf("button class %q: holds %s %v, want %v", class, kind, got, want)
				}
			}
		})
	}
}

// TestPOLinks: an order's header offers the pages its links name and no
// other, and none without one.
func TestPOLinks(t *testing.T) {
	if poLinks(POLinks{}) != nil {
		t.Error("no link: want no actions in the header")
	}
	doc := parse(t, locale(t), poLinks(POLinks{Edit: "/e", Document: "/d"}))
	var got []string
	walkAll(doc, func(n *html.Node) {
		if n.Data == "a" {
			href, _ := attr(n, "href")
			got = append(got, href)
		}
	})
	if strings.Join(got, " ") != "/e /d" {
		t.Errorf("links: got %v, want the form and the document", got)
	}
}

// TestPurchasingPaths: the addresses the Purchasing lanes link to each
// other by (an order's pages, its form and its changes, the receipt and
// the return for an order, each list's document) are the ones their
// routes are registered at.
func TestPurchasingPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"order":           {PurchaseOrderPath("o1"), "/purchasing/orders/o1"},
		"new order":       {NewPurchaseOrderPath, "/purchasing/orders/new"},
		"order's form":    {PurchaseOrderEditPath("o1"), "/purchasing/orders/o1/edit"},
		"order's match":   {PurchaseOrderMatchPath("o1"), "/purchasing/orders/o1/match"},
		"order's file":    {PurchaseOrderDocumentPath("o1"), "/purchasing/orders/o1/document"},
		"changes":         {PurchaseOrderChangesPath("o1"), "/purchasing/orders/o1/changes"},
		"new change":      {NewPurchaseOrderChangePath("o1"), "/purchasing/orders/o1/changes/new"},
		"change":          {PurchaseOrderChangePath("o1", "c1"), "/purchasing/orders/o1/changes/c1"},
		"receipt":         {GoodsReceiptPath("g1"), "/purchasing/receipts/g1"},
		"receive":         {NewGoodsReceiptFor("o 1"), "/purchasing/receipts/new?order=o+1"},
		"return":          {ReturnGoodsReceiptFor("o1"), "/purchasing/receipts/return?order=o1"},
		"requisition":     {RequisitionPath("r1"), "/purchasing/requisitions/r1"},
		"new requisition": {NewRequisitionPath, "/purchasing/requisitions/new"},
		"rfq":             {RfqPath("q1"), "/purchasing/rfqs/q1"},
		"new rfq":         {NewRfqPath, "/purchasing/rfqs/new"},
		"contract":        {ContractPath("k1"), "/purchasing/contracts/k1"},
		"new contract":    {NewContractPath, "/purchasing/contracts/new"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
