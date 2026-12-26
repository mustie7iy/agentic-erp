package web

import (
	"cmp"
	"net/http"
	"net/url"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// creditBlocks is a company's credit block worklist
// (getCreditBlockWorklist): the API's is a company's, so the page shows
// the company chosen, else the default (defaultCompany); without the
// companies to choose from it says so and reads nothing more.
func (s *Server) creditBlocks(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.CreditBlockList{Customer: q.Get(ui.FieldSalesCustomer)}
	l.Companies = companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))
	chosen := defaultCompanyIn(q, recentCompany(r), l.Companies)
	params := gen.GetCreditBlockWorklistParams{PageSize: gen.NewOptInt32(salesOrderPageSize)}
	company, companyOK := idParam(chosen)
	customer, customerOK := idParam(l.Customer)
	status := http.StatusOK
	switch {
	case !companyOK || !customerOK:
		l.Invalid, status = true, http.StatusBadRequest
	case !company.Set:
		l.NoCompany = true
	default:
		params.LegalEntityID, params.CustomerID = company.Value, customer
		setString(&params.PageToken, q.Get(ui.FieldPage))
		status = s.creditBlockPage(w, r, p, m, params, q, &l)
		if status == 0 {
			return
		}
	}
	s.render(w, r, status, ui.CreditBlocks(s.page(i18n.SalesOrderBlocksTitle, ui.CreditBlocksPath, p, m), l))
}

// creditBlockPage reads a page of the worklist into l and is the page's
// status; 0 when the answer is already written.
func (s *Server) creditBlockPage(w http.ResponseWriter, r *http.Request, p *person, m me, params gen.GetCreditBlockWorklistParams, q url.Values,
	l *ui.CreditBlockList) int {
	res, err := s.API.GetCreditBlockWorklist(r.Context(), params)
	page, ok := res.(*gen.CreditBlockWorklist)
	if !ok {
		prob, show := s.refusal(w, r, p, "getCreditBlockWorklist", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.SalesOrderProblems, i18n.SalesOrderBlocksRefused, prob, m)
		return int(prob.Status)
	}
	today := page.Today
	l.Today, l.TimeZone = &today, page.TimeZone
	limits := m.may(permWriteCredit)
	for _, b := range page.Items {
		row := ui.CreditBlockRow{Path: salesOrderPath(b.SalesOrderID), Number: b.DocumentNumber, Customer: ui.PartyName{Number: b.CustomerNumber, Name: b.CustomerName},
			Date: b.OrderDate, BlockedOn: b.BlockedOn, Gross: optionalMoneyOf(b.GrossAmount), CompanyGross: optionalMoneyOf(b.CompanyGrossAmount), Age: b.AgeDays}
		// The limit that blocked the order is its payer's (V251): the
		// customer's own where the API names no other.
		limitOf := b.CustomerID
		if payer, ok := b.PayerID.Get(); ok {
			limitOf, row.Payer = payer, ui.PartyName{Number: b.PayerNumber.Or(""), Name: cmp.Or(b.PayerName.Or(""), payer.String())}
		}
		if limits {
			row.LimitPath = ui.CustomerCreditLimitPath(limitOf.String())
		}
		l.Rows = append(l.Rows, row)
	}
	if len(page.Items) > 0 && params.CustomerID.Set {
		l.CustomerName = page.Items[0].CustomerName
	}
	q = with(q, ui.FieldCompany, params.LegalEntityID.String())
	l.More = nextList(ui.CreditBlocksFor, q, page.NextPageToken)
	return http.StatusOK
}
