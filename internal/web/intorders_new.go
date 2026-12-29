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

// The form of a new internal order (createInternalOrder; batch 121, lane
// intorders; SAP KO01): its company, name and responsible cost center,
// typed by its code and looked up in the company before the API is
// called, and optionally its order type and its code. Every other rule
// is the API's (a code its type's number range can issue or must draw,
// a cost center active in the company), said by its problem's code with
// what was typed kept. The order is created in status created, to be
// released on its page.

// intOrderNewFields are the new order's fields as the form posts them.
var intOrderNewFields = []string{ui.FieldCompany, ui.FieldIntOrderName, ui.FieldIntOrderCenter, ui.FieldIntOrderType, ui.FieldIntOrderCode}

// intOrderNewBarred answers a person who may not create internal orders
// with the form's page that says so (403), reading nothing more; false
// when they may.
func (s *Server) intOrderNewBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permIntOrderWrite) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.NewIntOrder(s.page(i18n.IntOrderNew, ui.InternalOrdersPath, p, m), ui.IntOrderNew{Barred: true}))
	return true
}

// intOrderNew is the form, its company the one the address names, else
// the only one the person sees.
func (s *Server) intOrderNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.intOrderNewBarred(w, r, p, m) {
		return
	}
	companies := s.companies(r.Context(), m)
	company := r.URL.Query().Get(ui.FieldCompany)
	if company == "" && len(companies) == 1 {
		for id := range companies {
			company = id.String()
		}
	}
	f := ui.IntOrderNew{CSRF: p.CSRF, Key: uuid.NewString(), Companies: companyOptions(companies, company), Values: map[string]string{ui.FieldCompany: company},
		Picks: s.intOrderNewPicks(r.Context(), m, company)}
	s.render(w, r, http.StatusOK, ui.NewIntOrder(s.page(i18n.IntOrderNew, ui.InternalOrdersPath, p, m), f))
}

// intOrderCreate creates the order: done, the person goes to its page,
// which says so; refused, the form says why with what was typed kept.
func (s *Server) intOrderCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewInternalOrderPath, i18n.IntOrderBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.intOrderNewBarred(w, r, p, m) {
		return
	}
	ctx := r.Context()
	f := ui.IntOrderNew{CSRF: p.CSRF, Key: key, Values: map[string]string{}, Errors: map[string]i18n.Key{}}
	for _, name := range intOrderNewFields {
		f.Values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	for _, name := range []string{ui.FieldIntOrderCenter, ui.FieldIntOrderType, ui.FieldIntOrderCode} {
		f.Values[name] = strings.ToUpper(f.Values[name])
	}
	f.Companies = companyOptions(s.companies(ctx, m), f.Values[ui.FieldCompany])
	shell := s.page(i18n.IntOrderNew, ui.InternalOrdersPath, p, m)
	f.Picks = s.intOrderNewPicks(ctx, m, f.Values[ui.FieldCompany])
	body := s.intOrderNewBody(ctx, m, &f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.NewIntOrder(shell, f))
		return
	}
	res, err := s.API.CreateInternalOrder(ctx, body, gen.CreateInternalOrderParams{IdempotencyKey: key})
	if got, ok := res.(*gen.InternalOrderHeaders); ok {
		http.Redirect(w, r, intOrderPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createInternalOrder", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal, f.Key = explainIn(i18n.IntOrderProblems, i18n.IntOrderCreateRefused, prob, m), uuid.NewString()
		s.render(w, r, int(prob.Status), ui.NewIntOrder(shell, f))
	}
}

// intOrderNewBody checks what was sent and looks the responsible cost
// center up in the company: the order to create, or nil with what is
// wrong said on the form.
func (s *Server) intOrderNewBody(ctx context.Context, m me, f *ui.IntOrderNew) *gen.InternalOrderCreate {
	v := f.Values
	body := gen.InternalOrderCreate{Name: v[ui.FieldIntOrderName], OrderType: optional(v[ui.FieldIntOrderType]), Code: optional(v[ui.FieldIntOrderCode])}
	company, err := uuid.Parse(v[ui.FieldCompany])
	switch {
	case v[ui.FieldCompany] == "":
		f.Errors[ui.FieldCompany] = i18n.IntOrderCompanyNeeded
	case err != nil:
		f.Errors[ui.FieldCompany] = i18n.IntOrderCompanyUnknown
	default:
		body.LegalEntityID = company
	}
	if body.Name == "" {
		f.Errors[ui.FieldIntOrderName] = i18n.IntOrderNameNeeded
	}
	if v[ui.FieldIntOrderCenter] == "" {
		f.Errors[ui.FieldIntOrderCenter] = i18n.IntOrderCenterNeeded
	} else if err == nil {
		body.ResponsibleCostCenterID = s.intOrderPickedCenter(ctx, m, company, v[ui.FieldIntOrderCenter], f.Errors)
	}
	if err == nil && v[ui.FieldIntOrderType] != "" { // chosen from the company's types: the picker's rule
		if why := s.pickedCode(ctx, m, ui.LookupInternalOrderType, company, v[ui.FieldIntOrderType], false); why != "" {
			f.Errors[ui.FieldIntOrderType] = why
		}
	}
	if len(f.Errors) > 0 {
		return nil
	}
	return &body
}

// intOrderPickedCenter is the id of the company's cost center an
// order's form names: the one picked from the cost centers' list for a
// person who reads it (pickedFinder: the picker's rule, said on the
// field), else intOrderCenterOf's, found by the cost centers' own read.
func (s *Server) intOrderPickedCenter(ctx context.Context, m me, company uuid.UUID, code string, errs map[string]i18n.Key) uuid.UUID {
	find, picks := s.pickedFinder(ctx, m, ui.LookupCostCenter, company)
	if !picks {
		return s.intOrderCenterOf(ctx, company, code, errs)
	}
	id, _, why := find(code)
	if why != "" {
		errs[ui.FieldIntOrderCenter] = why
	}
	return id
}

// intOrderCenterOf is the id of the company's cost center of the code;
// a code none has, or a lookup that failed, is said on the field
// (uuid.Nil).
func (s *Server) intOrderCenterOf(ctx context.Context, company uuid.UUID, code string, errs map[string]i18n.Key) uuid.UUID {
	find := finderOf(s, ctx, "cost center", func(code string) (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(company), Code: gen.NewOptString(code)})
	}, costCenterItems, func(c gen.CostCenter) uuid.UUID { return c.ID })
	id, known, why := find(code)
	switch {
	case why != "":
		errs[ui.FieldIntOrderCenter] = why
	case !known:
		errs[ui.FieldIntOrderCenter] = i18n.IntOrderCenterUnknown
	}
	return id
}
