package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A customer's sales data in a company (ADR-0067 §13, T80f, V260; lane
// scrsales): the form that sets it up in a company the customer is set
// up in and has none in yet (createCustomerSalesData), or changes the
// one the customer's page leads to at the version read
// (updateCustomerSalesData): its price group and its partial delivery
// rule. Which group exists is the API's to say.

// permWriteSalesData is the x-permission of both writes.
const permWriteSalesData = "sales.customer_sales_data.write"

// maxPriceGroup is the most characters a price group has;
// salesDataPageSize how many of a customer's sales data the form reads,
// one a company (a tenant has far fewer companies).
const (
	maxPriceGroup     = 10
	salesDataPageSize = 100
)

// salesDataReads are the form's reads: the customer, its sales data and
// the companies' names, and the price groups' pick list (ADR-0087).
var salesDataReads = []Operation{opMe, opGetPartner, opCompanies, {ID: "listCustomerSalesData", HiddenBy: permReadSalesData}, opPickList}

// salesDataScreens are the operations of the form's routes.
var salesDataScreens = map[string][]Operation{
	"GET /customers/{id}/sales-data": salesDataReads,
	"POST /customers/{id}/sales-data": append([]Operation{{ID: "createCustomerSalesData", HiddenBy: permWriteSalesData, HumanOnly: true},
		{ID: "updateCustomerSalesData", HiddenBy: permWriteSalesData, HumanOnly: true, Write: true}}, salesDataReads...),
}

// salesDataRoutes routes the form; routes.go's screenRoutes calls it.
func (s *Server) salesDataRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CustomersPath+"/{id}/"+ui.CustomerSalesDataSub, s.signedIn(s.salesData))
	route("POST "+ui.CustomersPath+"/{id}/"+ui.CustomerSalesDataSub, s.signedIn(s.csrf(s.saveSalesData)))
}

// salesDataTyped is what the form sent and what is wrong with it.
type salesDataTyped struct {
	company, group, partial, id, wasGroup, wasPartial string
	companyID, salesID                                uuid.UUID
	companyErr, groupErr, partialErr, nothing         i18n.Key
}

// salesData is the form of the company the address names: its sales data
// when the customer has some there, else a new one's.
func (s *Server) salesData(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSalesData(w, r, p, m, id, http.StatusOK, salesDataTyped{company: r.URL.Query().Get(ui.FieldCompany)}, nil, true)
}

// showSalesData reads the customer and its sales data and renders the
// form with status. fresh: the form shows what the sales data holds, not
// what was typed.
func (s *Server) showSalesData(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t salesDataTyped, refused *ui.Refusal,
	fresh bool) {
	page := s.page(i18n.SalesDataTitle, ui.CustomersPath, p, m)
	if !m.may(permWriteSalesData) {
		s.render(w, r, http.StatusForbidden, ui.CustomerSalesData(page, ui.SalesDataForm{Barred: true}))
		return
	}
	bp, _, ok := s.readPartner(w, r, p, m, id, customerReading)
	if !ok {
		return
	}
	existing, ok := s.salesDataOf(w, r, p, m, id)
	if !ok {
		return
	}
	f := ui.SalesDataForm{Number: bp.Number, CustomerPath: customerPath(id), Action: ui.CustomerSalesDataPath(id.String(), ""), CSRF: p.CSRF,
		Key: uuid.NewString(), PriceGroup: t.group, Partial: t.partial, CompanyError: t.companyErr, GroupError: t.groupErr, PartialE: t.partialErr,
		Nothing: t.nothing, Refusal: refused, Groups: s.lookupList(r.Context(), m, ui.LookupPriceGroup, uuid.Nil)}
	if d, ok := existing[t.company]; ok {
		f.SalesDataID, f.Company, f.CompanyID, f.ETag = d.ID.String(), codeName(d.CompanyCode, d.CompanyName), d.LegalEntityID.String(), etag.Format(d.Version)
		f.WasPriceGroup, f.WasPartial = d.PriceGroup.Or(""), d.PartialDelivery
		if fresh {
			f.PriceGroup, f.Partial = f.WasPriceGroup, f.WasPartial
		}
	} else {
		f.Companies = setUpIn(bp, existing, s.companies(r.Context(), m), t.company)
		f.None = len(f.Companies) == 0
	}
	s.render(w, r, status, ui.CustomerSalesData(page, f))
}

// salesDataOf are the customer's sales data by company (its first page
// of listCustomerSalesData, which holds one a company); ok is false when
// the answer is already written.
func (s *Server) salesDataOf(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (map[string]gen.CustomerSalesData, bool) {
	res, err := s.API.ListCustomerSalesData(r.Context(), gen.ListCustomerSalesDataParams{CustomerID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(salesDataPageSize)})
	page, ok := res.(*gen.CustomerSalesDataPage)
	if !ok {
		if prob, show := s.refusal(w, r, p, "listCustomerSalesData", res, err); show {
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.SalesDataTitle, ui.CustomersPath, p, m), i18n.SalesDataRefused,
				customerPath(id), i18n.SalesDataBack, *explainIn(i18n.CustomerProblems, i18n.SalesDataRefused, prob, m)))
		}
		return nil, false
	}
	out := make(map[string]gen.CustomerSalesData, len(page.Items))
	for _, d := range page.Items {
		out[d.LegalEntityID.String()] = d
	}
	return out, true
}

