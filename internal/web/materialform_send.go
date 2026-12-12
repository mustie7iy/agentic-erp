package web

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What the material's form sends, what it shows of a material to be
// changed, and what it says of the API's refusal.

// materialPlantCodes are the codes the API refuses a plant or a storage
// location by, said above the plants whether or not they name a field.
var materialPlantCodes = []string{"materials.plant_invalid", "materials.duplicate_plant", "materials.storage_location_invalid",
	"materials.duplicate_storage_location"}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name, a header's or a base unit's
// measure on its field, the plants above them and a line's under its
// line, in the code's words where the form has them. Materials with the
// same description are named as the API names them, with the box that
// confirms the new one is another.
func (t *materialTyped) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.MaterialFormProblems, i18n.MaterialFormRefusedTitle, prob, m)
	why := ui.FormSaid{Key: i18n.MaterialFormProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		for _, h := range ui.MaterialFormHeaderFields {
			if fe.Field == h.API {
				t.say(h.Name, why)
			}
		}
		for _, mf := range ui.MaterialFormMeasures {
			if fe.Field == "base_unit_measures."+mf.API {
				t.say(ui.FieldMaterialFormBase+mf.Name, why)
			}
		}
		if strings.HasPrefix(fe.Field, "plants") {
			t.plantsSaid = &why
		}
	}
	if slices.Contains(materialPlantCodes, prob.Code) {
		t.plantsSaid = &why
	}
	refuseLines(prob, "descriptions", t.texts, ui.MaterialFormTextFields, why)
	refuseLines(prob, "alternative_units", t.units, ui.MaterialFormUnitFields, why)
	if prob.Code == "materials.duplicate_description" {
		t.confirm, t.similar = true, prob.Detail.Or("")
	}
}

// refuseLines records under each line of a list what the API refused of
// it, by its field's label.
func refuseLines(prob gen.Problem, list string, lines []materialLine, fields []ui.MaterialFormField, why ui.FormSaid) {
	for i, refused := range refusedFields(prob, list, len(lines)) {
		for _, rf := range refused {
			lines[i].refused = append(lines[i].refused, ui.LineRefusal{Field: ui.MaterialFormLineLabel(fields, rf.api), Why: why})
		}
	}
}

// plantInputs are the plants ticked, each with its storage locations
// ticked, as the API takes them, in a stable order. A value that is no
// id is sent as the nil id, which the API refuses.
func (t materialTyped) plantInputs() []gen.MaterialPlantInput {
	out := []gen.MaterialPlantInput{}
	for _, plant := range slices.Sorted(maps.Keys(t.plants)) {
		id, _ := uuid.Parse(plant) // a value no box gives: the nil id, which the API refuses
		in := gen.MaterialPlantInput{PlantID: id}
		for _, location := range t.locations[plant] {
			loc, _ := uuid.Parse(location) // as the plant's
			in.StorageLocationIds = append(in.StorageLocationIds, loc)
		}
		out = append(out, in)
	}
	return out
}

// create is the new material as the API takes it.
func (t materialTyped) create(company uuid.UUID) *gen.MaterialCreate {
	body := &gen.MaterialCreate{LegalEntityID: company, Description: t.v[ui.FieldMaterialFormDescription], BaseUnit: t.v[ui.FieldMaterialFormBaseUnit],
		MaterialType: t.v[ui.FieldMaterialFormType], MaterialGroup: t.v[ui.FieldMaterialFormGroup], Descriptions: t.descriptions,
		AlternativeUnits: t.alternatives, Plants: t.plantInputs(), Reason: optText(t.v[ui.FieldMaterialFormReason])}
	if lang := t.v[ui.FieldMaterialFormLanguage]; lang != "" {
		body.DescriptionLanguage = gen.NewOptString(lang)
	}
	if t.measured {
		body.BaseUnitMeasures = gen.NewOptMaterialMeasures(t.measures)
	}
	for _, box := range []struct {
		name string
		to   *gen.OptBool
	}{{ui.FieldMaterialFormBatch, &body.BatchManaged}, {ui.FieldMaterialFormSerial, &body.SerialManaged}, {ui.FieldMaterialFormConfirm, &body.ConfirmDuplicate}} {
		if t.v[box.name] == "true" {
			*box.to = gen.NewOptBool(true)
		}
	}
	return body
}

