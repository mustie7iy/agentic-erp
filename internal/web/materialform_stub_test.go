package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// materialFormStub is the API of a tenant as a stub answers it for the
// material's form: company 2000 and 3000, plant P100 of company 2000 with
// its active storage location S1, an inactive one S9 and an inactive
// plant P900, units EA (and OLD, retired), and material MA000001 of
// company 2000 kept at P100 and at a plant of company 3000.
type materialFormStub struct {
	*stubbed
	company, other, plant, location, idle, idlePlant, material, otherPlant uuid.UUID
	sent                                                                   *string
}

// materialWriters may write materials and read what the form reads.
var materialWriters = []string{permMaterialWrite, permReadMaterials, permReadCompanies}

// newMaterialFormStub is the stub for a person holding the permissions.
func newMaterialFormStub(t *testing.T, permissions ...string) materialFormStub {
	t.Helper()
	o := materialFormStub{company: uuid.New(), other: uuid.New(), plant: uuid.New(), location: uuid.New(), idle: uuid.New(), idlePlant: uuid.New(),
		material: uuid.New(), otherPlant: uuid.New(), sent: new(string)}
	idle := strings.Replace(orgUnitJSON(o.idle, o.company, "storage_location", "S9", o.plant.String()), `"active"`, `"inactive"`, 1)
	idlePlant := strings.Replace(orgUnitJSON(o.idlePlant, o.company, "plant", "P900", ""), `"active"`, `"inactive"`, 1)
	o.stubbed = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(o.company, "2000", "Acme GmbH", "DE", "EUR")+`,`+
			companyJSON(o.other, "3000", "Maple Ltd", "CA", "CAD")+`]}`),
		"GET /v1/org-units": answer(200, `{"items":[`+orgUnitJSON(o.plant, o.company, "plant", "P100", "")+`,`+idle+`,`+idlePlant+`,`+
			orgUnitJSON(o.location, o.company, "storage_location", "S1", o.plant.String())+`]}`),
		"GET /v1/units-of-measure": answer(200, `{"items":[{"code":"EA","name":"Each","standard":true,"retired":false},{"code":"OLD","name":"Old","standard":false,"retired":true}]}`),
	}}
	o.gives(t, o.stubMaterial("active"))
	mt := o.stubMaterial("pending")
	created, err := mt.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	o.routes["POST /v1/materials"] = o.record(answer(201, string(created)))
	o.routes["PATCH /v1/materials/"] = o.record(o.routes["GET /v1/materials/"])
	return o
}

// record records the request's If-Match and body in sent, then answers
// with next.
func (o materialFormStub) record(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub
		*o.sent = r.Header.Get("If-Match") + " " + string(body)
		next(w, r)
	}
}

// stubMaterial is the stub's material in the status: a French further
// description, the base unit's gross weight, an alternative unit BOX of
// 20 with its GTIN, kept at P100 in S1 and at a plant of company 3000.
func (o materialFormStub) stubMaterial(status string) gen.Material {
	at := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	return gen.Material{ID: o.material, Version: 1, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at, Number: "MA000001", LegalEntityID: o.company,
		CompanyCode: "2000", Description: "Bracket", DescriptionLanguage: "en", DefaultLanguage: "en",
		Descriptions: []gen.MaterialDescription{{Language: "en", Description: "Bracket"}, {Language: "fr", Description: "Équerre"}},
		BaseUnit:     "EA", BaseUnitName: "Each", BaseUnitMeasures: gen.MaterialUnitMeasures{GrossWeight: gen.NewOptString("2.5"), WeightUnit: gen.NewOptString("KG")},
		MaterialType: "trading_good", MaterialGroup: "BRACKETS", Status: status,
		Plants: []gen.MaterialPlant{{PlantID: o.plant, PlantCode: "P100", PlantName: "Unit", LegalEntityID: o.company, CompanyCode: "2000",
			StorageLocations: []gen.MaterialStorageLocation{{StorageLocationID: o.location, Code: "S1", Name: "Unit"}}},
			{PlantID: o.otherPlant, PlantCode: "P300", PlantName: "Unit", LegalEntityID: o.other, CompanyCode: "3000",
				StorageLocations: []gen.MaterialStorageLocation{{StorageLocationID: o.idle, Code: "S3", Name: "Unit"}}}},
		AlternativeUnits: []gen.MaterialUnit{{Unit: "BOX", UnitName: "Box", Numerator: 20, Denominator: 1,
			Measures: gen.MaterialUnitMeasures{Gtin: gen.NewOptString("4006381333931")}}}}
}

