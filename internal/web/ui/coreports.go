package ui

import (
	"maps"
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Management reporting (batch 121, lane coreports; ADR-0050, ADR-0075,
// ADR-0085): plan/actual, plan comparison, center balances, the margin
// and the profitability reports, the lane's views, each a Go function
// that fills a ds page template inside Screen (README.md). The texts are
// the i18n keys that begin with CoReport. Every figure is the API's, as
// it wrote it: the workspace adds no amount up, computes no variance or
// percentage and never puts two currencies into one figure.

// The reports' pages, at the top level.
const (
	PlanActualPath     = "/plan-actual"
	PlanComparisonPath = "/plan-comparison"
	CenterBalancesPath = "/center-balances"
	MarginReportPath   = "/margin-report"
	ProfitabilityPath  = "/profitability"
)

// The reports' views by profit center, and the plan comparison on the
// accounts planned without a center: each the API's own operation, so
// each its own page with its own reads (the paths above are by cost
// center). A report's tabs lead from one view to the other.
const (
	PlanActualProfitPath       = PlanActualPath + "/profit-centers"
	PlanComparisonProfitPath   = PlanComparisonPath + "/profit-centers"
	PlanComparisonAccountsPath = PlanComparisonPath + "/accounts"
	CenterBalancesProfitPath   = CenterBalancesPath + "/profit-centers"
)

// Controlling's query fields besides FieldCompany, FieldYear, FieldLedger,
// FieldCostCenter and FieldProfitCenter: a range of periods, a plan
// version (plan category) and a hierarchy's node. Declared here once for
// every Controlling lane.
const (
	FieldPeriodFrom    = "period_from"
	FieldPeriodTo      = "period_to"
	FieldPlanVersion   = "plan_category_id"
	FieldHierarchyNode = "hierarchy_node_id"
)

// The lane's own query fields: the version a plan is compared with, an
// account by its number and a customer by its number (or id).
const (
	FieldCoReportCompare  = "compare_plan_category_id"
	FieldCoReportAccount  = "account"
	FieldCoReportCustomer = "customer"
)

// What a report's rows are by: cost centers, profit centers, or accounts
// planned without a center.
const (
	CoReportCost    = "cost"
	CoReportProfit  = "profit"
	CoReportAccount = "account"
)

// CoReportFor is a report's address with the query, "" values left out.
func CoReportFor(base string, q url.Values) string { return listPath(base, maps.Clone(q)) }

// CoReportFilters are a report's filters as the address holds them: the
// companies to choose from, the fiscal year and periods, and those of the
// page's further filters it offers. Keep is the query a report's tabs
// carry to its other views: the company, the year, the periods and the
// versions.
type CoReportFilters struct {
	Action        string
	Companies     []Option // nil: the companies could not be listed
	Year          string
	From, To      string
	YearError     i18n.Key
	FromError     i18n.Key
	ToError       i18n.Key
	Versions      []Option // nil: no version on this page
	Compares      []Option // nil: no version compared on this page
	Kind          string   // CoReportCost or CoReportProfit: the centers offered
	Centers       []Option // nil: no center offered
	Nodes         []Option // nil: no hierarchy's node offered
	Node          string   // the node the address names
	OtherNode     bool     // that node is none of the hierarchies' tops offered
	Accounts      bool     // an account is offered, by its number
	Account       string
	AccountError  i18n.Key
	Customers     bool // a customer is offered, by its number
	Customer      string
	CustomerError i18n.Key
	ItemKeys      bool // an item key is offered
	ItemKey       string
	Picks         CoReportPicks
	Keep          url.Values
}

// CoReportFieldError reports whether one of the filters is wrong: the
// report is not asked for, and the page answers 422.
func CoReportFieldError(f CoReportFilters) bool {
	return f.YearError != "" || f.FromError != "" || f.ToError != "" || f.AccountError != "" || f.CustomerError != ""
}

// CoReportState is why a report shows no figures: the address names a
// filter that is none, the person sees no company, there is no plan
// version or no second one to compare with, or the API refused.
type CoReportState struct {
	Invalid, NoCompany, NoVersion, NoCompare bool
	Refusal                                  *Refusal
}

// coReportView is one view of a report: its tab's label and address.
type coReportView struct {
	kind, path string
	label      i18n.Key
}

// The views of each report with more than one, in the order of their tabs.
var (
	planActualViews = []coReportView{{CoReportCost, PlanActualPath, i18n.CoReportByCost}, {CoReportProfit, PlanActualProfitPath, i18n.CoReportByProfit}}
	comparisonViews = []coReportView{{CoReportCost, PlanComparisonPath, i18n.CoReportByCost},
		{CoReportProfit, PlanComparisonProfitPath, i18n.CoReportByProfit}, {CoReportAccount, PlanComparisonAccountsPath, i18n.CoReportByAccount}}
	balanceViews = []coReportView{{CoReportCost, CenterBalancesPath, i18n.CoReportByCost}, {CoReportProfit, CenterBalancesProfitPath, i18n.CoReportByProfit}}
)

// coReportHeader is a report's header: its title, what it shows, and the
// tabs to its other views keeping the company, year, periods and versions.
func coReportHeader(title, lead i18n.Key, views []coReportView, kind string, keep url.Values) ds.PageHeader {
	h := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead)}
	if len(views) == 0 {
		return h
	}
	h.Tabs.Label = ds.M(i18n.CoReportViews)
	for _, v := range views {
		h.Tabs.Items = append(h.Tabs.Items, ds.Tab{Label: ds.M(v.label), Href: CoReportFor(v.path, keep), Current: v.kind == kind})
	}
	return h
}