// change is a material's change as a merge patch: its description, group,
// further descriptions, alternative units and base unit's measures as
// the form shows them (an empty list or none removing them), and, when
// the form showed its company's plants, those ticked with the material's
// plants in other companies as they are. The API keeps of it only what
// differs from the material.
func (t materialTyped) change(mt gen.Material) *gen.MaterialUpdate {
	body := &gen.MaterialUpdate{Description: gen.NewOptString(t.v[ui.FieldMaterialFormDescription]), MaterialGroup: gen.NewOptString(t.v[ui.FieldMaterialFormGroup]),
		Descriptions: t.descriptions, AlternativeUnits: t.alternatives, BaseUnitMeasures: gen.NewOptMaterialMeasures(t.measures),
		Reason: optText(t.v[ui.FieldMaterialFormReason])}
	if t.plantsOf == "" {
		return body
	}
	body.Plants = t.plantInputs()
	for _, p := range mt.Plants {
		if p.LegalEntityID == mt.LegalEntityID {
			continue
		}
		in := gen.MaterialPlantInput{PlantID: p.PlantID}
		for _, l := range p.StorageLocations {
			in.StorageLocationIds = append(in.StorageLocationIds, l.StorageLocationID)
		}
		body.Plants = append(body.Plants, in)
	}
	return body
}

// materialTypedOf is the form of a material's change, as the material is:
// its default description and group, its further descriptions, its
// alternative units and the base unit's measures in the person's locale,
// and its plants in its company ticked.
func materialTypedOf(loc i18n.Locale, mt gen.Material, tag string) materialTyped {
	t := newMaterialTyped()
	t.ifMatch = tag
	t.v[ui.FieldMaterialFormDescription], t.v[ui.FieldMaterialFormGroup] = mt.Description, mt.MaterialGroup
	measureValues(loc, t.v, ui.FieldMaterialFormBase, mt.BaseUnitMeasures)
	for _, d := range mt.Descriptions {
		if d.Language != mt.DefaultLanguage {
			t.texts = append(t.texts, materialLine{no: len(t.texts) + 1, v: map[string]string{ui.FieldMaterialFormTextLang: d.Language,
				ui.FieldMaterialFormText: d.Description}})
		}
	}
	for _, u := range mt.AlternativeUnits {
		v := map[string]string{ui.FieldMaterialFormUnitCode: u.Unit, ui.FieldMaterialFormNumerator: strconv.Itoa(int(u.Numerator)),
			ui.FieldMaterialFormDenominator: strconv.Itoa(int(u.Denominator))}
		measureValues(loc, v, ui.FieldMaterialFormUnit, u.Measures)
		t.units = append(t.units, materialLine{no: len(t.units) + 1, v: v})
	}
	t.plantsFrom(mt)
	return t
}

// plantsFrom ticks the material's plants in its company and their
// storage locations.
func (t *materialTyped) plantsFrom(mt gen.Material) {
	t.plants, t.locations = map[string]bool{}, map[string][]string{}
	for _, p := range mt.Plants {
		if p.LegalEntityID != mt.LegalEntityID {
			continue
		}
		id := p.PlantID.String()
		t.plants[id] = true
		for _, l := range p.StorageLocations {
			t.locations[id] = append(t.locations[id], l.StorageLocationID.String())
		}
	}
}

// measureValues are a unit's measures as the form shows them under the
// prefix: a decimal in the person's locale, a unit and a GTIN as given.
func measureValues(loc i18n.Locale, values map[string]string, prefix string, m gen.MaterialUnitMeasures) {
	given := map[string]gen.OptString{"gtin": m.Gtin, "gross_weight": m.GrossWeight, "net_weight": m.NetWeight, "weight_unit": m.WeightUnit,
		"volume": m.Volume, "volume_unit": m.VolumeUnit, "length": m.Length, "width": m.Width, "height": m.Height, "dimension_unit": m.DimensionUnit}
	for _, mf := range ui.MaterialFormMeasures {
		v := given[mf.API].Or("")
		if mf.Decimal {
			v = loc.AmountInput(v)
		}
		values[prefix+mf.Name] = v
	}
}
