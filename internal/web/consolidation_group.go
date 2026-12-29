package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The group chart of accounts (listGroupAccounts, ADR-0059 §3) and the
// consolidated asset history sheet (getConsolidatedAssetHistorySheet,
// ADR-0057 §9 As built, ADR-0059 §7) (lane scrclose, PO 2026-12-22): two
// reads of the consolidation, reached from its runs' list. The chart is
// in number order as the API gives it; the sheet opens on the only group
// when there is one and on the current year until another is typed.
// Every figure and rate is the API's.

// The values of the chart's types the catalog names.
var groupAccountTypes = map[string]i18n.Key{"asset": i18n.GroupAccountTypeAsset, "liability": i18n.GroupAccountTypeLiability,
	"equity": i18n.GroupAccountTypeEquity, "revenue": i18n.GroupAccountTypeRevenue, "expense": i18n.GroupAccountTypeExpense}

// groupAccounts is the group chart, filtered by the type and role the
// query names.
func (s *Server) groupAccounts(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.GroupAccountList{Type: q.Get(ui.FieldAccountType), Role: q.Get(ui.FieldAccountRole)}
	params := gen.ListGroupAccountsParams{PageSize: gen.NewOptInt32(consolidationPageSize)}
	setString(&params.Type, l.Type)
	setString(&params.Role, l.Role)
	setString(&params.PageToken, q.Get("page"))
	status := http.StatusOK
	if !enumValue(l.Type) || !enumValue(l.Role) {
		l.Invalid, status = true, http.StatusBadRequest
		s.render(w, r, status, ui.GroupAccounts(s.page(i18n.GroupAccountsTitle, ui.ConsolidationPath, p, m), l))
		return
	}
	res, err := s.API.ListGroupAccounts(r.Context(), params)
	page, isPage := res.(*gen.GroupAccountPage)
	if !isPage {
		prob, show := s.refusal(w, r, p, "listGroupAccounts", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.ConsolProblems, i18n.GroupAccountsRefused, prob, m), int(prob.Status)
	} else {
		for _, a := range page.Items {
			row := ui.GroupAccountRow{Number: a.Number, Name: a.Name, Type: labelOf(groupAccountTypes, a.Type), Mapped: a.MappedAccounts}
			if role, ok := a.Role.Get(); ok {
				row.Role = labelOf(accountRoles, role)
			}
			if e, ok := a.Elimination.Get(); ok {
				row.Elimination = codeName(e.Code, e.Name)
			}
			l.Rows = append(l.Rows, row)
		}
		if next := page.NextPageToken.Or(""); next != "" {
			l.More = ui.GroupAccountsFor(with(q, "page", next))
		}
	}
	s.render(w, r, status, ui.GroupAccounts(s.page(i18n.GroupAccountsTitle, ui.ConsolidationPath, p, m), l))
}

// consolAssetSheet is a group's consolidated asset history sheet of a
// fiscal year: the only group and the current year until others are
// chosen.
func (s *Server) consolAssetSheet(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	group := q.Get(ui.FieldGroup)
	groups := s.groupOptions(r, group)
	if group == "" && len(groups) == 1 {
		group, groups[0].Selected = groups[0].Value, true
	}
	v := ui.ConsolSheetPage{Filters: ui.ConsolSheetFilters{Groups: groups, Year: strings.TrimSpace(q.Get(ui.FieldYear)),
		Years: s.groupYears(r.Context(), m, group, groups)}}
	if v.Filters.Year == "" {
		v.Filters.Year = strconv.Itoa(s.now().Year())
	}
	year, yearErr := neededNumber(v.Filters.Year, 1900, 2999, i18n.ConsolYearInvalid, i18n.ConsolYearInvalid)
	v.Filters.YearError = yearErr
	status := http.StatusOK
	switch {
	case yearErr != "":
		status = http.StatusUnprocessableEntity
	case group == "":
	default:
		res, err := s.API.GetConsolidatedAssetHistorySheet(r.Context(), gen.GetConsolidatedAssetHistorySheetParams{Code: group, FiscalYear: year})
		sheet, isSheet := res.(*gen.ConsolidatedAssetHistorySheet)
		if !isSheet {
			prob, show := s.refusal(w, r, p, "getConsolidatedAssetHistorySheet", res, err)
			if !show {
				return
			}
			v.Refusal, status = explainIn(i18n.ConsolProblems, i18n.ConsolSheetRefused, prob, m), int(prob.Status)
			break
		}
		v.Sheet = consolSheetOf(*sheet)
	}
	s.render(w, r, status, ui.ConsolAssetSheet(s.page(i18n.ConsolSheetTitle, ui.ConsolidationPath, p, m), v))
}