// gives makes the stub's material mt, at ETag "1".
func (o materialFormStub) gives(t *testing.T, mt gen.Material) {
	t.Helper()
	body := answerOf(t, &mt)
	o.routes["GET /v1/materials/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"1"`)
		body(w, r)
	}
}

// materialSent is the form at path as the browser holds it, with the
// fields set (an empty value removes the field).
func materialSent(t *testing.T, b *browser, path string, set url.Values) url.Values {
	t.Helper()
	action, _, _ := strings.Cut(path, "?")
	v := formValues(b.get(path).page(t).form(action))
	for k, vs := range set {
		if len(vs) == 1 && vs[0] == "" {
			v.Del(k)
			continue
		}
		v[k] = vs
	}
	return v
}

// TestMaterialFormNewStubbed: a new material's form offers the first
// company's active plants and storage locations and the units not
// retired; sent, the material goes as typed, a location ticking its
// plant and the measures as the API's decimals, and the person goes to
// it. What is wrong is said before anything is sent; a line is added;
// the company chosen with htmx swaps the form alone, without it the form
// is drawn for it and not sent; the API's refusals are said by field,
// a duplicate description with the materials it names and the box that
// confirms it; a failure of the API is its own page.
func TestMaterialFormNewStubbed(t *testing.T) {
	t.Parallel()
	o := newMaterialFormStub(t, materialWriters...)
	_, b, token := stubStack(t, o.stubbed)
	p := b.get(ui.NewMaterialPath).page(t)
	holds(t, "the new form", p.mainText(), "New material", "P100 Unit", "S1 Unit")
	v := formValues(p.form(ui.NewMaterialPath))
	for name, want := range map[string]string{ui.FieldMaterialFormType: "trading_good", ui.FieldMaterialFormPlantsOf: v.Get(ui.FieldCompany)} {
		if got := v.Get(name); got != want || got == "" {
			t.Errorf("the new form, %s: got %q, want %q", name, got, want)
		}
	}
	// The codes in the page's text, where "P100 Unit" and "S1 Unit" are
	// found above: the raw page also holds random tokens (the form's key, a
	// CSRF token), in which "S9" turned up once (the suite of 13 December,
	// cisplit3's gate), as "M2" had in the valuation's test.
	for _, not := range []string{"S9", "P900"} {
		if strings.Contains(p.mainText(), not) {
			t.Errorf("the new form: offers %s", not)
		}
	}
	if strings.Contains(b.get(ui.NewMaterialPath).body, `value="OLD"`) {
		t.Errorf(`the new form: offers value="OLD"`)
	}
	path := ui.NewMaterialPath + "?" + ui.FieldCompany + "=" + o.company.String()
	good := url.Values{"csrf_token": {token}, ui.FieldMaterialFormDescription: {"Bracket"}, ui.FieldMaterialFormBaseUnit: {"ea"}, ui.FieldMaterialFormGroup: {"brackets"},
		ui.FieldMaterialFormLanguage: {"en"}, ui.FieldMaterialFormBatch: {"true"}, ui.FieldMaterialFormBase + "gross_weight": {"2.50"},
		ui.FieldMaterialFormBase + "weight_unit": {"kg"}, ui.FieldMaterialFormReason: {"New line"},
		ui.FieldMaterialFormLocation: {ui.MaterialFormLocationValue(o.plant.String(), o.location.String())},
		ui.FieldMaterialFormTextLang: {"fr", ""}, ui.FieldMaterialFormText: {"Équerre", ""},
		ui.FieldMaterialFormUnitCode: {"box"}, ui.FieldMaterialFormNumerator: {"20"}, ui.FieldMaterialFormDenominator: {"1"},
		ui.FieldMaterialFormUnit + "gtin": {"4006381333931"}}
	r := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, good))
	if r.status != http.StatusSeeOther || r.location() != ui.MaterialPath(o.material.String())+"?done=saved" {
		t.Fatalf("a new material: got %d to %q, want its page: %s", r.status, r.location(), r.body)
	}
	holds(t, "the material sent", *o.sent, `"legal_entity_id":"`+o.company.String(), `"base_unit":"EA"`, `"material_group":"BRACKETS"`,
		`"description_language":"en"`, `"batch_managed":true`, `"gross_weight":"2.50","weight_unit":"KG"`, `"plant_id":"`+o.plant.String()+`","storage_location_ids":["`+o.location.String(),
		`"descriptions":[{"language":"fr","description":"Équerre"}]`, `"unit":"BOX","numerator":20,"denominator":1,"measures":{"gtin":"4006381333931"}`, `"reason":"New line"`)
	if strings.Contains(*o.sent, "confirm_duplicate") || strings.Contains(*o.sent, "serial_managed") {
		t.Errorf("a new material: sent a box not ticked: %s", *o.sent)
	}
	materialNewChecks(t, o, b, path, good)
	materialNewRefusals(t, o, b, path, good)
}

