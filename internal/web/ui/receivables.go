package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Receivables: the aging of the customers' open items and a customer's
// account statement (batch 119, lane receivables; ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Receivable; the
// keys that begin with Aging are the open items report's. This file holds
// the paths and what both screens share; receivables_aging.go the aging,
// receivables_statement.go the statement. Every amount is the API's: the
// views add none up, and two currencies never share a figure.

// ReceivablesAgingPath is the aging of the customers' open items,
// ReceivablesStatementPath a customer's account statement, which takes the
// customer in ReceivablesCustomer.
const (
	ReceivablesAgingPath     = "/receivables/aging"
	ReceivablesStatementPath = "/receivables/statement"
	ReceivablesCustomer      = "customer"
)

// ReceivablesStatementFor is the account statement of a customer in a
// company: the customer's page, the invoice's and the collection worklist
// link to it, each with the company it shows ("" leaves the statement's
// default company). The dates are the page's own filters.
func ReceivablesStatementFor(customer, company string) string {
	q := url.Values{ReceivablesCustomer: {customer}}
	if company != "" {
		q.Set(FieldCompany, company)
	}
	return ReceivablesStatementPath + "?" + q.Encode()
}

// The aging's filters besides FieldCompany, FieldKeyDate and
// FieldAgingDays, named as the API's parameters are: which items are aged,
// the date their days count from and what a row is.
const (
	FieldOpenOn     = "open_on"
	FieldAgingBasis = "aging_basis"
	FieldGroupBy    = "group_by"
)

// ReceivablesFor is one of the lane's pages with the query, "" values left
// out: the aging's next page and its download, the statement of a customer
// in a company up to a day (the aging's row), the statement's next page.
func ReceivablesFor(base string, q url.Values) string { return listPath(base, q) }

// ReceivablesAgingFor is the aging with the query (nextList's form).
func ReceivablesAgingFor(q url.Values) string { return listPath(ReceivablesAgingPath, q) }

// ReceivablesStatementWith is the statement with the query (nextList's form).
func ReceivablesStatementWith(q url.Values) string { return listPath(ReceivablesStatementPath, q) }

// receivableState is why a receivables page shows no figures: the person
// sees no company, the address holds a filter that is none, the API
// refused; nil when there are figures, or a filter's own error says why.
func receivableState(noCompany, invalid bool, refusal *Refusal) templ.Component {
	switch {
	case noCompany:
		return ds.Empty{Icon: "building", Title: ds.M(i18n.ReceivableNoCompany), Body: ds.M(i18n.ReceivableNoCompanyBody)}
	case invalid:
		return reportInvalid()
	case refusal != nil:
		return RefusalMessage(*refusal)
	}
	return nil
}

// receivablesHeader is a receivables page's header under Sales' receivables.
func receivablesHeader(title, lead i18n.Key) ds.PageHeader {
	return ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead)}
}

// receivableCompany is the company a figure is of, by code and name.
func receivableCompany(code, name string) templ.Component {
	return ds.Group(ds.Code(code), ds.Value(" "), ds.Data(name))
}
