package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// outboundComponents are the lane outbound's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func outboundComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"OutboundDeliveries":       OutboundDeliveries(signedIn(), outboundList(true)),
		"outbound plain":           outboundListPage(outboundList(false)),
		"outbound invalid":         outboundListPage(OutboundList{Invalid: true}),
		"outbound order unknown":   outboundListPage(OutboundList{OrderUnknown: true}),
		"outbound refused":         outboundListPage(OutboundList{Refusal: &r}),
		"OutboundDelivery":         OutboundDelivery(signedIn(), outboundPage(true)),
		"outbound doc plain":       outboundDocumentPage(outboundPage(false)),
		"outbound not yours":       outboundDecisions(OutboundPage{Actions: OutboundActions{Why: i18n.OutboundNotYours}}),
		"NewOutboundDelivery":      NewOutboundDelivery(signedIn(), outboundForm(true)),
		"outbound form plain":      outboundFormPage(outboundForm(false)),
		"outbound form no items":   outboundFormPage(OutboundForm{OrderID: "1", Order: &OutboundOrderView{Number: "SO1"}}),
		"outbound barred":          outboundFormPage(OutboundForm{Barred: true}),
		"outbound no order":        outboundFormPage(OutboundForm{NoOrder: true, OrderNumber: "SO9", OrderError: i18n.OutboundOrderNotFound}),
		"outbound invalid id":      outboundFormPage(OutboundForm{Invalid: true}),
		"outbound order refused":   outboundFormPage(OutboundForm{OrderRefusal: &r}),
		"outbound order hidden":    outboundFormPage(OutboundForm{OrderID: "1"}),
		"OutboundPartialIssueForm": OutboundPartialIssueForm(signedIn(), outboundPartial(true)),
		"outbound partial plain":   outboundPartialPage(outboundPartial(false)),
		"outbound partial barred":  outboundPartialPage(OutboundPartialForm{ID: "1", Barred: true}),
		"outbound partial none":    outboundPartialPage(OutboundPartialForm{ID: "1", Number: "OD1"}),
		"outbound proof unsigned":  outboundProof(OutboundProofView{Received: day, By: "Carla", At: day}),
	}
}

// outboundList is the list: everything, or a page of one delivery.
func outboundList(full bool) OutboundList {
	row := OutboundRow{Path: "/outbound-deliveries/1", Number: "OD1", Customer: PartyName{Number: "BP7", Name: "Northwind"}, Order: "SO1", Plant: "P100",
		Location: "SL01", Status: Label{Key: i18n.OutboundStatusCreated}, Picking: Label{Key: i18n.OutboundPickingNone}}
	if !full {
		return OutboundList{Rows: []OutboundRow{row}}
	}
	issued := row
	issued.Status, issued.Picking, issued.Issued = Label{Key: i18n.OutboundStatusIssued}, Label{Key: i18n.OutboundPickingDone}, &day
	return OutboundList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: OutboundDeliveriesPath, Current: true}}, Order: "/sales-orders/1",
		New:     NewOutboundDeliveryPath,
		Filters: OutboundFilters{Status: "created", Order: "1", OrderNumber: "SO1", Number: "OD1", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}},
		Rows:    []OutboundRow{row, issued}, More: "/outbound-deliveries?page=t"}
}

// outboundAction is an action's form, holding errors where full.
func outboundAction(verb string, full bool) *OutboundAction {
	a := &OutboundAction{Action: "/outbound-deliveries/1/" + verb, CSRF: "c", ETag: `"3"`, Key: "k"}
	if full {
		a.Code, a.Text, a.CodeError, a.TextError = "dmg", "x", i18n.OutboundShortfallCodeInvalid, i18n.ActionReasonNeeded
	}
	return a
}

// outboundLinesForm is a form with lines, holding errors where full.
func outboundLinesForm(verb string, full bool) *OutboundLinesForm {
	f := &OutboundLinesForm{Action: "/outbound-deliveries/1/" + verb, CSRF: "c", ETag: `"3"`, Key: "k",
		Lines: []OutboundLine{{No: 1, Description: "Bracket", Unit: "EA", Value: "2", Shown: []OutboundQty{{Value: "5", Unit: "EA"}, {}}}}}
	if full {
		f.Lines[0].Error, f.Lines[0].Damaged, f.LinesError = i18n.OutboundQuantityInvalid, true, i18n.OutboundPickNone
		f.DateError, f.SignedError, f.Primary = i18n.ActionDateInvalid, i18n.OutboundSignedTooLong, true
	}
	return f
}

