package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A customer's page (batch 119, lane customers) reads the customer, the
// companies' names, its credit limits, its sales data and its credit
// exposure in one company (the query's, else its first): with
// getCurrentPrincipal six calls (ADR-0052 §10). A read the person may not
// make is not made and its section not shown; one the API refuses is
// explained in its place. Every figure is the API's: the page adds and
// compares nothing.

// customerListSize is how many credit limits and sales data the page
// lists at a time, each paged by its own token.
const customerListSize = 25

// The values of the open enumerations of the customers' pages the catalog
// names, and the notices of what was just done.
var (
	limitStatuses = map[string]i18n.Key{"pending": i18n.CustomerLimitPending, "active": i18n.CustomerLimitActive}
	customerDone  = map[string]i18n.Key{"created": i18n.CustomerDoneCreated, "created_warned": i18n.CustomerDoneWarned, "sales_data": i18n.SalesDataDone}
)

// customer is a customer's page.
func (s *Server) customer(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	bp, _, ok := s.readPartner(w, r, p, m, id, customerReading)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	cp := ui.CustomerPage{Partner: supplierPage(bp, companies), Done: customerDone[q.Get("done")], CreditShown: m.may(permReadCredit),
		SalesShown: m.may(permReadSalesData)}
	current := shownCompany(bp, q.Get(ui.FieldCompany))
	cp.Companies = customerCompanies(bp, companies, current, m)
	cp.Partner.Privacy = ui.PersonalDataPath(ui.CustomersPath, id.String())
	if m.may(permChangeSuppliers) {
		cp.Partner.Change = ui.PartnerChangePath(id.String())
	}
	customerLinks(&cp, id, current, m)
	if cp.CreditShown && !s.customerCredit(w, r, p, m, id, current, q, &cp) {
		return
	}
	if cp.SalesShown && !s.customerSales(w, r, p, m, id, q, &cp) {
		return
	}
	s.render(w, r, http.StatusOK, ui.CustomerDocument(s.page(i18n.CustomerOne, ui.CustomersPath, p, m), cp))
}

// partnerReading is what tells one role's page of a business partner
// from another's when the partner cannot be read: the page's title and
// the way back to the role's list.
type partnerReading struct {
	one, list, refused i18n.Key
	path               string
	problems           map[string]i18n.Key
}

// customerReading is a customer's page's.
var customerReading = partnerReading{one: i18n.CustomerOne, list: i18n.CustomerTitle, refused: i18n.CustomerRefusedTitle, path: ui.CustomersPath,
	problems: i18n.CustomerProblems}

// readPartner reads the partner (getBusinessPartner) and its ETag. ok is
// false when the answer is already written: not found, or the refusal on
// a page of its own.
func (s *Server) readPartner(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, pr partnerReading) (gen.BusinessPartner, string, bool) {
	res, err := s.API.GetBusinessPartner(r.Context(), gen.GetBusinessPartnerParams{ID: id})
	if got, ok := res.(*gen.GetBusinessPartnerOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	if prob, show := s.refusal(w, r, p, "getBusinessPartner", res, err); show && prob.Status == http.StatusNotFound {
		s.notFound(w, r)
	} else if show {
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(pr.one, pr.path, p, m), pr.refused, pr.path, pr.list,
			*explainIn(pr.problems, pr.refused, prob, m)))
	}
	return gen.BusinessPartner{}, "", false
}

// shownCompany is the company whose exposure the page shows: the one the
// query names when the customer is set up there, else its first; none
// when it is set up in no company.
func shownCompany(bp gen.BusinessPartner, asked string) uuid.UUID {
	for _, c := range bp.CustomerCompanies {
		if c.LegalEntityID.String() == asked {
			return c.LegalEntityID
		}
	}
	if len(bp.CustomerCompanies) == 0 {
		return uuid.Nil
	}
	return bp.CustomerCompanies[0].LegalEntityID
}

// customerCompanies are the customer's data per company as the API
// answers it, the company by name (by its id when the person may not
// read the name), each with the way to its exposure and, for a person who
// may set one, to its credit limit's form.
func customerCompanies(bp gen.BusinessPartner, companies map[uuid.UUID]string, current uuid.UUID, m me) []ui.CustomerCompany {
	out := make([]ui.CustomerCompany, 0, len(bp.CustomerCompanies))
	for _, c := range bp.CustomerCompanies {
		name, named := companies[c.LegalEntityID]
		if !named {
			name = c.LegalEntityID.String()
		}
		v := ui.CustomerCompany{Company: name, Named: named, Account: c.ReconciliationAccountNumber, Term: c.PaymentTermCode,
			PostingBlocked: c.IsPostingBlocked}
		if m.may(permReadCredit) {
			v.Current = c.LegalEntityID == current
			v.Exposure = ui.CustomerIn(bp.ID.String(), c.LegalEntityID.String())
		}
		if m.may(permWriteCredit) {
			v.Limit = ui.CustomerCreditLimitIn(bp.ID.String(), c.LegalEntityID.String())
		}
		out = append(out, v)
	}
	return out
}

