package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Center balances (listCostCenterBalances, listProfitCenterBalances,
// ADR-0050 §7): the actual period totals per center, account and
// transaction currency, each in that currency and in the company's.

// CoReportBalanceRow is a center's account in a period and a transaction
// currency: its debits and credits in that currency and in the company's,
// as the API gave them; a profit center's segment by its code.
type CoReportBalanceRow struct {
	Period                  int32
	Center, CenterPath      string
	Segment                 string
	Account                 string // its number and name, else its id
	Currency                string
	Debit, Credit           Money
	DebitLocal, CreditLocal Money
}

// CoReportBalancePage is the center balances by cost or profit center: its
// filters, and a page of rows, or why there is none.
type CoReportBalancePage struct {
	Kind    string
	Filters CoReportFilters
	State   CoReportState
	Read    bool
	Rows    []CoReportBalanceRow
	More    string
}

// CoReportBalances are the actual totals of a company's fiscal year by
// center, account, period and transaction currency, profit and loss
// accounts alone.
func CoReportBalances(s Shell, pg CoReportBalancePage) templ.Component {
	p := ds.ListPage{Header: coReportHeader(i18n.CoReportBalancesTitle, i18n.CoReportBalancesLead, balanceViews, pg.Kind, pg.Filters.Keep),
		Filters: coReportFilterBar(pg.Filters)}
	if n := coReportNotice(pg.State); n != nil {
		p.Notice = n
		return Screen(s, p)
	}
	if !pg.Read {
		return Screen(s, p)
	}
	p.Header.Facts = coReportFacts(pg.Filters)
	p.Table = coReportBalanceTable(pg)
	return Screen(s, p)
}

// coReportBalanceTable is a page of the balances, a profit center's
// segment beside it.
func coReportBalanceTable(pg CoReportBalancePage) ds.Table {
	cols := []ds.Column{reportNum(i18n.CoReportPeriod), reportCol(coReportCenterLabel(pg.Kind))}
	profit := pg.Kind == CoReportProfit
	if profit {
		cols = append(cols, reportCol(i18n.CoReportSegment))
	}
	cols = append(cols, reportCol(i18n.CoReportAccount), reportCol(i18n.CoReportCurrency), reportNum(i18n.CoReportDebit), reportNum(i18n.CoReportCredit),
		reportNum(i18n.CoReportDebitLocal), reportNum(i18n.CoReportCreditLocal))
	t := reportTable(i18n.CoReportBalancesTitle, i18n.CoReportBalancesEmpty, pg.More, cols...)
	for _, r := range pg.Rows {
		cells := []templ.Component{number(r.Period), codeLink(r.Center, r.CenterPath)}
		if profit {
			cells = append(cells, code(r.Segment))
		}
		cells = append(cells, ds.Data(r.Account), ds.Code(r.Currency), money(r.Debit), money(r.Credit), money(r.DebitLocal), money(r.CreditLocal))
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}