// materialNewChecks: the form's own checks, its lines added and its
// company chosen.
func materialNewChecks(t *testing.T, o materialFormStub, b *browser, path string, good url.Values) {
	t.Helper()
	*o.sent = ""
	bad := url.Values{ui.FieldMaterialFormDescription: {strings.Repeat("x", 201)}, ui.FieldMaterialFormGroup: {"too long group"}, ui.FieldMaterialFormLanguage: {"EN"},
		ui.FieldMaterialFormBaseUnit: {"each one"}, ui.FieldMaterialFormBase + "gtin": {"123"}, ui.FieldMaterialFormBase + "volume": {"-1"},
		ui.FieldMaterialFormBase + "volume_unit": {"m 3"}, ui.FieldMaterialFormReason: {strings.Repeat("x", 501)}, ui.FieldMaterialFormType: {""},
		ui.FieldMaterialFormTextLang: {"", "FR"}, ui.FieldMaterialFormText: {"Équerre", strings.Repeat("x", 201)},
		ui.FieldMaterialFormUnitCode: {"", "b x"}, ui.FieldMaterialFormNumerator: {"0", "2"}, ui.FieldMaterialFormDenominator: {"x", "1"},
		ui.FieldMaterialFormUnit + "gtin": {"", ""}}
	for k, vs := range good {
		if _, set := bad[k]; !set {
			bad[k] = vs
		}
	}
	wrong := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, bad))
	status(t, "a form with everything wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "a form with everything wrong", wrong.page(t).mainText(), "A text has at most 200 characters.", "Enter up to 9 capitals", "Enter a language code",
		"A unit has 1 to 6 capital letters", "Enter 8, 12, 13 or 14 digits.", "Enter a number of up to ten digits", "A reason has at most 500",
		"Choose the material type.", "Enter the language.", "Enter the unit.", "Enter a whole number from 1 to 1000000.")
	empty := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, url.Values{ui.FieldMaterialFormDescription: {""}, ui.FieldMaterialFormGroup: {""},
		ui.FieldMaterialFormBaseUnit: {""}, ui.FieldMaterialFormTextLang: {"fr"}, ui.FieldCompany: {"x"}}))
	status(t, "a form with nothing typed", empty, http.StatusUnprocessableEntity)
	holds(t, "a form with nothing typed", empty.page(t).mainText(), "Enter what the material is.", "Enter the material group.", "Enter the unit.",
		"Enter the description in this language.", "Choose the company.")
	if *o.sent != "" {
		t.Errorf("a form with something wrong: sent %s", *o.sent)
	}
	// The good form has two lines of descriptions (one empty) and one of units.
	for op, tc := range map[string]struct {
		field string
		want  int
	}{ui.OpMaterialFormAddText: {ui.FieldMaterialFormTextLang, 3}, ui.OpMaterialFormAddUnit: {ui.FieldMaterialFormUnitCode, 2}} {
		more := materialSent(t, b, path, good)
		more.Set(ui.FieldOp, op)
		got := b.do(http.MethodPost, ui.NewMaterialPath, more)
		status(t, "a line added", got, http.StatusOK)
		if n := len(formValues(got.page(t).form(ui.NewMaterialPath))[tc.field]); n != tc.want {
			t.Errorf("%s: got %d lines, want %d", op, n, tc.want)
		}
	}
	hx, headers := asHTMX(materialSent(t, b, path, url.Values{ui.FieldCompany: {o.other.String()}}), ui.OpCompany)
	swap := b.do(http.MethodPost, ui.NewMaterialPath, hx, headers...)
	if swap.status != http.StatusOK || strings.Contains(swap.body, "<main") || !strings.Contains(swap.body, `id="materialform"`) {
		t.Errorf("the company chosen with htmx: got %d %.80q, want the form alone", swap.status, swap.body)
	}
	switched := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, url.Values{ui.FieldCompany: {o.other.String()}}))
	status(t, "the company changed without htmx", switched, http.StatusUnprocessableEntity)
	holds(t, "the company changed without htmx", switched.page(t).mainText(), "tick its plants")
}

