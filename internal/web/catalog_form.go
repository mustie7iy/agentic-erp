package web

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that loads a new item into a company's catalog
// (createCatalogItem): the company, the supplier by number, the item's
// key, description, unit, price, currency and price unit, the supplier,
// the unit and the currency picked from their lists (ADR-0087). The
// supplier's number is looked up before the write; every rule is the API's (a key
// not in the catalog yet, a positive price, a known currency and unit),
// said by the problem's code with what was typed kept. An item is tied
// to a contract's item or to a material through the API or, for its
// material, by the mapping below: the form asks for neither.
//
// The mapping of a company's item keys onto the material master
// (mapCatalogItemMaterials): a button on the company's catalog, answered
// with the API's report on a page of its own, since the report is the
// run's answer and is kept nowhere to come back to.

// catalogFields are the form's fields by name.
var catalogFields = []string{ui.FieldCompany, ui.FieldSupplier, ui.FieldItemKey, ui.FieldItemDescription, ui.FieldItemUnit, ui.FieldItemPrice,
	ui.FieldCurrency, ui.FieldItemPer}

// catalogTyped is the form as the person sent it, by its fields' names,
// and what is wrong with each.
type catalogTyped struct {
	values map[string]string
	errs   map[string]i18n.Key
}

// fail records what is wrong with a field.
func (t *catalogTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// newCatalogItem is the form, fresh, in the company its address names.
func (s *Server) newCatalogItem(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCatalogForm(w, r, p, m, http.StatusOK, catalogTyped{values: map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}}, nil)
}

// showCatalogForm renders the form with status: what was typed, what is
// wrong with it, a fresh idempotency key, the pick lists of its fields
// (the suppliers searched as the person types, the units and the
// currencies read for their drop-downs) and the API's refusal. A person who may not manage the catalog gets no
// form and nothing is read.
func (s *Server) showCatalogForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t catalogTyped, refused *ui.Refusal) {
	shell := s.page(i18n.CatalogNewTitle, ui.CatalogPath, p, m)
	if !m.may(permManageCatalog) {
		s.render(w, r, http.StatusForbidden, ui.NewCatalogItem(shell, ui.CatalogForm{Barred: true}))
		return
	}
	ctx := r.Context()
	f := ui.CatalogForm{Companies: companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany]), Values: t.values, Errors: t.errs,
		Supplier: s.lookupOf(m, ui.LookupSupplier), Units: s.lookupList(ctx, m, ui.LookupUnit, uuid.Nil),
		Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), CSRF: p.CSRF, Key: uuid.NewString(), Refusal: refused}
	defaultCompany(t.values[ui.FieldCompany], recentCompany(r), f.Companies)
	s.render(w, r, status, ui.NewCatalogItem(shell, f))
}