// coReportNotice says why a report shows no figures, nil when it does.
func coReportNotice(st CoReportState) templ.Component {
	switch {
	case st.Invalid:
		return reportInvalid()
	case st.NoCompany:
		return ds.Message{Title: ds.M(i18n.CoReportNoCompany), Body: ds.M(i18n.CoReportNoCompanyBody)}
	case st.NoVersion:
		return ds.Message{Title: ds.M(i18n.CoReportNoVersion), Body: ds.M(i18n.CoReportNoVersionBody),
			Items: []ds.Link{{Label: ds.M(i18n.CoReportToVersions), Href: PlanCategoriesPath}}}
	case st.NoCompare:
		return ds.Message{Title: ds.M(i18n.CoReportNoCompare), Body: ds.M(i18n.CoReportNoCompareBody)}
	case st.Refusal != nil:
		return RefusalMessage(*st.Refusal)
	}
	return nil
}

// coReportFilterBar is a report's filters: the company, the fiscal year and
// the periods, then those of the page's further filters it offers.
func coReportFilterBar(f CoReportFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: f.Action, Clear: f.Action}
	// The lists are the company's: asked with the bar's choice of it, or,
	// where the companies could not be listed, with the report's own.
	company, of := "", f.Picks.Company
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, reportSelect("co-company", FieldCompany, i18n.FilterCompany, f.Companies, ""))
		company, of = "#co-company", ""
	}
	bar.Fields = append(bar.Fields,
		filtered(reportField("co-year", FieldYear, i18n.CoReportYear, "", f.Year, f.YearError), f.Picks.Period.Years.Choose(f.Year, false, company)),
		f.Picks.Period.periodFilter(reportField("co-from", FieldPeriodFrom, i18n.CoReportPeriodFrom, i18n.CoReportPeriodHint, f.From, f.FromError), f.From),
		f.Picks.Period.periodFilter(reportField("co-to", FieldPeriodTo, i18n.CoReportPeriodTo, "", f.To, f.ToError), f.To))
	if f.Versions != nil {
		bar.Fields = append(bar.Fields, reportSelect("co-version", FieldPlanVersion, i18n.CoReportVersion, f.Versions, ""))
	}
	if f.Compares != nil {
		bar.Fields = append(bar.Fields, reportSelect("co-compare", FieldCoReportCompare, i18n.CoReportCompare, f.Compares, ""))
	}
	bar.Fields = append(bar.Fields, coReportCenterFields(f)...)
	if f.Accounts {
		bar.Fields = append(bar.Fields, barSearch(reportField("co-account", FieldCoReportAccount, i18n.CoReportAccount, i18n.CoReportAccountHint,
			f.Account, f.AccountError), f.Picks.Accounts, company, of))
	}
	if f.Customers {
		bar.Fields = append(bar.Fields, barSearch(reportField("co-customer", FieldCoReportCustomer, i18n.CoReportCustomer, i18n.CoReportCustomerHint,
			f.Customer, f.CustomerError), f.Picks.Customers, company, of))
	}
	if f.ItemKeys {
		bar.Fields = append(bar.Fields, barSearch(reportField("co-itemkey", FieldCoReportItemKey, i18n.CoReportItemKey, i18n.CoReportSegItemKeyHint,
			f.ItemKey, ""), f.Picks.ItemKeys, company, of))
	}
	return bar
}

