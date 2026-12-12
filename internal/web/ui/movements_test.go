package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// movementComponents are the lane movements's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func movementComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Movements":                Movements(signedIn(), movementListOf(true)),
		"movements plain":          movementsPage(movementListOf(false)),
		"movements invalid":        movementsPage(MovementList{Invalid: true}),
		"movements refused":        movementsPage(MovementList{Refusal: &r}),
		"Movement":                 Movement(signedIn(), movementPageOf(true)),
		"movement plain":           movementDocument(movementPageOf(false)),
		"MovementFormPage":         MovementFormPage(signedIn(), movementFormFor("201", true)),
		"movement form transfer":   movementFormPage(movementFormFor("301", false)),
		"movement form stock type": movementFormPage(movementFormFor("321", false)),
		"movement form barred":     movementFormPage(MovementForm{Barred: true}),
		"movement form choose":     movementFormPage(movementChoices(false)),
		"movement form unknown":    movementFormPage(movementChoices(true)),
		"movement form lines max":  movementFormButtons(MovementForm{Lines: make([]MovementFormLine, MaxFormLines)}),
	}
}

// movementListOf is the list: a receipt of one item and a transfer of
// two materials of a type the catalog does not name, reversed, with
// filters, a material not known and a next page, for a person who may
// post; or one document of no lines without filters.
func movementListOf(full bool) MovementList {
	if !full {
		return MovementList{Rows: []MovementRow{{Path: "/stock-movements/1", Number: "4900000001", Movement: Label{Key: i18n.MovementKind561}, Posting: day}}}
	}
	return MovementList{New: NewMovementPath, More: "/stock-movements?page=t2",
		Filters: MovementFilters{Material: "MA9", Plant: "p1", Type: "561", Reason: "0010", MaterialError: i18n.MovementMaterialUnknown,
			Plants: []Option{{Value: "p1", Text: "P100 Toronto", Selected: true}},
			Types:  []LabelOption{{Value: "561", Label: Label{Key: i18n.MovementKind561}, Selected: true}, {Value: "999", Label: Label{Raw: "999"}}}},
		Rows: []MovementRow{
			{Path: "/stock-movements/1", Number: "4900000001", Movement: Label{Key: i18n.MovementKind561}, Posting: day, Company: "2000", Material: "MA1",
				Materials: 1, Where: "P100 P100S", Quantity: &MovementQuantity{"100", "EA"}, Text: "Opening stock"},
			{Path: "/stock-movements/2", Number: "4900000002", Movement: Label{Raw: "999 New movement"}, Reversal: true, Reversed: true, Posting: day,
				Company: "2000", Material: "MA1", Materials: 2, Where: "P100 P100S"}}}
}

// movementPageOf is a document: a scrapping just reversed by a reversal
// with a reason, everything linked, a line in transit and a refused
// reversal of it offered again with a reason that is none; or a document
// of one line with nothing more, read by a person who may open nothing.
func movementPageOf(full bool) MovementPage {
	line := MovementLine{No: 1, Item: 1, Material: "MA1", Description: "Bracket", Plant: "P100 Toronto", Location: "P100S Main store",
		StockType: Label{Key: i18n.GRStockUnrestricted}, Quantity: MovementQuantity{"-2", "EA"}, Entered: MovementQuantity{"2", "EA"}}
	if !full {
		return MovementPage{Number: "4900000001", Movement: Label{Key: i18n.MovementKind551}, Company: "2000", Year: 2026, Posting: day,
			By: Name{Text: "Avery"}, At: day, Lines: []MovementLine{line}}
	}
	r := refusal()
	line.MaterialRef, line.Center, line.Batch, line.Reason = "/materials/m1", "CC100", "L1", "0010 Damaged"
	line.Amount, line.Difference = &Money{"-5.00", "EUR"}, &Money{"0.00", "EUR"}
	transit := line
	transit.No, transit.InTransit, transit.StockType = 2, true, Label{Raw: "consignment"}
	return MovementPage{Number: "4900000003", Movement: Label{Key: i18n.MovementKind551}, Company: "2000", Year: 2026, Posting: day, Text: "Broken in store",
		Reason: "0020 Wrong count", Reference: "5000000077", By: Name{Text: "Clerk", Agent: true}, At: day, Entry: "/journal/entries/9",
		EntryNumber: "100000009", ReversalOf: "/stock-movements/1", OfNumber: "4900000001", ReversedBy: "/stock-movements/4", ByNumber: "4900000004",
		Source: "/purchasing/receipts?number=5000000077", Audit: "/reports/audit?object=3", Lines: []MovementLine{line, transit},
		LinePages: MovementLinePages{From: 41, Total: 120, Prev: "/stock-movements/3?lines=1", Next: "/stock-movements/3?lines=3"}, Reverse: &MovementReverseForm{Action: "/stock-movements/3/reverse", CSRF: "c", ETag: `"m3"`, Key: "k", Reason: "a b", ReasonError: i18n.MovementReasonInvalid},
		Done: i18n.MovementDoneReversed, Refusal: &r}
}

