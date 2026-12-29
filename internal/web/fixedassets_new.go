package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new asset (createAsset; batch 122, lane fixedassets;
// ADR-0057 §5, §8; SAP AS01): its company, class and description, and
// optionally its cost center and profit center, each typed by its code
// and looked up in the company before the API is called. Every other
// rule is the API's (a class the company uses, a cost center its
// depreciation account may take, a profit center its cost center's),
// said by its problem's code with what was typed kept. The asset is
// created planned, numbered from the company's asset range, with its
// class's terms; an acquisition gives it its value.

// fixedAssetNewFields are the new asset's fields as the form posts them.
var fixedAssetNewFields = []string{ui.FieldCompany, ui.FieldFixedAssetClass, ui.FieldFixedAssetDescription, ui.FieldFixedAssetCenter,
	ui.FieldFixedAssetProfit}

// fixedAssetNewBarred answers a person who may not create assets with the
// form's page that says so (403), reading nothing more; false when they
// may.
func (s *Server) fixedAssetNewBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permFixedAssetChange) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.NewFixedAsset(s.page(i18n.FixedAssetNew, ui.FixedAssetsPath, p, m), ui.FixedAssetNew{Barred: true}))
	return true
}

// fixedAssetChoices are the form's companies, the classes of the chosen
// one (every class before one is chosen) and its centers' pick lists,
// searched as the person types.
func (s *Server) fixedAssetChoices(ctx context.Context, m me, f *ui.FixedAssetNew) {
	company := f.Values[ui.FieldCompany]
	f.Companies = companyOptions(s.companies(ctx, m), company)
	chosen, valid := idParam(company)
	if !valid {
		chosen = gen.OptUUID{}
	}
	f.Classes = s.fixedAssetClasses(ctx, chosen, f.Values[ui.FieldFixedAssetClass])
	f.Centers, f.Profits = s.lookupOf(m, ui.LookupCostCenter), s.lookupOf(m, ui.LookupProfitCenter)
}

// fixedAssetNew is the form, its company the one the address names, else
// the only one the person sees.
func (s *Server) fixedAssetNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.fixedAssetNewBarred(w, r, p, m) {
		return
	}
	ctx := r.Context()
	company := r.URL.Query().Get(ui.FieldCompany)
	if companies := s.companies(ctx, m); company == "" && len(companies) == 1 {
		for id := range companies {
			company = id.String()
		}
	}
	f := ui.FixedAssetNew{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{ui.FieldCompany: company}}
	s.fixedAssetChoices(ctx, m, &f)
	s.render(w, r, http.StatusOK, ui.NewFixedAsset(s.page(i18n.FixedAssetNew, ui.FixedAssetsPath, p, m), f))
}

// fixedAssetCreate creates the asset: done, the person goes to its page,
// which says so; not valid or refused, the form says why with what was
// typed kept.
func (s *Server) fixedAssetCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewFixedAssetPath, i18n.FixedAssetBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.fixedAssetNewBarred(w, r, p, m) {
		return
	}
	ctx := r.Context()
	f := ui.FixedAssetNew{CSRF: p.CSRF, Key: key, Values: map[string]string{}, Errors: map[string]ui.FormSaid{}}
	for _, name := range fixedAssetNewFields {
		f.Values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	for _, name := range []string{ui.FieldFixedAssetClass, ui.FieldFixedAssetCenter, ui.FieldFixedAssetProfit} {
		f.Values[name] = strings.ToUpper(f.Values[name])
	}
	s.fixedAssetChoices(ctx, m, &f)
	shell := s.page(i18n.FixedAssetNew, ui.FixedAssetsPath, p, m)
	body := s.fixedAssetNewBody(ctx, m, &f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.NewFixedAsset(shell, f))
		return
	}
	res, err := s.API.CreateAsset(ctx, body, gen.CreateAssetParams{IdempotencyKey: key})
	if got, ok := res.(*gen.AssetHeaders); ok {
		http.Redirect(w, r, fixedAssetPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createAsset", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal, f.Key = explainIn(i18n.FixedAssetProblems, i18n.FixedAssetCreateRefused, prob, m), uuid.NewString()
		s.render(w, r, int(prob.Status), ui.NewFixedAsset(shell, f))
	}
}

// fixedAssetNewBody checks what was sent and looks the centers up in the
// company: the asset to create, or nil with what is wrong said on the
// form.
func (s *Server) fixedAssetNewBody(ctx context.Context, m me, f *ui.FixedAssetNew) *gen.AssetCreate {
	v := f.Values
	body := gen.AssetCreate{ClassCode: v[ui.FieldFixedAssetClass], Description: v[ui.FieldFixedAssetDescription]}
	company, err := uuid.Parse(v[ui.FieldCompany])
	switch {
	case v[ui.FieldCompany] == "":
		f.Errors[ui.FieldCompany] = ui.FormSaid{Key: i18n.FixedAssetCompanyNeeded}
	case err != nil:
		f.Errors[ui.FieldCompany] = ui.FormSaid{Key: i18n.FixedAssetCompanyUnknown}
	default:
		body.LegalEntityID = company
	}
	if body.ClassCode == "" {
		f.Errors[ui.FieldFixedAssetClass] = ui.FormSaid{Key: i18n.FixedAssetClassNeeded}
	}
	if body.Description == "" {
		f.Errors[ui.FieldFixedAssetDescription] = ui.FormSaid{Key: i18n.FixedAssetDescriptionNeeded}
	}
	if err == nil {
		body.CostCenterID = s.fixedAssetCenterOf(ctx, m, company, v[ui.FieldFixedAssetCenter], false, f.Errors)
		body.ProfitCenterID = s.fixedAssetCenterOf(ctx, m, company, v[ui.FieldFixedAssetProfit], true, f.Errors)
	}
	if len(f.Errors) > 0 {
		return nil
	}
	return &body
}

// fixedAssetCenterOf is the id of the company's cost center (or, with
// profit, profit center) of the code picked: none for no code; a code
// that is no entry of the company's pick list (pickedOr), or, typed by
// a person who may not read that list, one none has, or a lookup that
// failed, is said on its field.
func (s *Server) fixedAssetCenterOf(ctx context.Context, m me, company uuid.UUID, code string, profit bool, errs map[string]ui.FormSaid) gen.OptUUID {
	if code == "" {
		return gen.OptUUID{}
	}
	field, unknown, kind := ui.FieldFixedAssetCenter, i18n.FixedAssetCenterUnknown, ui.LookupCostCenter
	find := finderOf(s, ctx, "cost center", func(code string) (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), Code: gen.NewOptString(code)})
	}, costCenterItems, func(c gen.CostCenter) uuid.UUID { return c.ID })
	if profit {
		field, unknown, kind = ui.FieldFixedAssetProfit, i18n.FixedAssetProfitUnknown, ui.LookupProfitCenter
		find = finderOf(s, ctx, "profit center", func(code string) (any, error) {
			return s.API.ListProfitCenters(ctx, gen.ListProfitCentersParams{LegalEntityID: gen.NewOptUUID(company), Code: gen.NewOptString(code)})
		}, profitCenterItems, profitCenterID)
	}
	id, known, why := s.pickedOr(ctx, m, kind, company, find)(code)
	switch {
	case why != "":
		errs[field] = ui.FormSaid{Key: why}
	case !known:
		errs[field] = ui.FormSaid{Key: unknown}
	}
	return gen.NewOptUUID(id)
}
