package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// materialFormComponents are the lane materialform's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func materialFormComponents() map[string]templ.Component {
	edit := materialFormEdit()
	unread := materialFormNew(false)
	unread.Plants, unread.PlantsOf, unread.PlantsUnread = nil, "", i18n.EntryLookupFailed
	none := materialFormNew(false)
	none.Plants = nil
	return map[string]templ.Component{
		"MaterialFormPage":                 MaterialFormPage(signedIn(), materialFormNew(false)),
		"material form refused":            materialFormPage(materialFormNew(true)),
		"material form edit":               materialFormPage(edit),
		"material form barred":             materialFormPage(MaterialForm{Barred: true, Edit: true}),
		"material form waiting":            materialFormPage(MaterialForm{Waiting: true, Edit: true, Number: "MA1", Change: "c1", ChangeNumber: "MC1", Type: "other"}),
		"material form waiting, no change": materialFormPage(MaterialForm{Waiting: true, Edit: true, Number: "MA1", Type: "service"}),
		"material form nowhere":            materialFormPage(MaterialForm{}),
		"material form plants unread":      materialFormPage(unread),
		"material form no plants":          materialFormPage(none),
		"MaterialFormView":                 MaterialFormView(materialFormNew(false)),
		"material form lists full":         materialFormButtons(MaterialForm{Texts: make([]MaterialFormLine, MaxMaterialFormTexts), Units: make([]MaterialFormLine, MaxMaterialFormUnits)}),
	}
}

// materialFormNew is a new material's form with a plant of two storage
// locations and a plant of none, a description line and a unit line: as
// opened, or refused, with everything that can be wrong said.
func materialFormNew(refused bool) MaterialForm {
	f := MaterialForm{Action: NewMaterialPath, Back: MaterialsPath, CSRF: "t", Key: "k", PlantsOf: "c1",
		Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, UnitOptions: []Option{{Value: "EA", Text: "EA Each"}},
		Values: map[string]string{FieldCompany: "c1", FieldMaterialFormDescription: "Bracket", FieldMaterialFormType: "trading_good",
			FieldMaterialFormBaseUnit: "EA", FieldMaterialFormGroup: "BRACKETS", FieldMaterialFormBatch: "true", FieldMaterialFormBase + "gtin": "4006381333931"},
		Plants: []MaterialFormPlant{{ID: "p1", Text: "P100 Hamburg", Chosen: true, Locations: []Option{{Value: "s1", Text: "S1 Main", Selected: true},
			{Value: "s2", Text: "S2 Yard"}}}, {ID: "p2", Text: "P200 Bremen"}},
		Texts: []MaterialFormLine{{No: 1, Values: map[string]string{FieldMaterialFormTextLang: "fr", FieldMaterialFormText: "Équerre"}}},
		Units: []MaterialFormLine{{No: 1, Values: map[string]string{FieldMaterialFormUnitCode: "BOX", FieldMaterialFormNumerator: "20",
			FieldMaterialFormDenominator: "1"}, Focus: true}}}
	if refused {
		r := refusal()
		f.Refusal, f.Changed, f.Confirm, f.Confirmed, f.Similar = &r, true, true, true, "Materials with this description exist: MA1 Bracket"
		f.PlantsSaid = &FormSaid{Key: i18n.MaterialFormProblemPlant}
		f.Errors = map[string]FormSaid{FieldMaterialFormGroup: {Key: i18n.MaterialFormGroupInvalid}, FieldMaterialFormBase + "gtin": {Code: "materials.other"}}
		f.Texts[0].Errors = map[string]i18n.Key{FieldMaterialFormText: i18n.MaterialFormTextNeeded}
		f.Units[0].Refused = []LineRefusal{{Field: i18n.MaterialFormMeasuresLabel, Why: FormSaid{Key: i18n.MaterialFormProblemMeasures}}}
	}
	return f
}

// materialFormEdit is a material's change.
func materialFormEdit() MaterialForm {
	f := materialFormNew(false)
	f.Edit, f.Number, f.ETag, f.Back, f.Type, f.BaseUnit, f.Serial = true, "MA000001", `"3"`, MaterialPath("m1"), "trading_good", "EA", true
	f.Companies = nil
	return f
}

