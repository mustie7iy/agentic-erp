package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// requisitionComponents are the lane requisitions's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func requisitionComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Requisitions":             Requisitions(signedIn(), requisitionList()),
		"requisitions plain":       requisitionsPage(RequisitionList{}),
		"requisitions invalid":     requisitionsPage(RequisitionList{Invalid: true}),
		"requisitions refused":     requisitionsPage(RequisitionList{Refusal: &r}),
		"Requisition":              Requisition(signedIn(), requisitionDoc(true)),
		"requisition plain":        requisitionDocument(requisitionDoc(false)),
		"RequisitionFormPage":      RequisitionFormPage(signedIn(), requisitionFormOf(true)),
		"requisition form new":     requisitionFormPage(requisitionFormOf(false)),
		"requisition form barred":  requisitionFormPage(RequisitionForm{Barred: true, Edit: true}),
		"requisition form long":    requisitionFormPage(RequisitionForm{TooLong: true, Edit: true, Number: "5100000001"}),
		"requisition form nowhere": requisitionFormPage(RequisitionForm{Refusal: &r}),
	}
}

// requisitionList is the list: a draft with everything and a requisition
// in a status the catalog does not name, a next page and the way to a
// new one.
func requisitionList() RequisitionList {
	total := Money{Amount: "12000.00", Currency: "EUR"}
	return RequisitionList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: RequisitionsPath, Current: true},
		{Label: i18n.RequisitionStatusDraft, Path: RequisitionsPath + "?status=draft"}},
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: RequisitionsPath + "?page=t2", New: NewRequisitionPath,
		Rows: []RequisitionRow{
			{Path: RequisitionPath("1"), Number: "5100000001", Status: Label{Key: i18n.RequisitionStatusPending, Raw: "pending_approval"}, Company: "Acme GmbH",
				Requester: Name{Text: "Avery"}, Supplier: "100001 Office Supply", Date: day, NeededBy: &day, Total: total},
			{Path: RequisitionPath("2"), Number: "5100000002", Status: Label{Raw: "frozen"}, Requester: Name{Text: "Buyer", Agent: true}, Date: day, Total: total}}}
}

// requisitionDoc is a requisition: a draft just changed with every way on
// and both decisions, a refusal and why; or an approved one of a company
// that could not be named, with no supplier and nothing to do.
func requisitionDoc(full bool) RequisitionDoc {
	d := RequisitionDoc{Number: "5100000001", Status: Label{Key: i18n.RequisitionStatusApproved, Raw: "approved"}, Requester: Name{Text: "Avery"},
		Currency: "EUR", Date: day, Total: Money{Amount: "12000.00", Currency: "EUR"}, Created: day,
		Items: []RequisitionItem{{No: 1, Text: "Laptop", Quantity: "10", Unit: "EA", Price: Money{Amount: "1200.00", Currency: "EUR"}, PriceUnit: 1,
			Account: "520000 Office"}}}
	if full {
		r := refusal()
		d.Status, d.Company, d.Supplier, d.SupplierPath, d.NeededBy = Label{Key: i18n.RequisitionStatusDraft, Raw: "draft"}, "Acme GmbH", "100001 Office Supply", "/suppliers/9", &day
		d.Items[0].Key, d.Items[0].CostCenter = "LAPTOP-15", "CC-100"
		d.Approval, d.Rfq, d.RfqNumber, d.Order, d.Edit = "/approvals/7", RfqPath("8"), "6000000001", OrderRequisitionPath("1"), RequisitionEditPath("1")
		d.Source = NewRfqFor("1", "2")
		d.Actions = []RequisitionAction{{Verb: RequisitionSubmit, Action: RequisitionPath("1") + "/submit", CSRF: "c", ETag: `"3"`, Key: "k1"},
			{Verb: RequisitionCancel, Action: RequisitionPath("1") + "/cancel", CSRF: "c", ETag: `"3"`, Key: "k2"}}
		d.Why, d.Done, d.Refusal = i18n.RequisitionWhyOthers, i18n.RequisitionDoneChanged, &r
	}
	return d
}