// setUpIn are the companies the customer is set up in without sales data,
// by name (by id when the name cannot be read), chosen marked.
func setUpIn(bp gen.BusinessPartner, existing map[string]gen.CustomerSalesData, names map[uuid.UUID]string, chosen string) []ui.Option {
	var out []ui.Option
	for _, c := range bp.CustomerCompanies {
		if _, has := existing[c.LegalEntityID.String()]; has {
			continue
		}
		name, ok := names[c.LegalEntityID]
		if !ok {
			name = c.LegalEntityID.String()
		}
		out = append(out, ui.Option{Value: c.LegalEntityID.String(), Text: name, Selected: c.LegalEntityID.String() == chosen})
	}
	return out
}

// saveSalesData sets the sales data up or changes it: done, the
// customer's page says so; refused, the form says why with what was
// typed kept.
func (s *Server) saveSalesData(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.CustomerSalesDataPath(id.String(), "")
	key, ok := s.formKey(w, r, back, i18n.SalesDataBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := salesDataOfForm(r)
	if !m.may(permWriteSalesData) || !t.check() || !s.salesDataGroupListed(r.Context(), m, &t) {
		s.showSalesData(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil, false)
		return
	}
	res, op, err := s.sendSalesData(r, id, t, key)
	if _, ok := res.(*gen.CustomerSalesDataHeaders); ok {
		http.Redirect(w, r, customerPath(id)+"?done=sales_data", http.StatusSeeOther)
		return
	}
	if _, ok := res.(*gen.UpdateCustomerSalesDataOKHeaders); ok {
		http.Redirect(w, r, customerPath(id)+"?done=sales_data", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		s.showSalesData(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.SalesDataProblems, i18n.SalesDataRefused, prob, m), false)
	}
}

// salesDataOfForm is what the form sent.
func salesDataOfForm(r *http.Request) salesDataTyped {
	f := r.PostForm
	return salesDataTyped{company: f.Get(ui.FieldCompany), group: strings.ToUpper(strings.TrimSpace(f.Get(ui.FieldPriceGroup))),
		partial: f.Get(ui.FieldPartialDelivery), id: f.Get(ui.FieldSalesDataID), wasGroup: f.Get(ui.FieldWasPriceGroup), wasPartial: f.Get(ui.FieldWasPartial)}
}

// check checks what was sent before the API is called: a company to set
// up in, a group of at most ten characters, a rule the form offers and,
// for a change, something changed.
func (t *salesDataTyped) check() bool {
	var err error
	if t.companyID, err = uuid.Parse(t.company); t.id == "" && err != nil {
		t.companyErr = i18n.SalesDataCompanyNeeded
	}
	if utf8.RuneCountInString(t.group) > maxPriceGroup {
		t.groupErr = i18n.SalesDataGroupTooLong
	}
	if !slices.Contains(ui.PartialDeliveries, t.partial) {
		t.partialErr = i18n.SalesDataPartialNeeded
	}
	if t.salesID, err = uuid.Parse(t.id); t.id != "" && (err != nil || t.group == t.wasGroup && t.partial == t.wasPartial) {
		t.nothing = i18n.SalesDataNothing
	}
	return t.companyErr == "" && t.groupErr == "" && t.partialErr == "" && t.nothing == ""
}

// salesDataGroupListed holds a price group chosen anew to the picker's
// rule (pickedCode, ADR-0087): one that is no entry of the price groups'
// list is said on its field and nothing is sent. A group the sales data
// already holds is not judged again, so its other field can change; a
// person who may not read the list sends the group as typed.
func (s *Server) salesDataGroupListed(ctx context.Context, m me, t *salesDataTyped) bool {
	if t.group != "" && t.group != t.wasGroup {
		t.groupErr = s.pickedCode(ctx, m, ui.LookupPriceGroup, uuid.Nil, t.group, false)
	}
	return t.groupErr == ""
}

// sendSalesData creates the sales data, or sends what changed of it.
func (s *Server) sendSalesData(r *http.Request, customer uuid.UUID, t salesDataTyped, key string) (any, string, error) {
	if t.id == "" {
		body := &gen.CustomerSalesDataCreate{LegalEntityID: t.companyID, CustomerID: customer, PartialDelivery: gen.NewOptString(t.partial)}
		if t.group != "" {
			body.PriceGroup = gen.NewOptString(t.group)
		}
		res, err := s.API.CreateCustomerSalesData(r.Context(), body, gen.CreateCustomerSalesDataParams{IdempotencyKey: key})
		return res, "createCustomerSalesData", err
	}
	body := &gen.CustomerSalesDataUpdate{}
	if t.group != t.wasGroup {
		// An emptied group is sent as null: none.
		body.PriceGroup = gen.NewOptNilString(t.group)
		body.PriceGroup.Null = t.group == ""
	}
	if t.partial != t.wasPartial {
		body.PartialDelivery = gen.NewOptString(t.partial)
	}
	res, err := s.API.UpdateCustomerSalesData(r.Context(), body, gen.UpdateCustomerSalesDataParams{ID: t.salesID,
		IfMatch: r.PostForm.Get(ui.FieldIfMatch), IdempotencyKey: key})
	return res, "updateCustomerSalesData", err
}
