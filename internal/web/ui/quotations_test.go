package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// quotationComponents are the lane quotations's screens and their parts, with
// the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func quotationComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Quotations":                Quotations(signedIn(), quotationList(true)),
		"quotations plain":          quotationsPage(quotationList(false)),
		"quotations invalid":        quotationsPage(QuotationList{Invalid: true}),
		"quotations refused":        quotationsPage(QuotationList{Refusal: &r}),
		"quotation unknown":         labelTag(Label{Raw: "lost"}, quotationTone(Label{Raw: "lost"})),
		"Quotation":                 Quotation(signedIn(), quotationPage(true)),
		"quotation plain":           quotationDocument(quotationPage(false)),
		"quotation not yours":       quotationDocument(QuotationPage{Why: i18n.QuotationNotYours, OrdersShown: true, NewOrder: &QuotationAction{Action: "/quotations/q1/order", CSRF: "c", Key: "k"}}),
		"quotation reads refused":   quotationDocument(QuotationPage{OrdersShown: true, OrdersRefusal: &r, RevisionsRefusal: &r}),
		"QuotationFormPage":         QuotationFormPage(signedIn(), quotationForm(false)),
		"quotation form revise":     quotationFormPage(quotationForm(true)),
		"quotation form barred":     quotationFormPage(QuotationForm{Barred: true}),
		"quotation form closed":     quotationFormPage(QuotationForm{Revise: true, Closed: true, Back: "/quotations/1"}),
		"quotation form no company": quotationFormPage(QuotationForm{Refusal: &r}),
	}
}

// quotationRow is a quotation of the list.
func quotationRow(status i18n.Key) QuotationRow {
	return QuotationRow{Path: "/quotations/1", Number: "QT100001", Company: "Acme GmbH", Customer: PartyName{Number: "BP1", Name: "Northwind"}, Date: day, ValidUntil: day,
		Net: Money{Amount: "1737.53", Currency: "EUR"}, Status: Label{Key: status}, Revision: 2}
}

// quotationList is the list: everything, or a page of one open quotation.
func quotationList(full bool) QuotationList {
	if !full {
		return QuotationList{Rows: []QuotationRow{quotationRow(i18n.QuotationStatusOpen)}}
	}
	return QuotationList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/quotations", Current: true}}, CanWrite: true, More: "/quotations?page=t",
		Filters: QuotationFilters{Status: "open", Number: "QT1", Companies: []Option{{Value: "c1", Text: "Acme"}}},
		Rows:    []QuotationRow{quotationRow(i18n.QuotationStatusAccepted), quotationRow(i18n.QuotationStatusRejected)}}
}

// quotationPage is a quotation: open with every part, or accepted with
// an item alone.
func quotationPage(full bool) QuotationPage {
	item := QuotationItem{No: 1, Description: "Machined bracket", Quantity: "120", Unit: "EA", Price: Money{Amount: "12.50", Currency: "EUR"}, PriceUnit: 1,
		Source: Label{Key: i18n.QuotationSourceManual}, Net: Money{Amount: "1500.00", Currency: "EUR"}, Account: "400000 Revenue"}
	qp := QuotationPage{Number: "QT100001", Company: "2000 Acme", Customer: "BP1 Northwind", Date: day, ValidUntil: day, Revision: 1,
		Net: Money{Amount: "1500.00", Currency: "EUR"}, Status: Label{Key: i18n.QuotationStatusAccepted}, Items: []QuotationItem{item}}
	if !full {
		return qp
	}
	r := refusal()
	taxed := item
	taxed.No, taxed.Key, taxed.TaxCode, taxed.TaxArea = 2, "BRACKET-M8", "S5", "AE-DU"
	action := &QuotationAction{Action: "/quotations/1/accept", CSRF: "c", ETag: `"1"`, Key: "k"}
	qp.Status, qp.Items, qp.Accept, qp.Decline, qp.Revise = Label{Key: i18n.QuotationStatusOpen}, []QuotationItem{item, taxed}, action, action, "/quotations/1/revise"
	qp.OrdersShown, qp.Audit, qp.Done, qp.Refusal, qp.MoreRevisions = true, "/audit", i18n.QuotationDoneRevised, &r, "/quotations/1?page=t"
	qp.Orders = []QuotationOrder{{Path: "/sales-orders/1", Number: "SO1", Date: day, Net: qp.Net, Status: Label{Raw: "on_hold"}}}
	qp.Revisions = []QuotationRevisionRow{{No: 2, At: day, By: "Sally", Reason: "More brackets", NetBefore: qp.Net, NetAfter: qp.Net, UntilBefore: day, UntilAfter: day,
		Items: []QuotationRevisionItem{{No: 1, Description: "Machined bracket", Change: Label{Key: i18n.QuotationChangeChanged}, QtyBefore: "120", QtyAfter: "150",
			UnitBefore: "EA", Unit: "EA", NetBefore: qp.Net, NetAfter: qp.Net}}}}
	return qp
}

