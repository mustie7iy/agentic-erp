package ui

// The material's form: a new material and a change of one, which may wait
// for approval (batch 120, lane materialform; ADR-0082, ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// MaterialForm; its addresses are NewMaterialPath and MaterialEditPath
// (materials.go). The materials' list links to the form by
// MaterialFormNew, a material's page by MaterialFormEdit.

import "github.com/mustie7iy/agentic-erp/internal/web/i18n"

// The material form's fields besides FieldCompany: its header, the
// further descriptions' lines (FieldMaterialFormText…) and the
// alternative units' (FieldMaterialFormUnit…), the plants and storage
// locations ticked, and the company the plants were drawn for.
const (
	FieldMaterialFormDescription = "description"
	FieldMaterialFormLanguage    = "description_language"
	FieldMaterialFormType        = "material_type"
	FieldMaterialFormBaseUnit    = "base_unit"
	FieldMaterialFormGroup       = "material_group"
	FieldMaterialFormBatch       = "batch_managed"
	FieldMaterialFormSerial      = "serial_managed"
	FieldMaterialFormReason      = "reason"
	FieldMaterialFormConfirm     = "confirm_duplicate"
	FieldMaterialFormPlant       = "plant"
	// FieldMaterialFormLocation is a storage location ticked: its plant's
	// id and its own, joined by MaterialFormLocationValue.
	FieldMaterialFormLocation = "storage_location"
	FieldMaterialFormPlantsOf = "plants_of"
	// FieldMaterialFormBase begins the base unit's measures' names
	// (base_gtin…), FieldMaterialFormUnit an alternative unit line's.
	FieldMaterialFormBase        = "base_"
	FieldMaterialFormUnit        = "unit_"
	FieldMaterialFormUnitCode    = FieldMaterialFormUnit + "code"
	FieldMaterialFormNumerator   = FieldMaterialFormUnit + "numerator"
	FieldMaterialFormDenominator = FieldMaterialFormUnit + "denominator"
	FieldMaterialFormUnitRemove  = FieldMaterialFormUnit + "remove"
	FieldMaterialFormTextLang    = "text_language"
	FieldMaterialFormText        = "text_description"
	FieldMaterialFormTextRemove  = "text_remove"
)

// What the form's further buttons ask: a line more of descriptions or of
// alternative units, drawn again with nothing sent.
const (
	OpMaterialFormAddText = "add_text"
	OpMaterialFormAddUnit = "add_unit"
)

// The most further descriptions and alternative units a material has
// (MaterialCreate's descriptions and alternative_units).
const (
	MaxMaterialFormTexts = 50
	MaxMaterialFormUnits = 20
)

// materialFormUnits is the id of the units' suggestions.
const materialFormUnits = "materialform-units"

// MaterialFormField is one field: its name in the form, the API's name of
// it (a FieldError names it so), its label, and how it is typed.
type MaterialFormField struct {
	Name, API string
	Label     i18n.Key
	Decimal   bool // a measure's value: a decimal in the person's locale
	Unit      bool // a unit of measure's code
	Whole     bool // a whole number: a conversion's
	Text      bool // free text, not a code
	Language  bool // a language tag
}

// MaterialFormMeasures are a unit's dimensions, weights and GTIN, each by
// the API's name of it (MaterialMeasures): the base unit's fields are
// named FieldMaterialFormBase+Name, an alternative unit line's
// FieldMaterialFormUnit+Name.
var MaterialFormMeasures = []MaterialFormField{
	{Name: "gtin", API: "gtin", Label: i18n.MaterialFormGtin},
	{Name: "gross_weight", API: "gross_weight", Label: i18n.MaterialFormGross, Decimal: true},
	{Name: "net_weight", API: "net_weight", Label: i18n.MaterialFormNet, Decimal: true},
	{Name: "weight_unit", API: "weight_unit", Label: i18n.MaterialFormWeightUnit, Unit: true},
	{Name: "volume", API: "volume", Label: i18n.MaterialFormVolume, Decimal: true},
	{Name: "volume_unit", API: "volume_unit", Label: i18n.MaterialFormVolumeUnit, Unit: true},
	{Name: "length", API: "length", Label: i18n.MaterialFormLength, Decimal: true},
	{Name: "width", API: "width", Label: i18n.MaterialFormWidth, Decimal: true},
	{Name: "height", API: "height", Label: i18n.MaterialFormHeight, Decimal: true},
	{Name: "dimension_unit", API: "dimension_unit", Label: i18n.MaterialFormDimensionUnit, Unit: true},
}

// MaterialFormTextFields are a further description's line: its language
// and the description in it (MaterialDescription).
var MaterialFormTextFields = []MaterialFormField{
	{Name: FieldMaterialFormTextLang, API: "language", Label: i18n.MaterialFormTextLanguage, Language: true},
	{Name: FieldMaterialFormText, API: "description", Label: i18n.MaterialFormDescription, Text: true},
}

