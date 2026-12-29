package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// orderChangeComponents are the lane orderchanges's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func orderChangeComponents() map[string]templ.Component {
	r := refusal()
	order := POChangeOrder{ID: "0192", Number: "4500000001"}
	return map[string]templ.Component{
		"POChanges":             POChanges(signedIn(), poChangeList()),
		"po changes empty":      POChanges(signedIn(), POChangeList{Order: order, Unreleased: true}),
		"po changes refused":    POChanges(signedIn(), POChangeList{Order: order, Refusal: &r}),
		"POChange":              POChange(signedIn(), poChangePage(true)),
		"po change plain":       POChange(signedIn(), poChangePage(false)),
		"POChangeFormPage":      POChangeFormPage(signedIn(), poChangeFormOf(true)),
		"po change form new":    POChangeFormPage(signedIn(), poChangeFormOf(false)),
		"po change form barred": POChangeFormPage(signedIn(), POChangeForm{Barred: true}),
		"po change form closed": POChangeFormPage(signedIn(), POChangeForm{Order: order, Edit: true, Back: "/back", Closed: i18n.POChangeNotDraft}),
	}
}

// poChangeList is an order's changes: one applied that made a revision,
// one waiting, a draft, one rejected and one in a status the workspace
// does not know, with a next page and the way to a new one.
func poChangeList() POChangeList {
	before, after, made := Money{Amount: "135.00", Currency: "EUR"}, Money{Amount: "1215.00", Currency: "EUR"}, int32(2)
	row := func(status i18n.Key, revision *int32) POChangeRow {
		return POChangeRow{Path: "/purchasing/orders/0192/changes/0193", Reason: "Paper for the whole year", Status: Label{Key: status}, Base: 1, Revision: revision,
			Before: before, After: after, By: Name{Text: "Avery"}, At: day}
	}
	held := row("", nil)
	held.Status = Label{Raw: "on_hold"}
	return POChangeList{Order: POChangeOrder{ID: "0192", Number: "4500000001"}, More: "/purchasing/orders/0192/changes?page=t2",
		New: NewPurchaseOrderChangePath("0192"), Rows: []POChangeRow{row(i18n.POChangeStatusApplied, &made), row(i18n.POChangeStatusPending, nil),
			row(i18n.POChangeStatusDraft, nil), row(i18n.POChangeStatusRejected, nil), held}}
}

// poChangePage is a change: a draft with its decisions, its approval
// request, an item on each side alone and a notice of what was done and
// refused, or an applied one with nothing to decide.
func poChangePage(full bool) POChangePage {
	values := func(quantity string) *POChangeValues {
		return &POChangeValues{Description: "Paper", Quantity: quantity, Unit: "EA", Price: Money{Amount: "12.00", Currency: "EUR"}, Per: 1, TaxCode: "V1",
			Delivery: &day, Account: "520000 Office supplies"}
	}
	made := int32(2)
	c := POChangePage{Order: POChangeOrder{ID: "0192", Number: "4500000001"}, Reason: "Paper for the whole year", Status: Label{Key: i18n.POChangeStatusApplied},
		Base: 1, Revision: &made, OrderRevision: 2, Before: Money{Amount: "135.00", Currency: "EUR"}, After: Money{Amount: "1215.00", Currency: "EUR"},
		By: Name{Text: "Avery"}, At: day, OrderDate: day, OrderDateN: day, Term: "NT30", TermN: "NT30",
		Items: []POChangeItem{{No: 1, Now: values("10"), Change: values("100")}}}
	if full {
		r := refusal()
		act := POChangeAction{Action: "/act", CSRF: "c", ETag: `"3"`, Key: "k"}
		c.Status, c.Revision, c.Approval, c.Edit, c.Submit, c.Cancel = Label{Key: i18n.POChangeStatusDraft}, nil, "/approvals/0194", "/edit", &act, &act
		c.Done, c.Refusal = i18n.POChangeDoneSaved, &r
		c.Items = append(c.Items, POChangeItem{No: 2, Now: &POChangeValues{Description: "Toner", Quantity: "5", Unit: "KG", Per: 1}},
			POChangeItem{No: 3, Change: values("1")})
	}
	return c
}

// poChangeFormOf is the form with two items and two lines to add: a
// draft's, refused, with what is wrong with its fields, an item taken
// out and what the API refused of the lines; or a new change's, fresh.
func poChangeFormOf(full bool) POChangeForm {
	item := func(no int, description string) POChangeLine {
		return POChangeLine{No: no, Unit: "EA", Values: map[string]string{FieldPOChangeDescription: description, FieldPOChangeQuantity: "10",
			FieldPOChangePrice: "12.00", FieldPOChangePer: "1", FieldPOChangeTaxCode: "V1", FieldPOChangeDelivery: "2026-04-01"}}
	}
	f := POChangeForm{Order: POChangeOrder{ID: "0192", Number: "4500000001"}, Back: "/back", Action: "/send", CSRF: "c", Key: "k", Currency: "EUR",
		OrderDate: "2026-03-01", Term: "NT30", Picks: poChangePicksOf(), Items: []POChangeLine{item(1, "Paper"), item(2, "Toner")}, Added: []POChangeLine{{No: 1}, {No: 2}}}
	if full {
		r := refusal()
		f.Edit, f.ETag, f.Reason, f.Refusal, f.ItemsError = true, `"3"`, "Paper for the whole year", &r, i18n.POChangeRemoveLast
		f.Errors = map[string]i18n.Key{FieldPOChangeReason: i18n.POChangeReasonNeeded, FieldPOChangeTerm: i18n.POChangeTermInvalid}
		f.Items[0].Errors = map[string]i18n.Key{FieldPOChangeQuantity: i18n.POChangeQuantityInvalid}
		f.Items[0].Refused = []POChangeRefused{{Field: "quantity", Reason: "procurement.invalid_change"}, {Reason: "procurement.invalid_change"}}
		f.Items[1].Remove = true
		f.Added[0].Values = map[string]string{POChangeAdded + FieldPOChangeDescription: "Ink", FieldPOChangeUnit: "EA", FieldPOChangeAccount: "999999"}
		f.Added[0].Errors = map[string]i18n.Key{FieldPOChangeAccount: i18n.EntryAccountUnknown}
	}
	return f
}