// consolSheetOf is the sheet as its page shows it.
func consolSheetOf(sh gen.ConsolidatedAssetHistorySheet) *ui.ConsolSheet {
	out := &ui.ConsolSheet{Group: codeName(sh.GroupCode, sh.GroupName), Year: sh.FiscalYear, From: sh.StartDate, To: sh.EndDate, Currency: sh.Currency,
		RateType: sh.RateType, Totals: consolSheetValues(sh.Totals)}
	for _, row := range sh.Items {
		v := consolSheetValues(gen.ConsolidatedAssetHistorySheetValues{OpeningCost: row.OpeningCost, Acquisitions: row.Acquisitions,
			Retirements: row.Retirements, Transfers: row.Transfers, ExchangeDifferences: row.ExchangeDifferences, ClosingCost: row.ClosingCost,
			OpeningAccumulated: row.OpeningAccumulated, Depreciation: row.Depreciation, ImpairmentLosses: row.ImpairmentLosses,
			ImpairmentReversals: row.ImpairmentReversals, RetirementsAccumulated: row.RetirementsAccumulated,
			TransfersAccumulated: row.TransfersAccumulated, ExchangeDifferencesAccumulated: row.ExchangeDifferencesAccumulated,
			ClosingAccumulated: row.ClosingAccumulated, OpeningNetBookValue: row.OpeningNetBookValue, ClosingNetBookValue: row.ClosingNetBookValue})
		out.Rows = append(out.Rows, ui.ConsolSheetRow{Code: row.ClassCode, Name: row.ClassName.Or(""), Values: v})
	}
	for _, c := range sh.Companies {
		out.Companies = append(out.Companies, ui.ConsolSheetCompany{Company: codeName(c.CompanyCode, c.CompanyName), Role: labelOf(consolRoles, c.Role),
			Currency: c.LocalCurrency, OpeningRate: c.OpeningRate.Or(""), ClosingRate: c.ClosingRate, Closing: moneyOf(c.Totals.ClosingCost),
			Accumulated: moneyOf(c.Totals.ClosingAccumulated), NetBookValue: moneyOf(c.Totals.ClosingNetBookValue)})
	}
	return out
}

// consolSheetValues are a row's, a company's or the totals' amounts in
// the order of the sheet's columns.
func consolSheetValues(x gen.ConsolidatedAssetHistorySheetValues) ui.ConsolSheetValues {
	return ui.ConsolSheetValues{
		Cost: []ui.Money{moneyOf(x.OpeningCost), moneyOf(x.Acquisitions), moneyOf(x.Retirements), moneyOf(x.Transfers), moneyOf(x.ExchangeDifferences),
			moneyOf(x.ClosingCost)},
		Accumulated: []ui.Money{moneyOf(x.OpeningAccumulated), moneyOf(x.Depreciation), moneyOf(x.ImpairmentLosses), moneyOf(x.ImpairmentReversals),
			moneyOf(x.RetirementsAccumulated), moneyOf(x.TransfersAccumulated), moneyOf(x.ExchangeDifferencesAccumulated), moneyOf(x.ClosingAccumulated),
			moneyOf(x.OpeningNetBookValue), moneyOf(x.ClosingNetBookValue)},
	}
}

// groupRoutes routes the group's reads (consolidationRoutes).
func (s *Server) groupRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.GroupAccountsPath, s.signedIn(s.groupAccounts))
	route("GET "+ui.ConsolAssetSheetPath, s.signedIn(s.consolAssetSheet))
}

// groupScreens are the operations of the group's reads
// (consolidationScreens).
func groupScreens(screens map[string][]Operation) {
	screens["GET "+ui.GroupAccountsPath] = []Operation{opMe, {ID: "listGroupAccounts", HiddenBy: permReadConsolidation}}
	screens["GET "+ui.ConsolAssetSheetPath] = []Operation{opMe, {ID: "listConsolidationGroups", HiddenBy: permReadConsolidation},
		{ID: "getConsolidatedAssetHistorySheet", HiddenBy: permReadConsolidation}, opPickList}
}

// enumValue is whether a filter's value is none or one as the contract
// writes an open enumeration's.
func enumValue(v string) bool { return v == "" || variancePattern.MatchString(v) }
