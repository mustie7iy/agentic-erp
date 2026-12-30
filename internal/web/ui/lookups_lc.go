package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the Controlling screens (lookup roll-out, wave 3,
// lane lc: product owner 2026-12-27 and 2026-12-28, ADR-0087): the kinds
// their fields take besides those of lookups.go and lookups_ledger.go,
// each one of the API's kinds and a row of the workspace's sources, and
// the fiscal year and period every run, plan and report of the module
// asks for.
const (
	LookupInternalOrder      = "internal-order"       // a company's internal orders, by code; one not released is chosen no longer
	LookupInternalOrderType  = "internal-order-type"  // the order types a company's configuration holds
	LookupCostCenterCategory = "cost-center-category" // the tenant's cost center categories
)

// PeriodPicks are the lists a fiscal year and a period are chosen from:
// a company's fiscal years, and the numbers of its periods (the
// handler's fiscalYears and fiscalPeriods). A list that holds nothing
// leaves its field typed.
type PeriodPicks struct {
	Years, Periods Lookup
}

// year is a form's field of a fiscal year as a drop-down of the
// company's years that holds value, asked for again when the company's
// field (a selector; "" on a form whose company is fixed) changes.
func (p PeriodPicks) year(f ds.Field, value, company string) ds.Field {
	return picked(f, p.Years.Choose(value, f.Optional, company))
}

// period is a form's field of a period's number as a drop-down.
func (p PeriodPicks) period(f ds.Field, value string) ds.Field {
	return picked(f, p.Periods.Choose(value, f.Optional, ""))
}

// yearFilter and periodFilter are a filter bar's fields of a fiscal year
// and a period, every one the empty choice.
func (p PeriodPicks) yearFilter(f ds.Field, value string) ds.Field {
	return filtered(f, p.Years.Filter(value, i18n.InvoicesStatusAll))
}

func (p PeriodPicks) periodFilter(f ds.Field, value string) ds.Field {
	return filtered(f, p.Periods.Filter(value, i18n.InvoicesStatusAll))
}

// barSearch is a filter bar's field with the search picker of a
// company's list (searchedIn's company). A person who reads the list is
// no longer told how its code is typed; one who does not keeps the field
// as it was (filtered).
func barSearch(f ds.Field, l Lookup, selector, id string) ds.Field {
	if l.searched() {
		f.Help = ds.Msg{}
	}
	return filtered(f, companySearch(l, selector, id))
}

// CostPlanPicks are the pick lists of the plans' forms and filters
// (ADR-0087): the fiscal years and period numbers of the company
// (Company, its id, where no field of the form chooses it), and its cost
// centers, profit centers and accounts, each searched.
type CostPlanPicks struct {
	Company                    string
	Period                     PeriodPicks
	Centers, Profits, Accounts Lookup
}

// searchedIn is a form's field with the search picker of a company's
// list, asked with the company's id where the form has no field that
// chooses it (id), else with the company's field (selector). The field
// no longer names the suggestions it took while it was typed.
func searchedIn(f ds.Field, l Lookup, selector, id string) ds.Field {
	return offered(f, companySearch(l, selector, id))
}

// IntOrderPicks are the pick lists of an internal order's forms
// (ADR-0087): the cost centers, the internal orders and the fiscal
// years of the order's company (Company, its id: an order's forms have
// no field that chooses it), and the order types of the company a new
// order is created in.
type IntOrderPicks struct {
	Company                       string
	Centers, Orders, Types, Years Lookup
}

// soughtIn is searchedIn for a field that names what exists whatever
// its state (the order a budget moves to, which need not be released):
// its search offers the entries the list flags as no longer chosen anew
// too, as a filter's does.
func soughtIn(f ds.Field, l Lookup, id string) ds.Field {
	pick := searchIn(l, id)
	if pick != nil && !pick.Unread {
		pick.Filter = true
	}
	return offered(f, pick)
}

// CoReportPicks are the pick lists of the Controlling reports' filters
// (ADR-0087), the company's (Company, its id): its fiscal years and the
// year's periods, and its accounts and customers, each searched.
type CoReportPicks struct {
	Company             string
	Period              PeriodPicks
	Accounts, Customers Lookup
	ItemKeys            Lookup // the item keys in use, searched (lane lks)
}