// requisitionFormOf is the form: a draft's change refused, with what is
// wrong with its header, its lines and a line's fields, an item from the
// catalog and an empty line; or a new requisition's
// with one empty line.
func requisitionFormOf(full bool) RequisitionForm {
	f := RequisitionForm{Action: NewRequisitionPath, Back: RequisitionsPath, CSRF: "c", Key: "k", Currency: "EUR",
		Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Accounts: []Option{{Value: "520000", Text: "520000 Office"}},
		Lines: []RequisitionLine{{No: 1, Focus: true}}}
	if full {
		r := refusal()
		f.Edit, f.Action, f.Back, f.ETag, f.Number, f.Company = true, RequisitionEditPath("1"), RequisitionPath("1"), `"3"`, "5100000001", "Acme GmbH"
		f.NeededBy, f.Supplier, f.Refusal, f.LinesError = "2026-13-01", "BP9", &r, i18n.RequisitionLinesNeeded
		f.Errors = map[string]i18n.Key{FieldCurrency: i18n.ProposeCurrencyInvalid, FieldRequisitionNeededBy: i18n.ActionDateInvalid,
			FieldRequisitionSupplier: i18n.POFormSupplierUnknown}
		f.Lines = []RequisitionLine{{No: 1, Kept: "cat-1|mat-1", Values: map[string]string{FieldRequisitionText: "Laptop", FieldRequisitionQuantity: "x",
			FieldRequisitionUnit: "EA", FieldRequisitionPrice: "1200.00", FieldRequisitionPriceUnit: "1", FieldRequisitionAccount: "520000",
			FieldRequisitionCostCenter: "CC-100"},
			Errors:  map[string]i18n.Key{FieldRequisitionQuantity: i18n.EntryQuantityInvalid},
			Refused: []FieldRefusal{{Field: RequisitionFieldLabel("unit_price"), Reason: "procurement.catalog_item_override"}, {Reason: "procurement.invalid_item_no"}}}}
		f.Lines = append(f.Lines, RequisitionLine{No: 2})
	}
	return f
}

// TestRequisitionForms: the lane's writes are real forms that post the
// CSRF token, an idempotency key and, on a requisition, its ETag as
// If-Match; the form of a change carries each line's catalog item and
// material beside its fields.
func TestRequisitionForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	line := " pr_description pr_quantity pr_unit pr_price pr_price_unit pr_account pr_cost_center line_remove"
	d := requisitionDoc(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new":    {requisitionForm(requisitionFormOf(false)), NewRequisitionPath, "csrf_token idempotency_key pr_kept legal_entity_id currency needed_by supplier" + line},
		"change": {requisitionForm(requisitionFormOf(true)), RequisitionEditPath("1"), decide + " pr_kept pr_kept currency needed_by supplier" + line + line},
		"submit": {requisitionActions(d)[1], RequisitionPath("1") + "/submit", decide},
		"cancel": {requisitionActions(d)[2], RequisitionPath("1") + "/cancel", decide},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] == "" {
				t.Errorf("hidden fields: got %v, want the token and a key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestRequisitionDocument: a requisition's page says what it is and
// offers each way on that it is given: the change, the purchase order's
// form with the requisition in its address, the approval request and the
// RFQ; without them it offers none, and names no supplier.
func TestRequisitionDocument(t *testing.T) {
	full, plainDoc := markup(t, requisitionDocument(requisitionDoc(true))), markup(t, requisitionDocument(requisitionDoc(false)))
	for _, want := range []string{`href="/purchasing/orders/new?requisition=1"`, `href="/purchasing/requisitions/1/edit"`, `href="/approvals/7"`,
		`href="/purchasing/rfqs/8"`, `href="/purchasing/rfqs/new?legal_entity_id=2&amp;requisition=1"`, `href="/suppliers/9"`, "LAPTOP-15", "CC-100", "6000000001", "Only the person who raised a requisition"} {
		if !strings.Contains(full, want) {
			t.Errorf("a draft with every way on: got it without %q", want)
		}
	}
	for _, not := range []string{"/purchasing/orders/new", "/edit", "/approvals/", "/purchasing/rfqs/", "/suppliers/", "<form"} {
		if strings.Contains(plainDoc, not) {
			t.Errorf("a requisition with nothing to do: got %q on it", not)
		}
	}
	if !strings.Contains(plainDoc, "None suggested") {
		t.Error("a requisition without a supplier: got no word for none")
	}
}

// TestRequisitionFormStates: a person who may not request gets no form,
// nor does a draft with more items than the form takes or a person with
// no company to request in; each page says why.
func TestRequisitionFormStates(t *testing.T) {
	r := refusal()
	for name, tc := range map[string]struct {
		form RequisitionForm
		says string
	}{
		"barred":     {RequisitionForm{Barred: true}, "You cannot raise requisitions"},
		"too long":   {RequisitionForm{TooLong: true, Edit: true}, "more than 100 items"},
		"no company": {RequisitionForm{Refusal: &r}, "no company you can raise a requisition in"},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, requisitionFormPage(tc.form))
			if !strings.Contains(got, tc.says) {
				t.Errorf("got %q, want it to say %q", got, tc.says)
			}
			if strings.Contains(got, "<form") {
				t.Error("got a form, want none")
			}
		})
	}
}

// TestRequisitionFormFull: the form offers another line until it holds
// as many as it takes.
func TestRequisitionFormFull(t *testing.T) {
	f := requisitionFormOf(false)
	if got := markup(t, requisitionForm(f)); !strings.Contains(got, `id="requisition-add-button"`) {
		t.Error("a form of one line: got no way to another")
	}
	for len(f.Lines) < MaxFormLines {
		f.Lines = append(f.Lines, RequisitionLine{No: len(f.Lines) + 1})
	}
	if got := markup(t, requisitionForm(f)); strings.Contains(got, `id="requisition-add-button"`) {
		t.Errorf("a form of %d lines: got the way to another, want none", MaxFormLines)
	}
}
