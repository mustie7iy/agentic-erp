package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// orderFormComponents are the lane orderform's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func orderFormComponents() map[string]templ.Component {
	return map[string]templ.Component{
		"POFormPage":           POFormPage(signedIn(), poFormOf2(false)),
		"order form refused":   poFormPage(poFormOf2(true)),
		"order form edit":      poFormPage(poFormEdit()),
		"order form barred":    poFormPage(POForm{Barred: true, Edit: true}),
		"order form too long":  poFormPage(POForm{TooLong: true, Edit: true, Number: "4500000001", Back: PurchaseOrderPath("7")}),
		"order form nowhere":   poFormPage(POForm{}),
		"POFormView":           POFormView(poFormOf2(false)),
		"POFormSuggestions":    POFormSuggestions(POFormLists{Suppliers: []Option{{Value: "100001", Text: "100001 Acme"}}, Plants: []Option{{Value: "P1", Text: "P1 Hamburg"}}}),
		"order form lines max": poFormButtons(POForm{Lines: make([]POFormLine, MaxFormLines)}),
	}
}

// poFormOf2 is a new order's form of two lines: as opened from a
// requisition, or refused, with everything that can be wrong said.
func poFormOf2(refused bool) POForm {
	f := POForm{Action: NewPurchaseOrderPath, Back: PurchaseOrdersPath, CSRF: "t", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		FilledFor: "c1", FilledOn: "2026-03-10", Requisition: "0192-r", Focus: true, Suggest: POFormSuggestionsFor("c1"),
		Values:   map[string]string{FieldSupplier: "100001", FieldCurrency: "EUR", FieldPOOrderDate: "2026-03-10", FieldPODefault + FieldPOPlant: "P1"},
		Accounts: []Option{{Value: "520000", Text: "520000 Office supplies"}},
		Lines: []POFormLine{{No: 1, Values: map[string]string{FieldPODescription: "Paper", FieldPOQuantity: "10", FieldPOUnit: "EA"}, Kept: "5|"},
			{No: 2, Values: map[string]string{}, Focus: true}}}
	if refused {
		r := refusal()
		f.Local, f.Changed, f.Focus, f.Refusal, f.LinesError = "EUR", true, false, &r, i18n.POFormLinesNeeded
		f.Errors = map[string]POFormSaid{FieldSupplier: {Key: i18n.POFormSupplierUnknown}, FieldCurrency: {Code: "procurement.other"}}
		f.Lines[0].Errors = map[string]i18n.Key{FieldPOPrice: i18n.POFormPriceNeeded}
		f.Lines[0].Refused = []POFormRefusal{{Field: i18n.POFormTaxCode, Why: POFormSaid{Key: i18n.POFormProblemTaxCode}}, {Why: POFormSaid{Code: "procurement.other"}}}
	}
	return f
}

// poFormEdit is a draft's change, just saved.
func poFormEdit() POForm {
	f := poFormOf2(false)
	f.Edit, f.Done, f.Number, f.ETag, f.Back, f.Requisition = true, true, "4500000001", `"3"`, PurchaseOrderPath("7"), ""
	f.Total = &Money{Amount: "120.00", Currency: "EUR"}
	return f
}

// TestPOForm: the form posts its key, a change its ETag, a new order the
// company it was filled for; each line's kept values go with it in order;
// a new order's supplier is focused when it opens; the save is the
// form's first button; what is wrong is said beside its field, a refusal
// the catalog does not explain with its code; a draft's total is the
// API's; a page that holds no form holds none.
func TestPOForm(t *testing.T) {
	ctx := locale(t)
	html := func(c templ.Component) string {
		t.Helper()
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	fresh := html(poFormPage(poFormOf2(false)))
	for _, want := range []string{`name="idempotency_key" type="hidden" value="k"`, `name="filled_for" type="hidden" value="c1"`, `name="requisition" type="hidden" value="0192-r"`,
		`name="item_kept" type="hidden" value="5|"`, `hx-get="/purchasing/orders/new/suggestions?legal_entity_id=c1"`, `list="poform-materials"`,
		`href="/purchasing/requisitions/0192-r"`, `type="date"`, `name="default_item_plant"`} {
		if !strings.Contains(fresh, want) {
			t.Errorf("a new order's form: no %s", want)
		}
	}
	if strings.Contains(fresh, `name="if_match"`) {
		t.Error("a new order's form: sends an If-Match")
	}
	if save, add := strings.Index(fresh, `id="poform-save"`), strings.Index(fresh, `id="poform-add"`); save < 0 || add < save {
		t.Errorf("the buttons: the save at %d, the add at %d, want the save first", save, add)
	}
	if !strings.Contains(fresh, `autofocus`) {
		t.Error("a form just opened: nothing focused")
	}
	refused := html(poFormPage(poFormOf2(true)))
	for _, want := range []string{"No supplier has this number", "Refused by the ERP (procurement.other).", "Enter the price.",
		"Tax code: The company has no input tax code", "This line: Refused by the ERP (procurement.other).", "An order has at least one line.",
		"The company was changed", "The company&#39;s currency is EUR."} {
		if !strings.Contains(refused, want) {
			t.Errorf("a refused form: no %q", want)
		}
	}
	edit := html(poFormPage(poFormEdit()))
	for _, want := range []string{`name="if_match" type="hidden" value="&#34;3&#34;"`, "4500000001", "Total as last saved", "120.00", "The draft is saved."} {
		if !strings.Contains(edit, want) {
			t.Errorf("a draft's form: no %s", want)
		}
	}
	if strings.Contains(edit, `name="legal_entity_id"`) || strings.Contains(edit, `name="filled_for"`) {
		t.Error("a draft's form: offers a company")
	}
	for name, f := range map[string]POForm{"barred": {Barred: true}, "too long": {TooLong: true, Edit: true}, "no company": {}} {
		if got := html(poFormPage(f)); strings.Contains(got, "<form") && strings.Contains(got, `id="poform"`) {
			t.Errorf("%s: the page holds the form", name)
		}
	}
	if got := html(poFormButtons(POForm{Lines: make([]POFormLine, MaxFormLines)})); strings.Contains(got, "poform-add") {
		t.Error("a full form: offers another line")
	}
	if POFormLabel("account_assignment") != i18n.POFormCostCenter || POFormLabel("quantity.unit") != i18n.POFormUnit || POFormLabel("nothing") != "" {
		t.Error("POFormLabel: a field's label is not its column's")
	}
	if got, want := NewPurchaseOrderFor("r1"), "/purchasing/orders/new?requisition=r1"; got != want {
		t.Errorf("NewPurchaseOrderFor: got %q, want %q", got, want)
	}
}