// outboundPage is a delivery: issued in part, then in full, reversed,
// closed short and cancelled at once with everything linked and every
// form holding errors; or created with nothing linked and no form.
func outboundPage(full bool) OutboundPage {
	cost := Money{Amount: "10.00", Currency: "EUR"}
	item := OutboundItem{No: 1, OrderItem: 1, Material: "MA1", Description: "Bracket", Unit: "EA", Quantity: "5", Picked: "3", Open: "5"}
	op := OutboundPage{ID: "1", Number: "OD1", Company: "2000", Customer: "BP7 Northwind", Order: "SO1", Plant: "P100 Toronto", Location: "SL01 Main",
		Status: Label{Key: i18n.OutboundStatusCreated}, Picking: Label{Key: i18n.OutboundPickingPartly}, Next: i18n.OutboundNextCreated, Created: day,
		Items: []OutboundItem{item}, StockUnread: true}
	if !full {
		return op
	}
	stocked := item
	stocked.MaterialPath, stocked.Stock, stocked.StockUnit, stocked.Cost = "/materials/1", "40", "EA", &cost
	move := &OutboundMove{Date: day, Document: "4900000001", Path: "/stock-movements/1"}
	op.Items, op.Cost, op.Issue, op.Reversal, op.StockUnread = []OutboundItem{stocked}, &cost, move, move, false
	op.ClosedShort = &OutboundClosed{Date: day, Code: "DAMAGED", Reason: "Damaged in the warehouse", Note: "Two cracked"}
	op.Cancelled = &OutboundClosed{Date: day, Reason: "Customer withdrew"}
	op.Partials = []OutboundPartialIssue{{No: 1, Issue: *move, Cost: cost, Reverse: outboundAction(OutboundReversePartial, false),
		Items: []OutboundIssued{{No: 1, Quantity: "2", Unit: "EA"}, {No: 3, Quantity: "1.5", Unit: "KG"}}},
		{No: 2, Issue: *move, Cost: cost, Reversal: move}}
	op.Partials[0].Reverse.IssueNo = 1
	op.Compliance = &OutboundCompliance{Status: Label{Key: i18n.OutboundComplianceReleased}, Reason: "OK1", By: "Carla", At: &day}
	op.Proof = &OutboundProofView{Received: day, SignedBy: "Dana", By: "Carla", At: day, Items: []OutboundProofItem{
		{No: 1, Unit: "EA", Issued: "5", Received: "4", Difference: "1", Reason: Label{Key: i18n.OutboundReasonShort, Raw: "short"}},
		{No: 2, Unit: "EA", Issued: "1", Received: "1", Difference: "0"}}}
	op.Links = OutboundLinks{Order: "/sales-orders/1", Customer: "/customers/1", Bill: "/billing/new?order=1", Audit: "/audit?x=1"}
	op.Actions = OutboundActions{Pick: outboundLinesForm(OutboundPick, true), Proof: outboundLinesForm(OutboundProof, false),
		Issue: outboundAction(OutboundIssue, false), Reverse: outboundAction(OutboundReverse, false), Release: outboundAction(OutboundRelease, false),
		CloseShort: outboundAction(OutboundCloseShort, true), Cancel: outboundAction(OutboundCancel, true), Partial: "/outbound-deliveries/1/partial"}
	op.Done, op.Refusal = i18n.OutboundDoneIssued, &Refusal{Title: i18n.OutboundActionRefused, Code: "x"}
	return op
}

// outboundForm is the form of a new delivery: with the stock at the
// location, errors and a refusal, or fresh.
func outboundForm(full bool) OutboundForm {
	f := OutboundForm{OrderID: "1", CSRF: "c", Key: "k", Order: &OutboundOrderView{Number: "SO1", Path: "/sales-orders/1", Customer: "BP7 Northwind",
		Company: "2000 Acme"}, Locations: []Option{{Value: "p/l", Text: "P100 / SL01 Main"}},
		Lines: []OutboundLine{{No: 1, Description: "Bracket", Unit: "EA", Shown: []OutboundQty{{Value: "5", Unit: "EA"}, {Value: "0", Unit: "EA"},
			{Value: "0", Unit: "EA"}}}}}
	if !full {
		return f
	}
	r := refusal()
	f.Order.Plant, f.Location, f.Locations[0].Selected, f.LocationError = "P100 Toronto", "p/l", true, i18n.OutboundLocationRequired
	f.LocationsUnread, f.LinesError, f.StockUnread, f.Stock, f.Refusal = i18n.EntryLookupFailed, i18n.OutboundPickNone, i18n.OutboundStockUnread, true, &r
	f.Lines[0].Shown, f.Lines[0].Value, f.Lines[0].Error = append(f.Lines[0].Shown, OutboundQty{Value: "40", Unit: "EA"}), "x", i18n.OutboundQuantityInvalid
	return f
}

// outboundPartial is the partial goods issue's page: with errors and a
// refusal, or fresh.
func outboundPartial(full bool) OutboundPartialForm {
	pf := OutboundPartialForm{ID: "1", Number: "OD1", Form: outboundLinesForm(OutboundPartial, full)}
	if full {
		r := refusal()
		pf.Refusal = &r
	}
	return pf
}