// TestPOChangeViews: the list names its order and links each change; a
// change's page shows both sides of an item, which side lacks one, its
// approval request and its decisions; the applied one offers nothing.
func TestPOChangeViews(t *testing.T) {
	for name, tc := range map[string]struct {
		view  templ.Component
		wants []string
		lacks []string
	}{
		"list": {POChanges(signedIn(), poChangeList()), []string{"Purchase orders", "4500000001", "Changes to the order", "Propose a change",
			"Paper for the whole year Applied 1 2 135.00 EUR 1,215.00 EUR Avery", "Waiting for approval", "Draft", "Rejected", "on_hold"}, nil},
		"list of an order not released": {POChanges(signedIn(), POChangeList{Unreleased: true}), []string{"Only a released order takes a change.",
			"No change has been proposed for this order."}, []string{"Propose a change"}},
		"draft": {POChange(signedIn(), poChangePage(true)), []string{"Order change", "Draft", "Total before 135.00 EUR", "Total after 1,215.00 EUR",
			"Based on revision 1", "Open the approval request", "1 Order now Paper 10 EA", "1 This change Paper 100 EA", "2 This change Not in this change",
			"3 Order now Not in the order now", "520000 Office supplies", "Edit the change", "Submit the change", "Cancel the change", "The change is saved.",
			"at revision 2"}, []string{"Made revision"}},
		"applied": {POChange(signedIn(), poChangePage(false)), []string{"Applied", "Made revision 2"},
			[]string{"Submit the change", "Cancel the change", "Edit the change", "Open the approval request"}},
		"form barred": {POChangeFormPage(signedIn(), POChangeForm{Barred: true}), []string{"You cannot change purchase orders"}, []string{"Draft the change"}},
		"form closed": {POChangeFormPage(signedIn(), POChangeForm{Edit: true, Closed: i18n.POChangeNotDraft, Back: "/back"}),
			[]string{"Only a draft is edited.", "Back to the change"}, []string{"Save the draft"}},
	} {
		t.Run(name, func(t *testing.T) {
			text := textOf(t, tc.view)
			for _, want := range tc.wants {
				if !strings.Contains(text, want) {
					t.Errorf("got %q, want %q in it", text, want)
				}
			}
			for _, not := range tc.lacks {
				if strings.Contains(text, not) {
					t.Errorf("got %q in the page, want it absent", not)
				}
			}
		})
	}
}

// TestPOChangeForms: every form of the lane posts the CSRF token and its
// own idempotency key, a draft's also the change's ETag; the form holds
// an item's fields once for each item and an added item's for each line,
// and ticks the item taken out.
func TestPOChangeForms(t *testing.T) {
	item, added := strings.Join(POChangeItemFields, " ")+" item_remove", strings.Join(POChangeAddFields, " ")
	lines := " " + item + " " + item + " " + added + " " + added
	header := " reason order_date payment_term_code"
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new":    {poChangeForm(poChangeFormOf(false), ds.Button{Label: ds.Raw("Back"), Href: "/back"}), "/send", "csrf_token idempotency_key" + header + lines},
		"edit":   {poChangeForm(poChangeFormOf(true), ds.Button{Label: ds.Raw("Back"), Href: "/back"}), "/send", "csrf_token if_match idempotency_key" + header + lines},
		"submit": {POChange(signedIn(), poChangePage(true)), "/act", "csrf_token if_match idempotency_key"},
	} {
		t.Run(name, func(t *testing.T) {
			var form *html.Node
			walkAll(parse(t, locale(t), tc.form), func(n *html.Node) {
				if a, _ := attr(n, "action"); n.Data == "form" && a == tc.action && form == nil {
					form = n
				}
			})
			if form == nil {
				t.Fatalf("no form posts to %s", tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("if_match: got %q, want the change's ETag", got)
			}
		})
	}
	body := textOf(t, poChangeForm(poChangeFormOf(true), ds.Button{Label: ds.Raw("Back"), Href: "/back"}))
	for _, want := range []string{"Item 1 (EA)", "New item 1", "Only the order's last items are taken out", "The ERP refused this item's quantity (procurement.invalid_change).",
		"The ERP refused this item (procurement.invalid_change).", "No account of the company's chart has this number.", "Give the reason for the change."} {
		if !strings.Contains(body, want) {
			t.Errorf("the refused form: got %q, want %q in it", body, want)
		}
	}
	ticked := 0
	walkAll(parse(t, locale(t), poChangeForm(poChangeFormOf(true), ds.Button{Label: ds.Raw("Back"), Href: "/back"})), func(n *html.Node) {
		if _, checked := attr(n, "checked"); checked {
			if v, _ := attr(n, "value"); v == "2" {
				ticked++
			}
		}
	})
	if ticked != 1 {
		t.Errorf("items taken out: got %d ticked, want item 2 alone", ticked)
	}
}