// coReportCenterFields are the center and the hierarchy's node to narrow
// a report to, each after the choice of every one; a node the address
// names that is no hierarchy's top is offered as the one of the link.
func coReportCenterFields(f CoReportFilters) []ds.Field {
	var out []ds.Field
	if f.Centers != nil {
		name, label, every := FieldCostCenter, i18n.CoReportCostCenter, i18n.CoReportEveryCostCenter
		if f.Kind == CoReportProfit {
			name, label, every = FieldProfitCenter, i18n.CoReportProfitCenter, i18n.CoReportEveryProfitCenter
		}
		out = append(out, coReportSelect("co-center", name, label, every, f.Centers))
	}
	if f.Nodes != nil {
		node := coReportSelect("co-node", FieldHierarchyNode, i18n.CoReportNode, i18n.CoReportEveryNode, f.Nodes)
		if f.OtherNode {
			node.Options = append(node.Options, ds.Option{Value: f.Node, Label: ds.M(i18n.CoReportOtherNode), Selected: true})
		}
		out = append(out, node)
	}
	return out
}

// coReportSelect is a filter chosen from a list, after the choice of every
// one.
func coReportSelect(id, name string, label, every i18n.Key, choices []Option) ds.Field {
	f := reportSelect(id, name, label, choices, "")
	f.Options = append([]ds.Option{{Value: "", Label: ds.M(every)}}, f.Options...)
	return f
}

// coReportFacts are what a report's figures are of: the company and the
// fiscal year chosen, the periods (every one until chosen) and the
// versions, each as the filters name them.
func coReportFacts(f CoReportFilters) ds.Facts {
	facts := ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: ds.Data(ChosenText(f.Companies))},
		{Label: ds.M(i18n.CoReportYear), Value: ds.Raw(f.Year)}, {Label: ds.M(i18n.CoReportPeriods), Value: coReportPeriods(f.From, f.To)}}}
	if f.Versions != nil {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.CoReportVersion), Value: ds.Data(ChosenText(f.Versions))})
	}
	if f.Compares != nil {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.CoReportCompare), Value: ds.Data(ChosenText(f.Compares))})
	}
	return facts
}

// coReportPeriods are the periods a report is of, as the filters ask:
// every one, from one, up to one, or a range.
func coReportPeriods(from, to string) ds.Msg {
	switch {
	case from == "" && to == "":
		return ds.M(i18n.CoReportEveryPeriod)
	case to == "":
		return ds.M(i18n.CoReportPeriodsFrom, from)
	case from == "":
		return ds.M(i18n.CoReportPeriodsTo, to)
	}
	return ds.M(i18n.CoReportPeriodRange, from, to)
}

// ChosenText is the text of the option chosen, "" for none.
func ChosenText(in []Option) string {
	for _, o := range in {
		if o.Selected {
			return o.Text
		}
	}
	return ""
}

// coReportCenter is a center by its code, linked to its page when the
// person may open it, and its name.
func coReportCenter(code, path, name string) []templ.Component {
	return []templ.Component{codeLink(code, path), ds.Data(name)}
}

// coReportPercent is a percentage as the API gave it, none when it gave
// none (a plan of zero).
func coReportPercent(p string) templ.Component {
	if p == "" {
		return none
	}
	return ds.Number(p)
}