// TestOutboundForms: each action's form posts the token, the delivery's
// version and its own key with what it asks for; the forms with lines
// send each line's item and unit beside its quantity.
func TestOutboundForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	const lines = " item_no unit"
	issue := outboundSimpleForm("outbound-issue", *outboundAction(OutboundIssue, false), i18n.OutboundIssueHint, i18n.OutboundIssueButton, "")
	partial := OutboundAction{Action: "/x", CSRF: "c", ETag: `"3"`, Key: "k", IssueNo: 2}
	for name, tc := range map[string]struct {
		form   templ.Component
		fields string
		button string
	}{
		"pick":            {outboundPickForm(*outboundLinesForm(OutboundPick, false)), decide + lines + " quantity", "outbound-pick-button"},
		"issue":           {issue, decide, "outbound-issue-button"},
		"reverse partial": {outboundReversePartialForm(partial), decide + " goods_issue_no", "outbound-reverse-partial-2-button"},
		"close short":     {outboundCloseShortForm(*outboundAction(OutboundCloseShort, false)), decide + " reason_code comment", "outbound-close-short-button"},
		"cancel":          {outboundCancelForm(*outboundAction(OutboundCancel, false)), decide + " comment", "outbound-cancel-button"},
		"proof":           {outboundProofForm(*outboundLinesForm(OutboundProof, true)), decide + lines + " date signed_by quantity damaged", "outbound-proof-button"},
		"partial":         {outboundPartialPage(outboundPartial(false)), decide + lines + " quantity", "outbound-partial-submit"},
		"new":             {outboundFormPage(outboundForm(false)), "csrf_token idempotency_key order item_no unit location quantity", "outbound-stock"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, _ := attr(find(form, "button"), "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
}

// TestOutboundDocumentShows: a delivery's page has one primary button,
// its destructive actions are the dangerous kind, and it leads to its
// order, customer, material, material documents and the order's billing.
func TestOutboundDocumentShows(t *testing.T) {
	got := markup(t, outboundDocumentPage(outboundPage(true)))
	if n := strings.Count(got, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want 1", n)
	}
	if n := strings.Count(got, "erp-btn--danger"); n != 4 {
		t.Errorf("danger buttons: got %d, want 4 (reverse, a partial reversal, close short, cancel)", n)
	}
	for _, want := range []string{`href="/sales-orders/1"`, `href="/customers/1"`, `href="/materials/1"`, `href="/stock-movements/1"`,
		`href="/billing/new?order=1"`, `href="/outbound-deliveries/1/partial"`} {
		if !strings.Contains(got, want) {
			t.Errorf("got no %s", want)
		}
	}
}

// TestOutboundShortfallReasonNotOptional: the close-short form's reason
// is not marked optional, as the API requires it once the tenant has
// shortfall reasons; the note is.
func TestOutboundShortfallReasonNotOptional(t *testing.T) {
	got := markup(t, outboundCloseShortForm(*outboundAction(OutboundCloseShort, false)))
	if n := strings.Count(got, `class="erp-opt"`); n != 1 {
		t.Errorf("fields marked optional: got %d, want 1 (the note alone)", n)
	}
}

// TestOutboundPartialItems: a partial goods issue shows what it issued of
// each item, in its unit; one the API gives no items for shows the dash.
func TestOutboundPartialItems(t *testing.T) {
	got := markup(t, outboundPartials(outboundPage(true).Partials))
	for _, want := range []string{"Item 1:", "Item 3:", "KG"} {
		if !strings.Contains(got, want) {
			t.Errorf("got no %q in %s", want, got)
		}
	}
	if got := markup(t, outboundIssued(nil)); got != markup(t, none) {
		t.Errorf("no items: got %s, want the dash", got)
	}
}

// TestOutboundTones: every status and picking status has its tone; one
// the workspace does not know is neutral, in its own word.
func TestOutboundTones(t *testing.T) {
	for name, tc := range map[string]struct {
		got, want string
	}{
		"created":      {outboundTone(Label{Key: i18n.OutboundStatusCreated}), ds.Info},
		"issued":       {outboundTone(Label{Key: i18n.OutboundStatusIssued}), ds.Success},
		"closed short": {outboundTone(Label{Key: i18n.OutboundStatusClosedShort}), ds.Warning},
		"unknown":      {outboundTone(Label{Raw: "lost"}), ds.Neutral},
		"picked":       {outboundPickingTone(Label{Key: i18n.OutboundPickingDone}), ds.Success},
		"partly":       {outboundPickingTone(Label{Key: i18n.OutboundPickingPartly}), ds.Warning},
		"none":         {outboundPickingTone(Label{Key: i18n.OutboundPickingNone}), ds.Neutral},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("tone: got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
