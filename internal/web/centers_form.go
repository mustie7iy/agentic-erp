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

// The new cost center's form (createCostCenter, SAP KS01): it requests the
// center, which the API creates pending together with its center change
// of kind create; it becomes active, with its first period, when a
// controller approves (ADR-0050 §11). The company is chosen first, so
// that the form offers its active profit centers and starts the validity
// on its date today; the standard cost center hierarchy's nodes are
// offered for where the center goes (none: the API places it in the
// hierarchy's UNASSIGNED leaf, for a controller to place later). The
// shapes are the contract's, checked before the API is called so a typed
// value stays on the page (supplierDraft's, suppliers_form.go); the
// category and everything else is the API's to refuse. The form keeps its
// idempotency key until the API answers, so a resubmit never requests
// twice; the API keeps a refusal under its key too, so the form refused
// takes a new one. A person who may not request cost centers is told so with 403, and
// nothing is read for them (GET and POST alike).

// centerCreateFields are the new cost center's fields, with the API's
// name of each.
var centerCreateFields = []supplierField{
	{name: ui.FieldCompany, api: "legal_entity_id", required: true, max: 36, shape: uuidText},
	{name: ui.FieldCenterCode, api: "code", required: true, max: 10, shape: centerCodeForm, fold: strings.ToUpper},
	{name: ui.FieldCenterName, api: "name", required: true, max: 100},
	{name: ui.FieldCenterResponsible, api: "responsible", required: true, max: 100},
	{name: ui.FieldCenterDescription, api: "description", max: 500},
	{name: ui.FieldCenterCategory, api: "category", required: true, max: 10, shape: centerCategoryForm, fold: strings.ToUpper},
	{name: ui.FieldProfitCenter, api: "profit_center_id", max: 36, shape: uuidText},
	{name: ui.FieldCenterFrom, api: "valid_from", required: true, date: true},
	{name: ui.FieldCenterTo, api: "valid_to", date: true},
	{name: ui.FieldCenterNode, api: "standard_node_id", max: 36, shape: uuidText},
	{name: ui.FieldCenterReason, api: "reason", required: true, max: 2000},
}

// centerNew is the form, of the company the address names.
func (s *Server) centerNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permChangeCenters) {
		s.render(w, r, http.StatusForbidden, ui.NewCostCenter(s.page(i18n.CenterNewTitle, ui.CostCentersPath, p, m), ui.CenterForm{Barred: true}))
		return
	}
	d := supplierDraft{fields: centerCreateFields, values: map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}, errs: map[string]i18n.Key{}}
	s.showCenterForm(w, r, p, m, http.StatusOK, d, uuid.NewString(), true)
}

// showCenterForm renders the form with status: the choice of a company
// when none of the person's is chosen, else the form of the company,
// holding what was typed and the key it is sent with; a fresh form's
// validity starts on the company's date today.
func (s *Server) showCenterForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, d supplierDraft, key string, fresh bool) {
	ctx := r.Context()
	companies := s.companies(ctx, m)
	f := ui.CenterForm{CSRF: p.CSRF, Key: key, Values: d.values, Errors: d.errs, Refusal: d.refusal}
	options := companyOptions(companies, d.values[ui.FieldCompany])
	chosen := datedCompany(d.values[ui.FieldCompany], options)
	id, err := uuid.Parse(chosen)
	name, known := companies[id]
	switch {
	case len(options) == 0:
		f.NoCompany = true
	case err != nil || !known:
		f.Companies = options
	default:
		f.Company, f.CompanyName, d.values[ui.FieldCompany] = chosen, name, chosen
		if fresh {
			d.values[ui.FieldCenterFrom] = s.today(ctx, m, chosen)
		}
		f.Profits = s.centerProfitOptions(ctx, id, d.values[ui.FieldProfitCenter])
		f.Nodes = s.centerNodes(ctx, d.values[ui.FieldCenterNode])
		f.Categories = s.lookupList(ctx, m, ui.LookupCostCenterCategory, uuid.Nil)
	}
	s.render(w, r, status, ui.NewCostCenter(s.page(i18n.CenterNewTitle, ui.CostCentersPath, p, m), f))
}