// catalogRead is the form as posted, trimmed, its codes in capitals.
func catalogRead(r *http.Request) catalogTyped {
	t := catalogTyped{values: map[string]string{}}
	for _, name := range catalogFields {
		t.values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	t.values[ui.FieldCurrency], t.values[ui.FieldItemUnit] = strings.ToUpper(t.values[ui.FieldCurrency]), strings.ToUpper(t.values[ui.FieldItemUnit])
	return t
}

// check checks the fields' shapes before the API is called, so what is
// wrong stays on the form. The body is nil when anything is wrong; its
// supplier is looked up after.
func (t *catalogTyped) check(loc i18n.Locale) *gen.CatalogItemCreate {
	v := t.values
	body := &gen.CatalogItemCreate{ItemKey: gen.NewOptString(v[ui.FieldItemKey]), Description: gen.NewOptString(v[ui.FieldItemDescription]),
		Unit: v[ui.FieldItemUnit]}
	var err error
	if body.LegalEntityID, err = uuid.Parse(v[ui.FieldCompany]); err != nil {
		t.fail(ui.FieldCompany, i18n.ContractCompanyNeeded)
	}
	if v[ui.FieldSupplier] == "" {
		t.fail(ui.FieldSupplier, i18n.ContractSupplierNeeded)
	}
	if n := utf8.RuneCountInString(v[ui.FieldItemKey]); n == 0 || n > maxMaterialKey {
		t.fail(ui.FieldItemKey, i18n.ContractItemKeyNeeded)
	}
	if n := utf8.RuneCountInString(v[ui.FieldItemDescription]); n == 0 || n > maxItemDescription {
		t.fail(ui.FieldItemDescription, i18n.ContractItemDescriptionNeeded)
	}
	if !unitCode.MatchString(body.Unit) {
		t.fail(ui.FieldItemUnit, i18n.EntryUnitInvalid)
	}
	if !currencyCode.MatchString(v[ui.FieldCurrency]) {
		t.fail(ui.FieldCurrency, i18n.ContractCurrencyInvalid)
	}
	amount, wrong := amountTyped(loc, v[ui.FieldItemPrice])
	if wrong != "" {
		t.fail(ui.FieldItemPrice, wrong)
	}
	body.UnitPrice = gen.Money{Amount: amount, Currency: v[ui.FieldCurrency]}
	if per := v[ui.FieldItemPer]; per != "" {
		n, err := strconv.ParseInt(per, 10, 32)
		if err != nil || n < 1 {
			t.fail(ui.FieldItemPer, i18n.ContractItemPerInvalid)
		}
		body.PriceUnit = gen.NewOptInt32(int32(n))
	}
	if len(t.errs) > 0 {
		return nil
	}
	return body
}

// createCatalogItem loads the item the form describes
// (createCatalogItem): done, the person goes to the item's page, which
// says so; not valid or refused, the form says why and keeps what was
// typed.
func (s *Server) createCatalogItem(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCatalogItemPath, i18n.CatalogBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permManageCatalog) {
		s.showCatalogForm(w, r, p, m, http.StatusForbidden, catalogTyped{}, nil)
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t := catalogRead(r)
	body := t.check(loc)
	if body != nil {
		// The supplier picked is found in the company's list (supplierIn);
		// a person who reads neither that list nor the suppliers names none.
		failed := i18n.EntryLookupRefused
		if mayNameSupplier(m) {
			body.SupplierID, failed = s.supplierIn(ctx, m, body.LegalEntityID, t.values[ui.FieldSupplier])
		}
		if failed != "" {
			t.fail(ui.FieldSupplier, failed)
		}
	}
	if len(t.errs) > 0 {
		s.showCatalogForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateCatalogItem(ctx, body, gen.CreateCatalogItemParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CatalogItemHeaders); ok {
		http.Redirect(w, r, catalogItemPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createCatalogItem", res, err); show {
		s.showCatalogForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.CatalogProblems, i18n.CatalogCreateRefusedTitle, prob, m))
	}
}

// catalogOutcomes are a mapped key's outcomes the contract names.
var catalogOutcomes = map[string]i18n.Key{"mapped": i18n.CatalogMapMapped, "no_material": i18n.CatalogMapNoMaterial,
	"not_mappable": i18n.CatalogMapNotMappable}

// mapCatalog maps the item keys of the company's catalog onto the
// material master (mapCatalogItemMaterials) and answers with the API's
// report, every count the API's: the keys given a material, those no
// material has the number of, and those that could not be mapped with
// why. Refused, the company's catalog says why.
func (s *Server) mapCatalog(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.CatalogPath, i18n.CatalogBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	company, err := uuid.Parse(r.PostForm.Get(ui.FieldCompany))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.CatalogPath + "?" + ui.FieldCompany + "=" + company.String()
	res, err := s.API.MapCatalogItemMaterials(r.Context(), &gen.CatalogMaterialMapping{LegalEntityID: company},
		gen.MapCatalogItemMaterialsParams{IdempotencyKey: key})
	got, ok := res.(*gen.CatalogMaterialMappingReportHeaders)
	if !ok {
		if prob, show := s.refusal(w, r, p, "mapCatalogItemMaterials", res, err); show {
			q := r.URL.Query()
			q.Set(ui.FieldCompany, company.String())
			r.URL.RawQuery = q.Encode()
			s.showCatalogList(w, r, p, m, int(prob.Status), explainIn(i18n.CatalogProblems, i18n.CatalogMapRefusedTitle, prob, m))
		}
		return
	}
	rep := got.Response
	mp := ui.CatalogMapping{Company: joined(rep.CompanyCode, rep.CompanyName), Mapped: rep.MappedItems, NoMaterial: rep.NoMaterialItems,
		NotMappable: rep.NotMappableItems, Back: back}
	for _, k := range rep.Keys {
		mp.Keys = append(mp.Keys, ui.CatalogKeyRow{Key: k.ItemKey, Outcome: labelOf(catalogOutcomes, k.Outcome),
			Material: joined(k.MaterialNumber.Or(""), k.MaterialDescription.Or("")), Reason: k.Reason.Or(""), Items: k.Items})
	}
	s.render(w, r, http.StatusOK, ui.CatalogMapped(s.page(i18n.CatalogMapTitle, ui.CatalogPath, p, m), mp))
}