// customerLinks are the ways to the customer's documents the person may
// read (advisory: the pages behind them decide), each narrowed to the
// customer: its orders, its invoices, its account statement in the company
// the page shows, and the form of its credit limit.
func customerLinks(cp *ui.CustomerPage, id, company uuid.UUID, m me) {
	customer := url.Values{ui.CustomerFilter: {id.String()}}
	if m.may(permReadSalesOrders) {
		cp.Orders = ui.SalesOrdersPath + "?" + customer.Encode()
	}
	if m.may(permReadReceivables) {
		cp.Invoices = ui.ArInvoicesPath + "?" + customer.Encode()
		statement := ""
		if company != uuid.Nil {
			statement = company.String()
		}
		cp.Statement = ui.ReceivablesStatementFor(id.String(), statement)
	}
	if m.may(permWriteCredit) {
		cp.NewLimit = ui.CustomerCreditLimitPath(id.String())
	}
	if m.may(permWriteSalesData) {
		cp.NewSales = ui.CustomerSalesDataPath(id.String(), "")
	}
}

// customerCredit reads the customer's credit limits and its exposure in
// the company shown. ok is false when the answer is already written; a
// refusal is shown in the section's place.
func (s *Server) customerCredit(w http.ResponseWriter, r *http.Request, p *person, m me, id, company uuid.UUID, q url.Values, cp *ui.CustomerPage) bool {
	lp := gen.ListCreditLimitsParams{CustomerID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(customerListSize)}
	if v := q.Get("limits_page"); v != "" {
		lp.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListCreditLimits(r.Context(), lp)
	if page, ok := res.(*gen.CustomerCreditLimitPage); ok {
		for _, l := range page.Items {
			cp.Limits = append(cp.Limits, limitView(l, m))
		}
		if next := page.NextPageToken.Or(""); next != "" {
			cp.LimitsMore = customerPath(id) + "?" + with(without(q, "done"), "limits_page", next).Encode()
		}
	} else if cp.LimitsError, ok = s.inPlace(w, r, p, m, i18n.CustomerProblems, "listCreditLimits", res, err, i18n.CustomerRefusedTitle,
		"limits-refusal"); !ok {
		return false
	}
	if company == uuid.Nil {
		return true
	}
	eres, err := s.API.GetCreditExposure(r.Context(), gen.GetCreditExposureParams{LegalEntityID: company, CustomerID: id})
	if e, ok := eres.(*gen.CreditExposure); ok {
		cp.Exposure = exposureView(*e)
		return true
	}
	var ok bool
	cp.ExposureError, ok = s.inPlace(w, r, p, m, i18n.CustomerProblems, "getCreditExposure", eres, err, i18n.CustomerRefusedTitle, "exposure-refusal")
	return ok
}

// limitView is a credit limit as the API answers it, with the way to its
// form for a person who may set one.
func limitView(l gen.CustomerCreditLimit, m me) ui.CustomerLimit {
	v := ui.CustomerLimit{Company: l.CompanyCode + " " + l.CompanyName, Limit: moneyOf(l.Limit), From: optionalDay(l.ValidFrom), To: optionalDay(l.ValidTo),
		Review: optionalDay(l.NextReviewOn), Status: labelOf(limitStatuses, l.Status), Pending: l.PendingChangeID.Set}
	if m.may(permWriteCredit) {
		v.Path = ui.CustomerCreditLimitIn(l.CustomerID.String(), l.LegalEntityID.String())
	}
	return v
}

// exposureView is a customer's exposure as the API computed it.
func exposureView(e gen.CreditExposure) *ui.CustomerExposure {
	v := &ui.CustomerExposure{Company: e.CompanyCode + " " + e.CompanyName, Day: e.Day, OpenItems: moneyOf(e.OpenItems), OpenOrders: moneyOf(e.OpenOrders),
		Exposure: moneyOf(e.Exposure), Items: e.OpenItemCount, Orders: e.OpenOrderCount, Within: e.IsWithinLimit}
	if l, ok := e.Limit.Get(); ok {
		m := moneyOf(l)
		v.Limit = &m
	}
	if a, ok := e.Available.Get(); ok {
		m := moneyOf(a)
		v.Available = &m
	}
	return v
}

// customerSales reads a page of the customer's sales data. ok is false
// when the answer is already written; a refusal is shown in its place.
func (s *Server) customerSales(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, cp *ui.CustomerPage) bool {
	sp := gen.ListCustomerSalesDataParams{CustomerID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(customerListSize)}
	if v := q.Get("sales_page"); v != "" {
		sp.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListCustomerSalesData(r.Context(), sp)
	if page, ok := res.(*gen.CustomerSalesDataPage); ok {
		for _, d := range page.Items {
			v := ui.CustomerSales{Company: d.CompanyCode + " " + d.CompanyName, PriceGroup: d.PriceGroup.Or(""),
				PriceGroupName: d.PriceGroupName.Or(""), Partial: labelOf(ui.PartialDeliveryKeys, d.PartialDelivery)}
			if m.may(permWriteSalesData) {
				v.Change = ui.CustomerSalesDataPath(id.String(), d.LegalEntityID.String())
			}
			cp.Sales = append(cp.Sales, v)
		}
		if next := page.NextPageToken.Or(""); next != "" {
			cp.SalesMore = customerPath(id) + "?" + with(without(q, "done"), "sales_page", next).Encode()
		}
		return true
	}
	var ok bool
	cp.SalesError, ok = s.inPlace(w, r, p, m, i18n.CustomerProblems, "listCustomerSalesData", res, err, i18n.CustomerRefusedTitle, "sales-refusal")
	return ok
}