// centerNodes are the nodes of the tenant's standard cost center
// hierarchy (listHierarchies, getHierarchy) in tree order, each by its
// code and name below its parent, the chosen one (by its id) selected;
// none when the tenant has no standard hierarchy yet, nil when they could
// not be read (logged).
func (s *Server) centerNodes(ctx context.Context, chosen string) []ui.Option {
	res, err := s.API.ListHierarchies(ctx, gen.ListHierarchiesParams{Kind: gen.NewOptString("cost_center"), IsStandard: gen.NewOptBool(true),
		PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.HierarchyPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the hierarchies could not be read", unanswered("listHierarchies", res, err)...)
		return nil
	}
	if len(page.Items) == 0 {
		return []ui.Option{}
	}
	tres, err := s.API.GetHierarchy(ctx, gen.GetHierarchyParams{ID: page.Items[0].ID})
	tree, ok := tres.(*gen.HierarchyTreeHeaders)
	if !ok {
		s.Log.WarnContext(ctx, "web: the standard hierarchy could not be read", unanswered("getHierarchy", tres, err)...)
		return nil
	}
	out := make([]ui.Option, 0, len(tree.Response.Nodes))
	for _, n := range tree.Response.Nodes {
		indent := strings.Repeat("  ", max(int(n.Level)-1, 0))
		out = append(out, ui.Option{Value: n.ID.String(), Text: indent + codeName(n.Code, n.Name), Selected: n.ID.String() == chosen})
	}
	return out
}

// centerCreate requests the new cost center (createCostCenter): done, the
// person goes to its page, which shows it pending with its change waiting
// for approval; not valid or refused, the form says why and keeps what
// was typed (and, not valid, its key).
func (s *Server) centerCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCostCenterPath, i18n.CenterBackList)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permChangeCenters) {
		// Nothing is read or sent for a person the API would refuse.
		s.render(w, r, http.StatusForbidden, ui.NewCostCenter(s.page(i18n.CenterNewTitle, ui.CostCentersPath, p, m), ui.CenterForm{Barred: true}))
		return
	}
	d := readPartnerDraft(r.PostForm, centerCreateFields)
	d.check()
	s.centerCategoryListed(r.Context(), m, &d)
	if !d.valid() {
		s.showCenterForm(w, r, p, m, http.StatusUnprocessableEntity, d, key, false)
		return
	}
	body := centerCreateBody(d.values)
	res, err := s.API.CreateCostCenter(r.Context(), &body, gen.CreateCostCenterParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CostCenterHeaders); ok {
		http.Redirect(w, r, centerPath(got.Response.ID)+"?"+centerDoneField+"="+centerCreated, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createCostCenter", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.CenterProblems, i18n.CenterNewRefused, prob, m)
		// The API keeps its answer under the key, the refusal too: what is
		// sent again, corrected, is another request.
		s.showCenterForm(w, r, p, m, int(prob.Status), d, uuid.NewString(), false)
	}
}

// centerCreateBody is the request the checked form makes; check took
// every id and date it holds.
func centerCreateBody(v map[string]string) gen.CostCenterCreate {
	b := gen.CostCenterCreate{LegalEntityID: uuid.MustParse(v[ui.FieldCompany]), Code: v[ui.FieldCenterCode], Name: v[ui.FieldCenterName],
		Description: optText(v[ui.FieldCenterDescription]), Responsible: v[ui.FieldCenterResponsible], Category: v[ui.FieldCenterCategory],
		ValidFrom: dayOf(v[ui.FieldCenterFrom]).Value, ValidTo: dayOf(v[ui.FieldCenterTo]), Reason: v[ui.FieldCenterReason]}
	b.ProfitCenterID = optID(v[ui.FieldProfitCenter])
	b.StandardNodeID = optID(v[ui.FieldCenterNode])
	return b
}

// optID is an optional id: absent when empty (check took any other).
func optID(v string) gen.OptUUID {
	id, err := uuid.Parse(v)
	if err != nil {
		return gen.OptUUID{}
	}
	return gen.NewOptUUID(id)
}