// TestMaterialForm: a new material's form posts its key and the company
// its plants were drawn for, offers the company, type, base unit and the
// boxes that do not change, and ticks the plants and locations as given,
// a location valued by its plant; a change sends its ETag and shows what
// does not change as facts; what is wrong is said beside its field, the
// plants' refusal above them, the materials of the same description with
// the box that confirms; a page that holds no form holds none.
func TestMaterialForm(t *testing.T) {
	ctx := locale(t)
	html := func(c templ.Component) string {
		t.Helper()
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	fresh := html(materialFormPage(materialFormNew(false)))
	for _, want := range []string{`name="idempotency_key" type="hidden" value="k"`, `name="plants_of" type="hidden" value="c1"`, `name="legal_entity_id"`,
		`name="base_unit"`, `name="batch_managed"`, `value="p1/s1"`, `list="materialform-units"`, "Trading good", `id="materialform-add-unit"`, "Create the material"} {
		if !strings.Contains(fresh, want) {
			t.Errorf("a new material's form: no %s", want)
		}
	}
	for _, unwanted := range []string{`name="if_match"`, `name="confirm_duplicate"`} {
		if strings.Contains(fresh, unwanted) {
			t.Errorf("a new material's form: holds %s", unwanted)
		}
	}
	if save, add := strings.Index(fresh, `id="materialform-save"`), strings.Index(fresh, `id="materialform-add-text"`); save < 0 || add < save {
		t.Errorf("the buttons: the save at %d, the add at %d, want the save first", save, add)
	}
	refused := html(materialFormPage(materialFormNew(true)))
	for _, want := range []string{"Enter up to 9 capitals", "Refused by the ERP (materials.other).", "A plant is not an active plant", "Measures: A measure is not right",
		"Enter the description in this language.", "MA1 Bracket", `name="confirm_duplicate"`, "The company was changed"} {
		if !strings.Contains(refused, want) {
			t.Errorf("a refused form: no %q", want)
		}
	}
	edit := html(materialFormPage(materialFormEdit()))
	for _, want := range []string{`name="if_match" type="hidden" value="&#34;3&#34;"`, "MA000001", "Request the change", "Serial numbers", "Yes"} {
		if !strings.Contains(edit, want) {
			t.Errorf("a change's form: no %s", want)
		}
	}
	for _, unwanted := range []string{`name="legal_entity_id"`, `name="base_unit"`, `name="material_type"`, `name="batch_managed"`} {
		if strings.Contains(edit, unwanted) {
			t.Errorf("a change's form: offers %s", unwanted)
		}
	}
	waiting := html(materialFormPage(MaterialForm{Waiting: true, Edit: true, Number: "MA1", Change: "c1", ChangeNumber: "MC1"}))
	if !strings.Contains(waiting, `href="/materials/changes/c1"`) || strings.Contains(waiting, `id="materialform"`) {
		t.Error("a waiting material: want the link to its change and no form")
	}
	for name, f := range map[string]MaterialForm{"barred": {Barred: true}, "no company": {}} {
		if got := html(materialFormPage(f)); strings.Contains(got, `id="materialform"`) {
			t.Errorf("%s: the page holds the form", name)
		}
	}
	if got := html(materialFormButtons(MaterialForm{Texts: make([]MaterialFormLine, MaxMaterialFormTexts), Units: make([]MaterialFormLine, MaxMaterialFormUnits)})); strings.Contains(got, "materialform-add") {
		t.Error("full lists: offer another line")
	}
	if got := html(MaterialFormTypeText("other")); !strings.Contains(got, "other") {
		t.Errorf("an unknown type: got %q, want its code", got)
	}
	for name, tc := range map[string]struct{ got, want i18n.Key }{
		"measures": {MaterialFormLineLabel(MaterialFormUnitFields, "measures"), i18n.MaterialFormMeasuresLabel},
		"unit":     {MaterialFormLineLabel(MaterialFormUnitFields, "unit"), i18n.MaterialFormUnit},
		"other":    {MaterialFormLineLabel(MaterialFormTextFields, "other"), ""},
	} {
		if tc.got != tc.want {
			t.Errorf("MaterialFormLineLabel %s: got %q, want %q", name, tc.got, tc.want)
		}
	}
}