// quotationForm is the form of a new quotation, or a revision's, each
// with its errors and a refusal.
func quotationForm(revise bool) QuotationForm {
	r := refusal()
	line := QuotationLine{No: 1, Description: "Bracket", Quantity: "x", Unit: "EA", Account: "400000",
		Errors:  map[string]i18n.Key{FieldItemQuantity: i18n.EntryQuantityInvalid},
		Refused: []FieldRefusal{{Field: i18n.QuotationItemPrice, Reason: "sales.no_price"}}}
	return QuotationForm{Action: NewQuotationPath, CSRF: "c", Key: "k", ETag: `"1"`, Revise: revise, Back: QuotationsPath, Number: "QT1", Customer: "BP1",
		Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Currency: "EUR", ValidUntil: "2026-12-31", Reason: "More",
		Errors: map[string]i18n.Key{FieldValidUntil: i18n.QuotationValidUntilNeeded}, Customers: []Option{{Value: "BP1", Text: "BP1 Northwind"}},
		Accounts: []Option{{Value: "400000", Text: "400000 Revenue"}}, Lines: []QuotationLine{line, {No: 2}}, LinesError: i18n.QuotationItemsNeeded,
		Items:   []QuotationRevised{{No: 1, Description: "Bracket", Unit: "EA", Quantity: "150", Error: i18n.EntryQuantityInvalid, Removed: true}, {No: 2, Quantity: "1"}},
		Refusal: &r}
}

// TestQuotationPaths: the quotation screens' addresses.
func TestQuotationPaths(t *testing.T) {
	for got, want := range map[string]string{QuotationRevisePath("1"): "/quotations/1/revise", QuotationsFor(nil): "/quotations"} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	full := QuotationForm{Lines: make([]QuotationLine, MaxQuotationLines)}
	if full.CanAdd() {
		t.Error("a form of the most lines: got another line offered, want none")
	}
}

// TestQuotationForms: the answers post the quotation's ETag and their
// own key, the decline is destructive, and the form's lines keep what
// was typed with its error and a removed item ticked.
func TestQuotationForms(t *testing.T) {
	page := markup(t, Quotation(signedIn(), quotationPage(true)))
	for _, want := range []string{`action="/quotations/1/accept"`, `name="if_match" type="hidden" value="&#34;1&#34;"`, `id="quotation-decline-button"`, "erp-btn--danger",
		`href="/sales-orders/1"`, `href="/quotations/1/revise"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the quotation's page: got no %s", want)
		}
	}
	form := markup(t, quotationFormPage(quotationForm(true)))
	for _, want := range []string{`name="revised_quantity_1" translate="no" type="text" value="150"`, `checked id="quotation-item-1-remove" name="revised_remove"`, `name="if_match"`} {
		if !strings.Contains(form, want) {
			t.Errorf("the revision's form: got no %s", want)
		}
	}
}
