package web

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What the material's form holds as the person typed it, and its checks
// before the API is called, so a typed value stays on the page: the
// shapes the contract gives (MaterialCreate, MaterialUpdate,
// MaterialMeasures, MaterialUnitInput, MaterialDescription). Whether a
// unit, a type, a group or a language is known, a GTIN's check digit
// right or a measure in a unit of its kind, is the API's to say.

// The contract's shapes the form checks: a language tag, a material
// group, a measure's decimal, a GTIN, and the longest description and
// reason.
var (
	materialLanguage = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z][a-z]{3})?(-([A-Z]{2}|[0-9]{3}))?$`)
	materialGroup    = regexp.MustCompile(`^[A-Z0-9_-]{1,9}$`)
	materialMeasure  = regexp.MustCompile(`^(0|[1-9][0-9]{0,9})(\.[0-9]{1,3})?$`)
	materialGtin     = regexp.MustCompile(`^([0-9]{8}|[0-9]{12,14})$`)
)

const (
	maxMaterialText   = 200
	maxMaterialReason = 500
	maxConversion     = 1000000
)

// materialLine is one line of further descriptions or of alternative
// units as typed: its number in the form, its fields by name, what is
// wrong with each and what the API refused of it.
type materialLine struct {
	no      int
	v       map[string]string
	errs    map[string]i18n.Key
	refused []ui.LineRefusal
	focus   bool
}

// blank reports whether the line holds nothing: it is left out.
func (l materialLine) blank() bool {
	for _, v := range l.v {
		if v != "" {
			return false
		}
	}
	return true
}

// fail records what is wrong with the line's field.
func (l *materialLine) fail(field string, k i18n.Key) {
	if l.errs == nil {
		l.errs = map[string]i18n.Key{}
	}
	l.errs[field] = k
}

// materialTyped is what the person typed in the material's form: its
// header's and the base unit's measures' fields by name (v, a box ticked
// "true"), what the form's button asks (op), a change's ETag, the
// company the plants were drawn for and those ticked with their storage
// locations, the lines; what is wrong with each field, the API's refusal
// and, once checked, what is sent.
type materialTyped struct {
	v                     map[string]string
	ifMatch, op, plantsOf string
	plants                map[string]bool
	locations             map[string][]string
	texts, units          []materialLine
	errs                  map[string]ui.FormSaid
	plantsSaid            *ui.FormSaid
	refusal               *ui.Refusal
	changed, confirm      bool
	similar               string
	measures              gen.MaterialMeasures
	measured              bool
	descriptions          []gen.MaterialDescription
	alternatives          []gen.MaterialUnitInput
}

// newMaterialTyped is an empty form.
func newMaterialTyped() materialTyped {
	return materialTyped{v: map[string]string{}, plants: map[string]bool{}, locations: map[string][]string{}}
}

// fail records what is wrong with a header's field.
func (t *materialTyped) fail(field string, k i18n.Key) { t.say(field, ui.FormSaid{Key: k}) }

// say records what the form says of a header's field.
func (t *materialTyped) say(field string, said ui.FormSaid) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = said
}

// readMaterialForm reads the posted form: its header, the base unit's
// measures, the boxes, the plants and storage locations ticked (a
// location ticks its plant), and the lines of each list in their order,
// those ticked to be left out dropped and the rest numbered again.
func readMaterialForm(r *http.Request) materialTyped {
	f := r.PostForm
	t := newMaterialTyped()
	t.ifMatch, t.op, t.plantsOf = f.Get(ui.FieldIfMatch), f.Get(ui.FieldOp), f.Get(ui.FieldMaterialFormPlantsOf)
	for _, h := range ui.MaterialFormHeaderFields {
		t.v[h.Name] = strings.TrimSpace(f.Get(h.Name))
	}
	for _, m := range ui.MaterialFormMeasures {
		t.v[ui.FieldMaterialFormBase+m.Name] = strings.TrimSpace(f.Get(ui.FieldMaterialFormBase + m.Name))
	}
	for _, box := range []string{ui.FieldMaterialFormBatch, ui.FieldMaterialFormSerial, ui.FieldMaterialFormConfirm} {
		t.v[box] = f.Get(box)
	}
	for _, id := range f[ui.FieldMaterialFormPlant] {
		t.plants[id] = true
	}
	for _, v := range f[ui.FieldMaterialFormLocation] {
		if plant, location, ok := strings.Cut(v, "/"); ok {
			t.plants[plant] = true
			t.locations[plant] = append(t.locations[plant], location)
		}
	}
	t.texts = readMaterialLines(f, ui.MaterialFormTextFields, ui.FieldMaterialFormTextRemove, ui.MaxMaterialFormTexts)
	t.units = readMaterialLines(f, ui.MaterialFormUnitFields, ui.FieldMaterialFormUnitRemove, ui.MaxMaterialFormUnits)
	return t
}

// readMaterialLines reads one list's lines, at most max of them, without
// those ticked to be left out.
func readMaterialLines(f url.Values, fields []ui.MaterialFormField, remove string, max int) []materialLine {
	left := map[string]bool{}
	for _, v := range f[remove] {
		left[v] = true
	}
	var out []materialLine
	for i := range min(len(f[fields[0].Name]), max) {
		if left[strconv.Itoa(i+1)] {
			continue
		}
		l := materialLine{no: len(out) + 1, v: map[string]string{}}
		for _, fd := range fields {
			l.v[fd.Name] = strings.TrimSpace(nth(f[fd.Name], i))
		}
		out = append(out, l)
	}
	return out
}

// padded is the list with at least one line.
func padded(lines []materialLine) []materialLine {
	if len(lines) == 0 {
		return []materialLine{{no: 1, v: map[string]string{}}}
	}
	return lines
}

// added is the list with an empty line more, focused, while it takes
// another.
func added(lines []materialLine, max int) []materialLine {
	if len(lines) < max {
		lines = append(lines, materialLine{no: len(lines) + 1, v: map[string]string{}, focus: true})
	}
	return lines
}

// pad gives each list at least one line.
func (t *materialTyped) pad() { t.texts, t.units = padded(t.texts), padded(t.units) }

// more is what the form's further buttons ask: a line more of one list.
func (t *materialTyped) more() {
	switch t.op {
	case ui.OpMaterialFormAddText:
		t.texts = added(t.texts, ui.MaxMaterialFormTexts)
	case ui.OpMaterialFormAddUnit:
		t.units = added(t.units, ui.MaxMaterialFormUnits)
	}
}

// switched reports whether a new material's company is not the one its
// plants were drawn for: chosen in the browser without htmx, the plants
// ticked are another company's than the form shows.
func (t materialTyped) switched() bool {
	_, err := uuid.Parse(t.v[ui.FieldCompany])
	return err == nil && t.plantsOf != "" && t.plantsOf != t.v[ui.FieldCompany]
}

// check checks the form's shapes in the person's locale before the API
// is called, a new material's fields besides a change's, and prepares
// what is sent; codes are taken in capitals, as the API keeps them.
func (t *materialTyped) check(loc i18n.Locale, edit bool) {
	t.v[ui.FieldMaterialFormGroup] = strings.ToUpper(t.v[ui.FieldMaterialFormGroup])
	if !edit {
		t.checkNew()
	}
	switch desc := t.v[ui.FieldMaterialFormDescription]; {
	case desc == "":
		t.fail(ui.FieldMaterialFormDescription, i18n.MaterialFormDescriptionNeeded)
	case textError(desc, maxMaterialText) != "":
		t.fail(ui.FieldMaterialFormDescription, i18n.EntryTextTooLong)
	}
	switch group := t.v[ui.FieldMaterialFormGroup]; {
	case group == "":
		t.fail(ui.FieldMaterialFormGroup, i18n.MaterialFormGroupNeeded)
	case !materialGroup.MatchString(group):
		t.fail(ui.FieldMaterialFormGroup, i18n.MaterialFormGroupInvalid)
	}
	if utf8.RuneCountInString(t.v[ui.FieldMaterialFormReason]) > maxMaterialReason {
		t.fail(ui.FieldMaterialFormReason, i18n.MaterialFormReasonTooLong)
	}
	t.measures, t.measured = checkMeasures(loc, t.v, ui.FieldMaterialFormBase, t.fail)
	t.texts, t.descriptions = checkTexts(t.texts)
	t.units, t.alternatives = checkUnits(loc, t.units)
}

// checkNew checks what only a new material has: its company, its
// description's language, its type and its base unit.
func (t *materialTyped) checkNew() {
	t.v[ui.FieldMaterialFormBaseUnit] = strings.ToUpper(t.v[ui.FieldMaterialFormBaseUnit])
	if _, err := uuid.Parse(t.v[ui.FieldCompany]); err != nil {
		t.fail(ui.FieldCompany, i18n.ProposeCompanyNeeded)
	}
	if lang := t.v[ui.FieldMaterialFormLanguage]; lang != "" && !materialLanguage.MatchString(lang) {
		t.fail(ui.FieldMaterialFormLanguage, i18n.MaterialFormLanguageInvalid)
	}
	if t.v[ui.FieldMaterialFormType] == "" {
		t.fail(ui.FieldMaterialFormType, i18n.MaterialFormTypeNeeded)
	}
	switch unit := t.v[ui.FieldMaterialFormBaseUnit]; {
	case unit == "":
		t.fail(ui.FieldMaterialFormBaseUnit, i18n.MaterialFormUnitNeeded)
	case !unitCode.MatchString(unit):
		t.fail(ui.FieldMaterialFormBaseUnit, i18n.EntryUnitInvalid)
	}
}

// measureFields are a MaterialMeasures' values by the API's name of each.
func measureFields(m *gen.MaterialMeasures) map[string]*gen.OptString {
	return map[string]*gen.OptString{"gtin": &m.Gtin, "gross_weight": &m.GrossWeight, "net_weight": &m.NetWeight, "weight_unit": &m.WeightUnit,
		"volume": &m.Volume, "volume_unit": &m.VolumeUnit, "length": &m.Length, "width": &m.Width, "height": &m.Height, "dimension_unit": &m.DimensionUnit}
}

// checkMeasures checks the measures typed in values under the prefix
// (the base unit's, a line's), saying on each field what is wrong, and
// is what is sent: a decimal in the API's shape, a unit and a GTIN as
// typed, the unit in capitals; measured is whether any was typed.
func checkMeasures(loc i18n.Locale, values map[string]string, prefix string, fail func(string, i18n.Key)) (out gen.MaterialMeasures, measured bool) {
	fields := measureFields(&out)
	for _, m := range ui.MaterialFormMeasures {
		name := prefix + m.Name
		value := values[name]
		if value == "" {
			continue
		}
		measured = true
		switch {
		case m.Unit:
			value = strings.ToUpper(value)
			values[name] = value
			if !unitCode.MatchString(value) {
				fail(name, i18n.EntryUnitInvalid)
			}
		case m.Decimal:
			d, ok := loc.Quantity(value)
			if !ok || !materialMeasure.MatchString(d) {
				fail(name, i18n.MaterialFormDecimalInvalid)
			}
			value = d
		case !materialGtin.MatchString(value):
			fail(name, i18n.MaterialFormGtinInvalid)
		}
		*fields[m.API] = gen.NewOptString(value)
	}
	return out, measured
}

// checkTexts leaves the empty lines out and checks the others: a
// language and a description in it. They are the further descriptions
// sent.
func checkTexts(lines []materialLine) ([]materialLine, []gen.MaterialDescription) {
	kept, out := lines[:0], []gen.MaterialDescription{}
	for _, l := range lines {
		if l.blank() {
			continue
		}
		l.no = len(kept) + 1
		lang, text := l.v[ui.FieldMaterialFormTextLang], l.v[ui.FieldMaterialFormText]
		switch {
		case lang == "":
			l.fail(ui.FieldMaterialFormTextLang, i18n.MaterialFormLanguageNeeded)
		case !materialLanguage.MatchString(lang):
			l.fail(ui.FieldMaterialFormTextLang, i18n.MaterialFormLanguageInvalid)
		}
		switch {
		case text == "":
			l.fail(ui.FieldMaterialFormText, i18n.MaterialFormTextNeeded)
		case textError(text, maxMaterialText) != "":
			l.fail(ui.FieldMaterialFormText, i18n.EntryTextTooLong)
		}
		kept, out = append(kept, l), append(out, gen.MaterialDescription{Language: lang, Description: text})
	}
	return kept, out
}

// checkUnits leaves the empty lines out and checks the others: a unit,
// its conversion in whole numbers and its measures. They are the
// alternative units sent.
func checkUnits(loc i18n.Locale, lines []materialLine) ([]materialLine, []gen.MaterialUnitInput) {
	kept, out := lines[:0], []gen.MaterialUnitInput{}
	for _, l := range lines {
		if l.blank() {
			continue
		}
		l.no = len(kept) + 1
		unit := strings.ToUpper(l.v[ui.FieldMaterialFormUnitCode])
		l.v[ui.FieldMaterialFormUnitCode] = unit
		switch {
		case unit == "":
			l.fail(ui.FieldMaterialFormUnitCode, i18n.MaterialFormUnitNeeded)
		case !unitCode.MatchString(unit):
			l.fail(ui.FieldMaterialFormUnitCode, i18n.EntryUnitInvalid)
		}
		in := gen.MaterialUnitInput{Unit: unit, Numerator: l.whole(ui.FieldMaterialFormNumerator), Denominator: l.whole(ui.FieldMaterialFormDenominator)}
		if m, measured := checkMeasures(loc, l.v, ui.FieldMaterialFormUnit, l.fail); measured {
			in.Measures = gen.NewOptMaterialMeasures(m)
		}
		kept, out = append(kept, l), append(out, in)
	}
	return kept, out
}

// whole reads the line's whole number from 1 to maxConversion.
func (l *materialLine) whole(field string) int32 {
	n, err := strconv.ParseInt(l.v[field], 10, 32)
	if err != nil || n < 1 || n > maxConversion {
		l.fail(field, i18n.MaterialFormWholeInvalid)
		return 0
	}
	return int32(n)
}

// sound reports whether nothing is wrong with the form.
func (t materialTyped) sound() bool {
	for _, l := range slices.Concat(t.texts, t.units) {
		if len(l.errs) > 0 {
			return false
		}
	}
	return len(t.errs) == 0
}
