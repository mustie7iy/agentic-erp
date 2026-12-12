package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that values a material at a plant (createMaterialValuation;
// ADR-0082 §8, S1d): a material kept in stock is valued in each plant
// before its stock moves there (inventory.no_valuation otherwise). The
// plant is chosen first, so that the price is typed knowing its company's
// currency, which the form names and sends: the currency is never the
// form's. The material is typed by its number and found before the
// write; the class and the price control go as typed, and the API refuses
// a class its company does not hold. A person who may not value
// materials is told so with 403 and nothing is read (GET and POST alike).

// valuationPlantCount is the most plants the form offers: a page of them.
const valuationPlantCount = 100

// valuationMaxPriceUnit is the largest price unit the API takes.
const valuationMaxPriceUnit = 10000

// valuationFormFields are the form's fields with the API's name of each (a
// FieldError names it so; a price's amount and currency are fields of
// price).
var valuationFormFields = map[string]string{"material_id": ui.FieldMaterial, "valuation_class": ui.FieldValuationClass,
	"price_control": ui.FieldValuationControl, "price": ui.FieldValuationPrice, "price.amount": ui.FieldValuationPrice,
	"price.currency": ui.FieldValuationPrice, "price_unit": ui.FieldValuationPriceUnit}

// valuationEntry is what the person typed in the form: its fields by
// name, the plant, what is wrong with each field and the API's refusal.
type valuationEntry struct {
	v       map[string]string
	plant   string
	errs    map[string]ui.FormSaid
	refusal *ui.Refusal
}

// fail records what is wrong with a field.
func (t *valuationEntry) fail(field string, key i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: key}
}

// valuationPlace is where a material is valued: the plant chosen, among
// the plants the person may see, and its company, whose currency the
// price is in. plants is false when none could be listed.
type valuationPlace struct {
	plants  []gen.OrgUnit
	plant   *gen.OrgUnit
	company *gen.LegalEntity
}

// valuationPlace reads the plants (listOrgUnits) and, when the plant
// asked for is one of them, its company (listLegalEntities). A list
// that could not be read is logged and offers nothing.
func (s *Server) valuationPlace(ctx context.Context, m me, asked string) valuationPlace {
	var place valuationPlace
	page, ok := listed[*gen.OrgUnitPage](ctx, s, m, permReadCompanies, "listOrgUnits", func() (any, error) {
		return s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{Kind: gen.NewOptString("plant"), PageSize: gen.NewOptInt32(valuationPlantCount),
			OrderBy: gen.NewOptString("code")})
	})
	if !ok {
		return place
	}
	place.plants = page.Items
	for i := range page.Items {
		if page.Items[i].ID.String() == asked {
			place.plant = &page.Items[i]
		}
	}
	if place.plant == nil {
		return place
	}
	if e, ok := s.entities(ctx, m)[place.plant.LegalEntityID]; ok {
		place.company = &e
	}
	return place
}

// valuationMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not value
// materials, the page that says so with 403 and no form.
func (s *Server) valuationMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permValuationWrite) {
		s.render(w, r, http.StatusForbidden, ui.ValuationFormPage(s.page(i18n.ValuationNewTitle, ui.ValuationsPath, p, m), ui.ValuationForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// valuationNew is the form, of the material and the plant the address
// names.
func (s *Server) valuationNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.valuationMay(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := valuationEntry{v: map[string]string{ui.FieldMaterial: strings.TrimSpace(q.Get(ui.FieldMaterial))}, plant: q.Get(ui.FieldPlant)}
	s.showValuationForm(w, r, p, m, http.StatusOK, t, s.valuationPlace(r.Context(), m, t.plant))
}

// showValuationForm renders the form with status: the choice of a plant
// when none of the person's is chosen, else the form of the plant in its
// company's currency, holding what was typed.
func (s *Server) showValuationForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t valuationEntry, place valuationPlace) {
	f := ui.ValuationForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: t.v, Errors: t.errs, Refusal: t.refusal}
	switch {
	case len(place.plants) == 0:
		f.NoPlant = true
	case place.plant == nil:
		for _, u := range place.plants {
			f.Plants = append(f.Plants, ui.Option{Value: u.ID.String(), Text: codeName(u.Code, u.Name)})
		}
	default:
		f.Plant, f.PlantName = place.plant.ID.String(), codeName(place.plant.Code, place.plant.Name)
		if c := place.company; c != nil {
			f.Company, f.Currency = c.Code, c.LocalCurrency
		} else {
			f.NoCurrency = true
		}
	}
	s.render(w, r, status, ui.ValuationFormPage(s.page(i18n.ValuationNewTitle, ui.ValuationsPath, p, m), f))
}

// readValuationEntry reads the posted form.
func readValuationEntry(r *http.Request) valuationEntry {
	t := valuationEntry{v: map[string]string{}, plant: r.PostForm.Get(ui.FieldPlant)}
	for _, name := range []string{ui.FieldMaterial, ui.FieldValuationClass, ui.FieldValuationControl, ui.FieldValuationPrice, ui.FieldValuationPriceUnit} {
		t.v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	t.v[ui.FieldValuationClass] = strings.ToUpper(t.v[ui.FieldValuationClass])
	return t
}

// check checks the form's shapes before the API is called, in the
// person's locale, and answers the valuation as the API takes it but its
// material: a class, a price control, a price without a sign and, when
// typed, a whole price unit.
func (t *valuationEntry) check(loc i18n.Locale, plant uuid.UUID, currency string) *gen.MaterialValuationCreate {
	if t.v[ui.FieldMaterial] == "" {
		t.fail(ui.FieldMaterial, i18n.ValuationMaterialNeeded)
	}
	switch class := t.v[ui.FieldValuationClass]; {
	case class == "":
		t.fail(ui.FieldValuationClass, i18n.ValuationClassNeeded)
	case !valuationClassCode.MatchString(class):
		t.fail(ui.FieldValuationClass, i18n.ValuationClassInvalid)
	}
	if _, known := valuationControls[t.v[ui.FieldValuationControl]]; !known {
		t.fail(ui.FieldValuationControl, i18n.ValuationControlInvalid)
	}
	price, ok := loc.Amount(t.v[ui.FieldValuationPrice])
	switch {
	case t.v[ui.FieldValuationPrice] == "":
		t.fail(ui.FieldValuationPrice, i18n.ValuationPriceNeeded)
	case !ok || strings.HasPrefix(price, "-"):
		t.fail(ui.FieldValuationPrice, i18n.ValuationPriceInvalid)
	}
	body := &gen.MaterialValuationCreate{PlantID: plant, ValuationClass: t.v[ui.FieldValuationClass], PriceControl: t.v[ui.FieldValuationControl],
		Price: gen.Money{Amount: price, Currency: currency}}
	if per := t.v[ui.FieldValuationPriceUnit]; per != "" {
		n, err := strconv.ParseInt(per, 10, 32)
		if err != nil || n < 1 || n > valuationMaxPriceUnit {
			t.fail(ui.FieldValuationPriceUnit, i18n.ValuationPerInvalid)
		}
		body.PriceUnit = gen.NewOptInt32(int32(n)) // #nosec G115 -- checked to lie in 1..10000 above
	}
	return body
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name, in the code's words where the
// form has them.
func (t *valuationEntry) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.ValuationProblems, i18n.ValuationCreateRefused, prob, m)
	why := ui.FormSaid{Key: i18n.ValuationProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := valuationFormFields[fe.Field]; ok {
			if t.errs == nil {
				t.errs = map[string]ui.FormSaid{}
			}
			t.errs[name] = why
		}
	}
}

// valuationCreate values the material (createMaterialValuation). The
// plant is the one the form was drawn for, its currency its company's as
// the API answers it now; a form whose plant is not one of the person's
// is drawn again as the choice of one. Done, the valuation's page says
// so; refused, the form says why and keeps what was typed.
func (s *Server) valuationCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewValuationPath, i18n.ValuationBack)
	if !ok {
		return
	}
	m, ok := s.valuationMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readValuationEntry(r)
	place := s.valuationPlace(ctx, m, t.plant)
	if place.plant == nil || place.company == nil {
		s.showValuationForm(w, r, p, m, http.StatusUnprocessableEntity, t, place)
		return
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	body := t.check(loc, place.plant.ID, place.company.LocalCurrency)
	if len(t.errs) == 0 {
		id, found, why := s.materialFinder(ctx, map[uuid.UUID]gen.Material{})(t.v[ui.FieldMaterial])
		switch {
		case why != "":
			t.fail(ui.FieldMaterial, why)
		case !found:
			t.fail(ui.FieldMaterial, i18n.ValuationMaterialUnknown)
		}
		body.MaterialID = id
	}
	if len(t.errs) > 0 {
		s.showValuationForm(w, r, p, m, http.StatusUnprocessableEntity, t, place)
		return
	}
	res, err := s.API.CreateMaterialValuation(ctx, body, gen.CreateMaterialValuationParams{IdempotencyKey: key})
	if got, ok := res.(*gen.MaterialValuationHeaders); ok {
		http.Redirect(w, r, valuationPath(got.Response.ID, "created"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createMaterialValuation", res, err); show {
		t.refuse(prob, m)
		s.showValuationForm(w, r, p, m, int(prob.Status), t, place)
	}
}