// MaterialFormUnitFields are an alternative unit's line: the unit, its
// conversion, then its measures (MaterialUnitInput), a refusal of one of
// them said on the line as the measures'.
var MaterialFormUnitFields = func() []MaterialFormField {
	out := []MaterialFormField{{Name: FieldMaterialFormUnitCode, API: "unit", Label: i18n.MaterialFormUnit, Unit: true},
		{Name: FieldMaterialFormNumerator, API: "numerator", Label: i18n.MaterialFormNumerator, Whole: true},
		{Name: FieldMaterialFormDenominator, API: "denominator", Label: i18n.MaterialFormDenominator, Whole: true}}
	for _, m := range MaterialFormMeasures {
		m.Name = FieldMaterialFormUnit + m.Name
		out = append(out, m)
	}
	return out
}()

// MaterialFormHeaderFields are the header's typed fields by name, with
// the API's name of each.
var MaterialFormHeaderFields = []MaterialFormField{
	{Name: FieldCompany, API: "legal_entity_id"}, {Name: FieldMaterialFormDescription, API: "description", Text: true},
	{Name: FieldMaterialFormLanguage, API: "description_language"}, {Name: FieldMaterialFormType, API: "material_type"},
	{Name: FieldMaterialFormBaseUnit, API: "base_unit", Unit: true}, {Name: FieldMaterialFormGroup, API: "material_group"},
	{Name: FieldMaterialFormReason, API: "reason", Text: true},
}

// MaterialFormType is a material type a new material may be: its value
// and its words.
type MaterialFormType struct {
	Value string
	Label i18n.Key
}

// MaterialFormTypes are the material types a new material is one of, in
// the contract's order (MaterialCreate.material_type).
var MaterialFormTypes = []MaterialFormType{
	{"raw_material", i18n.MaterialFormTypeRaw}, {"semi_finished", i18n.MaterialFormTypeSemi}, {"finished_good", i18n.MaterialFormTypeFinished},
	{"trading_good", i18n.MaterialFormTypeTrading}, {"non_stock", i18n.MaterialFormTypeNonStock}, {"service", i18n.MaterialFormTypeService},
}

// MaterialFormLineLabel is the label of a line's field the API names
// (its first segment: "measures" for any of an alternative unit's
// measures), "" for one the form does not hold.
func MaterialFormLineLabel(fields []MaterialFormField, api string) i18n.Key {
	if api == "measures" {
		return i18n.MaterialFormMeasuresLabel
	}
	for _, f := range fields {
		if f.API == api {
			return f.Label
		}
	}
	return ""
}

// MaterialFormLocationValue is a storage location's box's value: the
// plant's id and the location's, so the form names both.
func MaterialFormLocationValue(plant, location string) string { return plant + "/" + location }

// MaterialFormLine is one line of further descriptions or of alternative
// units as typed: its values by field name, what is wrong with each field
// and what the API refused of it.
type MaterialFormLine struct {
	No      int
	Values  map[string]string
	Errors  map[string]i18n.Key
	Refused []LineRefusal
	Focus   bool
}

// MaterialFormPlant is a plant the material may be extended to, ticked
// when it is, with its storage locations (Value the location's id).
type MaterialFormPlant struct {
	ID, Text  string
	Chosen    bool
	Locations []Option
}

// MaterialFormPicks are the form's pick lists (ADR-0087): the units of
// measure, which every unit's field chooses from, and the tenant's
// material groups.
type MaterialFormPicks struct {
	Units, Groups Lookup
	Languages     Lookup // the language tags a description is in, searched by code or name
}

// MaterialForm is the material's form: a new material's, or a change of
// one (Edit, with its number, its ETag and what does not change). Barred
// is the page of a person who may not write materials, Waiting that of a
// material whose creation or change waits for approval (Change its id,
// when it has one): neither holds a form. Changed says a new material's
// company was changed without the form being drawn for it.
type MaterialForm struct {
	Barred, Edit, Waiting, Changed bool
	Action, Back, CSRF, Key, ETag  string
	Number, Type, BaseUnit         string
	Batch, Serial                  bool
	Change, ChangeNumber           string
	Companies                      []Option
	Values                         map[string]string
	Errors                         map[string]FormSaid
	Texts, Units                   []MaterialFormLine
	Plants                         []MaterialFormPlant
	PlantsOf                       string    // the company the plants are of, "" when they could not be read
	PlantsSaid                     *FormSaid // what the API refused of the plants
	PlantsUnread                   i18n.Key
	UnitOptions                    []Option
	Picks                          MaterialFormPicks
	Confirm, Confirmed             bool
	Similar                        string // the API's words naming the materials of the same description
	Refusal                        *Refusal
}