// materialNewRefusals: the API's refusals of a new material.
func materialNewRefusals(t *testing.T, o materialFormStub, b *browser, path string, good url.Values) {
	t.Helper()
	o.routes["POST /v1/materials"] = answer(409, `{"type":"about:blank","title":"Stubbed","status":409,"code":"materials.duplicate_description",
		"detail":"Materials with this description exist: MA000007 Bracket"}`)
	dup := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, good))
	status(t, "a duplicate description", dup, http.StatusConflict)
	dp := dup.page(t)
	holds(t, "a duplicate description", dp.mainText(), "MA000007 Bracket", "It is another material", "tick It is another material")
	if byID(dp, "materialform-"+ui.FieldMaterialFormConfirm) == nil {
		t.Error("a duplicate description: no box to confirm it")
	}
	o.routes["POST /v1/materials"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"materials.invalid_measures","errors":[
		{"field":"description","code":"x","message":"x"},{"field":"base_unit_measures.gross_weight","code":"x","message":"x"},
		{"field":"plants[0].plant_id","code":"x","message":"x"},{"field":"alternative_units[0].measures.gtin","code":"x","message":"x"},
		{"field":"descriptions[0].language","code":"x","message":"x"}]}`)
	refused := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, good))
	status(t, "measures refused", refused, http.StatusUnprocessableEntity)
	text := refused.page(t).mainText()
	if n := strings.Count(text, "A measure is not right"); n < 5 {
		t.Errorf("measures refused: said %d times, want above the form, beside the description and the weight, above the plants and on the lines: %s", n, text)
	}
	holds(t, "measures refused", text, "Measures: A measure is not right", "Language: A measure is not right")
	o.routes["POST /v1/materials"] = answer(422, problemJSON(422, "materials.storage_location_invalid"))
	holds(t, "a location refused", b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, good)).page(t).mainText(), "not an active one of its plant")
	o.routes["POST /v1/materials"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API fails", b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, good)), http.StatusServiceUnavailable)
	noKey := materialSent(t, b, path, good)
	noKey.Del(ui.FieldIdempotency)
	status(t, "a form that is not the page's", b.do(http.MethodPost, ui.NewMaterialPath, noKey), http.StatusBadRequest)
}

// TestMaterialFormEditStubbed: a material's change shows it as it is, its
// plants of its company ticked; sent, the change carries the ETag, what
// the form shows, and its plants of other companies as they are, and the
// person goes to the material. A form that could not show the plants
// leaves them out; a line is added; what is wrong is said before
// anything is sent; the API's refusals are said; a material that waits
// for approval, one not found, refused or failing get no form.
func TestMaterialFormEditStubbed(t *testing.T) {
	t.Parallel()
	o := newMaterialFormStub(t, materialWriters...)
	_, b, _ := stubStack(t, o.stubbed)
	edit := ui.MaterialEditPath(o.material.String())
	p := b.get(edit).page(t)
	v := formValues(p.form(edit))
	for name, want := range map[string]string{ui.FieldMaterialFormDescription: "Bracket", ui.FieldMaterialFormTextLang: "fr", ui.FieldMaterialFormUnitCode: "BOX",
		ui.FieldMaterialFormNumerator: "20", ui.FieldMaterialFormUnit + "gtin": "4006381333931", ui.FieldMaterialFormBase + "gross_weight": "2.5",
		ui.FieldMaterialFormPlant: o.plant.String(), ui.FieldMaterialFormLocation: ui.MaterialFormLocationValue(o.plant.String(), o.location.String()),
		ui.FieldIfMatch: `"1"`, ui.FieldMaterialFormPlantsOf: o.company.String()} {
		if got := v.Get(name); got != want {
			t.Errorf("the change's form, %s: got %q, want %q", name, got, want)
		}
	}
	holds(t, "the change's form", p.mainText(), "MA000001", "Trading good", "Request the change")
	r := b.do(http.MethodPost, edit, materialSent(t, b, edit, url.Values{ui.FieldMaterialFormGroup: {"tools"}}))
	if r.status != http.StatusSeeOther || r.location() != ui.MaterialPath(o.material.String())+"?done=saved" {
		t.Fatalf("a change: got %d to %q, want the material's page: %s", r.status, r.location(), r.body)
	}
	holds(t, "the change sent", *o.sent, `"1" `, `"material_group":"TOOLS"`, `"plant_id":"`+o.otherPlant.String()+`","storage_location_ids":["`+o.idle.String(),
		`"plant_id":"`+o.plant.String(), `"descriptions":[{"language":"fr"`, `"base_unit_measures":{"gross_weight":"2.5","weight_unit":"KG"}`)
	status(t, "a change without the plants", b.do(http.MethodPost, edit, materialSent(t, b, edit, url.Values{ui.FieldMaterialFormPlantsOf: {""},
		ui.FieldMaterialFormPlant: {""}, ui.FieldMaterialFormLocation: {""}})), http.StatusSeeOther)
	if strings.Contains(*o.sent, `"plants"`) {
		t.Errorf("a change whose form could not show the plants: sent them: %s", *o.sent)
	}
	status(t, "a description left out", b.do(http.MethodPost, edit, materialSent(t, b, edit, url.Values{ui.FieldMaterialFormTextRemove: {"1"}})),
		http.StatusSeeOther)
	holds(t, "a description left out", *o.sent, `"descriptions":[]`)
	more := materialSent(t, b, edit, url.Values{ui.FieldOp: {ui.OpMaterialFormAddText}})
	if n := len(formValues(b.do(http.MethodPost, edit, more).page(t).form(edit))[ui.FieldMaterialFormTextLang]); n != 2 {
		t.Errorf("a line added: got %d lines, want two", n)
	}
	status(t, "a change with nothing typed", b.do(http.MethodPost, edit, materialSent(t, b, edit, url.Values{ui.FieldMaterialFormDescription: {""}})),
		http.StatusUnprocessableEntity)
	o.routes["PATCH /v1/materials/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	changed := b.do(http.MethodPost, edit, materialSent(t, b, edit, nil))
	status(t, "changed meanwhile", changed, http.StatusPreconditionFailed)
	holds(t, "changed meanwhile", changed.page(t).mainText(), "The material was not saved", "Someone changed the material meanwhile")
	o.routes["PATCH /v1/materials/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the API fails", b.do(http.MethodPost, edit, materialSent(t, b, edit, nil)), http.StatusServiceUnavailable)
	noKey := materialSent(t, b, edit, url.Values{ui.FieldIdempotency: {""}})
	status(t, "a form that is not the page's", b.do(http.MethodPost, edit, noKey), http.StatusBadRequest)
	materialEditOpens(t, o, b, edit, materialSent(t, b, edit, nil))
}