// movementFormFor is the form of the movement type: sent, with a value
// and an error on every field, a line just added and the API's refusal;
// or fresh.
func movementFormFor(kind string, sent bool) MovementForm {
	f := MovementForm{Type: kind, Kind: Label{Key: i18n.MovementKind201}, CSRF: "c", Key: "k", Values: map[string]string{},
		Lines: []MovementFormLine{{No: 1, Values: map[string]string{}}},
		Lists: MovementLists{Materials: []Option{{Value: "MA1", Text: "MA1 Bracket"}}, Plants: []Option{{Value: "P100", Text: "P100 Toronto"}},
			Locations: []Option{{Value: "P100S", Text: "P100S Main store"}}, Centers: []Option{{Value: "CC100", Text: "CC100 Store"}},
			Units: []Option{{Value: "EA", Text: "EA Each"}}}}
	if !sent {
		return f
	}
	r := refusal()
	f.Refusal, f.LinesError = &r, i18n.MovementLinesNeeded
	f.Values = map[string]string{FieldMovementCenter: "CC9", FieldMovementReason: "0010", FieldMovementText: "Broken"}
	f.Errors = map[string]i18n.Key{FieldMovementCenter: i18n.MovementCenterUnknown}
	f.Lines = []MovementFormLine{{No: 1, Values: map[string]string{FieldMovementMaterial: "MA9", FieldMovementQuantity: "two"},
		Errors: map[string]i18n.Key{FieldMovementMaterial: i18n.MovementMaterialUnknown, FieldMovementQuantity: i18n.EntryQuantityInvalid}},
		{No: 2, Values: map[string]string{}, Focus: true}}
	return f
}

// movementChoices is the page that offers the movement types, saying,
// when unknown, that the address named one the form does not post.
func movementChoices(unknown bool) MovementForm {
	f := MovementForm{Unknown: unknown}
	for _, kind := range MovementPostable {
		f.Choices = append(f.Choices, MovementChoice{Type: kind, Label: Label{Raw: kind}, Path: NewMovementFor(kind)})
	}
	return f
}

// TestMovementForms: the lane's writes are real forms that post the
// CSRF token and an idempotency key; the movement's form its type and
// what the type asks of its header besides its lines, the reversal the
// document's ETag as If-Match and its reason.
func TestMovementForms(t *testing.T) {
	full := movementPageOf(true)
	lines := " item_material item_plant item_location item_quantity item_unit line_remove"
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"an issue": {movementFormOf(movementFormFor("201", true)), "/stock-movements/new?type=201",
			"csrf_token idempotency_key type cost_center reason header_text" + lines + lines},
		"a transfer between plants": {movementFormOf(movementFormFor("301", false)), "/stock-movements/new?type=301",
			"csrf_token idempotency_key type to_plant to_location reason header_text" + lines},
		"a transfer between locations": {movementFormOf(movementFormFor("311", false)), "/stock-movements/new?type=311",
			"csrf_token idempotency_key type to_location reason header_text" + lines},
		"an initial entry": {movementFormOf(movementFormFor("561", false)), "/stock-movements/new?type=561",
			"csrf_token idempotency_key type reason header_text" + lines},
		"reverse": {movementReverseForm(*full.Reverse), "/stock-movements/3/reverse", "csrf_token if_match idempotency_key reason"},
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
			if got, has := values[FieldIfMatch]; has && got != `"m3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestMovementPages: the list and a document say what the API gave, a
// quantity with its unit and a value with its currency as given; the
// form offers the types by group, and a barred person gets no form.
func TestMovementPages(t *testing.T) {
	for name, tc := range map[string]struct {
		page templ.Component
		want []string
	}{
		"the list": {movementsPage(movementListOf(true)), []string{"Post a movement", "No material has this number.",
			"4900000001 Initial entry of stock (561)", "2000 MA1 P100 P100S 100 EA", "Opening stock", "999 New movement", "2 materials", "Reversed"}},
		"a document": {movementDocument(movementPageOf(true)), []string{"Material document 4900000003", "Scrapping (551)", "Reverse this document",
			"Reason for the reversal 0020 Wrong count", "Posted for 5000000077", "Reverses 4900000001", "Reversed by 4900000004",
			"Journal entry 100000009", "Show the goods receipt", "Lines 41 to 42 of 120", "(2) EA 2 EA (5.00) EUR 0.00 EUR Unrestricted P100 Toronto P100S Main store CC100 L1 0010 Damaged", "consignment In transit",
			"A reason's code is 1 to 10 capitals"}},
		"the types": {movementFormPage(movementChoices(true)), []string{"This movement type is not posted here", "Receipts without a purchase order",
			"Issues", "Transfers between stock types"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := plain(t, tc.page)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("got %q, want it to hold %q", got, want)
				}
			}
		})
	}
	if form := find(parse(t, locale(t), movementFormPage(MovementForm{Barred: true})), "form"); form != nil {
		t.Error("barred: got a form, want none")
	}
	if got := plain(t, movementFormButtons(MovementForm{Lines: make([]MovementFormLine, MaxFormLines)})); strings.Contains(got, "Add a line") {
		t.Errorf("a form of %d lines: got %q, want no way to another", MaxFormLines, got)
	}
}

// TestMovementPaths: the list's address with its filters and a page.
func TestMovementPaths(t *testing.T) {
	t.Parallel()
	if got, want := MovementsWith(url.Values{"type": {"561"}, "page": {"t2"}}), "/stock-movements?page=t2&type=561"; got != want {
		t.Errorf("the list with its filters: got %q, want %q", got, want)
	}
	if got, want := MovementsWith(nil), MovementsPath; got != want {
		t.Errorf("the list: got %q, want %q", got, want)
	}
}