// materialEditOpens: what a change's address finds other than a material
// to change.
func materialEditOpens(t *testing.T, o materialFormStub, b *browser, edit string, form url.Values) {
	t.Helper()
	waiting := o.stubMaterial("active")
	waiting.PendingChangeID, waiting.PendingChangeNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("MC000004")
	o.gives(t, waiting)
	w := b.get(edit)
	status(t, "a change waiting", w, http.StatusOK)
	wp := w.page(t)
	holds(t, "a change waiting", wp.mainText(), "Waiting for approval", "Open the waiting change MC000004")
	if byID(wp, "materialform") != nil {
		t.Error("a change waiting: got the form, want none")
	}
	status(t, "a change sent while one waits", b.do(http.MethodPost, edit, form), http.StatusConflict)
	o.gives(t, o.stubMaterial("pending"))
	status(t, "a material waiting for its creation", b.get(edit), http.StatusOK)
	status(t, "an address that is no material", b.get(ui.MaterialEditPath("x")), http.StatusNotFound)
	o.routes["GET /v1/materials/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such material", b.get(edit), http.StatusNotFound)
	o.routes["GET /v1/materials/"] = answer(403, problemJSON(403, "identity.company_not_allowed"))
	refused := b.get(edit)
	status(t, "a material refused", refused, http.StatusForbidden)
	holds(t, "a material refused", refused.page(t).mainText(), "The material could not be opened")
	o.routes["GET /v1/materials/"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the material's read fails", b.get(edit), http.StatusServiceUnavailable)
}

// TestMaterialFormListsStubbed: a person who may not write materials gets
// neither form, with 403 and nothing more read; the plants that cannot be
// read are said and the form keeps nothing of them; a person who may read
// no company has none to create a material in; units that cannot be read
// are only not suggested.
func TestMaterialFormListsStubbed(t *testing.T) {
	t.Parallel()
	o := newMaterialFormStub(t, permReadMaterials, permReadCompanies)
	s, b, token := stubStack(t, o.stubbed)
	edit := ui.MaterialEditPath(o.material.String())
	for _, path := range []string{ui.NewMaterialPath, edit} {
		r := b.get(path)
		status(t, "a person who may not write materials", r, http.StatusForbidden)
		holds(t, "a person who may not write materials", r.page(t).mainText(), "You may not change materials")
		posted := b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}})
		status(t, "a form sent by a person who may not write materials", posted, http.StatusForbidden)
	}
	o.routes["GET /v1/me"] = answer(200, meJSON(materialWriters...))
	o.routes["GET /v1/org-units"] = answer(500, problemJSON(500, "platform.internal"))
	o.routes["GET /v1/units-of-measure"] = answer(500, problemJSON(500, "platform.internal"))
	p := b.get(ui.NewMaterialPath).page(t)
	holds(t, "plants that cannot be read", p.mainText(), "The plants could not be read", "This could not be looked up just now")
	if got := formValues(p.form(ui.NewMaterialPath)).Get(ui.FieldMaterialFormPlantsOf); got != "" {
		t.Errorf("plants that cannot be read: the form says they were drawn for %q", got)
	}
	if !strings.Contains(s.logs.String(), "listUnitsOfMeasure") || strings.Contains(s.logs.String(), "Stubbed") {
		t.Error("the units' failure: want it logged by its operation, status and code, without the answer")
	}
	o.routes["GET /v1/org-units"] = answer(200, `{"items":[]}`)
	holds(t, "a company without plants", b.get(ui.NewMaterialPath).page(t).mainText(), "The company has no active plant.")
	o.routes["GET /v1/me"] = answer(200, meJSON(permMaterialWrite))
	holds(t, "a person who may read no company", b.get(ui.NewMaterialPath).page(t).mainText(), "There is no company you may create a material in.")
	o.routes["GET /v1/me"] = answer(500, problemJSON(500, "platform.internal"))
	status(t, "the person cannot be read", b.get(ui.NewMaterialPath), http.StatusServiceUnavailable)
}
