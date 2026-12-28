package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The cash actuals (getCashActuals, ADR-0051 §11) and the statement lines
// behind them (listCashActualLines); lane scrcash, PO 2026-12-22. The API
// needs a range: without one in the address the page reads the last
// actualsDays days up to the company's date today (getLegalEntityToday)
// by week, a default the person changes in the filters.

// actualsDays is how many days the actuals show until the address says,
// linePageSize how many statement lines a page lists.
const (
	actualsDays  = 30
	linePageSize = 50
)

// actualsRange is the range and grain the address names, or the default
// one: the last actualsDays days up to the company's date today, by week;
// none when the company's date cannot be told.
func (s *Server) actualsRange(ctx context.Context, m me, company uuid.UUID, q url.Values) (from, to, grain string) {
	from, to, grain = strings.TrimSpace(q.Get(ui.FieldFrom)), strings.TrimSpace(q.Get(ui.FieldTo)), q.Get(ui.FieldGrain)
	if from != "" || to != "" || company == uuid.Nil {
		return from, to, grain
	}
	if day, ok := s.companyDay(ctx, m, company.String()); ok {
		return day.AddDate(0, 0, 1-actualsDays).Format(time.DateOnly), day.Format(time.DateOnly), cmp.Or(grain, "week")
	}
	return "", "", grain
}

// cashActuals is a company's cash actuals over the range the address
// names, or the default one.
func (s *Server) cashActuals(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, _ := s.cashCompany(ctx, m, q, recentCompany(r))
	ap := ui.ActualsPage{Tabs: cashTabs(m, company, ui.CashActualsPath), CashState: st, Filters: ui.ActualsFilters{Companies: options}}
	if !st.NoCompany && !st.Invalid {
		ap.Filters.From, ap.Filters.To, ap.Filters.Grain = s.actualsRange(ctx, m, company, q)
	}
	from, fromErr := dateParam(ap.Filters.From)
	to, toErr := dateParam(ap.Filters.To)
	ap.Filters.FromError, ap.Filters.ToError = fromErr, toErr
	status := cashStatus(st)
	switch f := ap.Filters; {
	case st.NoCompany || st.Invalid:
	case f.FromError != "" || f.ToError != "":
		status = http.StatusUnprocessableEntity
	case !from.Set || !to.Set:
	default:
		lines := url.Values{ui.FieldCompany: {company.String()}, ui.FieldFrom: {f.From}, ui.FieldTo: {f.To}}
		ap.Lines = ui.CashFor(ui.CashActualLinesPath, lines)
		res, err := s.API.GetCashActuals(ctx, gen.GetCashActualsParams{LegalEntityID: company, From: from.Value, To: to.Value, Grain: optional(f.Grain)})
		a, isActuals := res.(*gen.CashActuals)
		if !isActuals {
			prob, show := s.refusal(w, r, p, "getCashActuals", res, err)
			if !show {
				return
			}
			ap.Refusal, status = explainIn(i18n.CashProblems, i18n.CashActualsRefusedTitle, prob, m), int(prob.Status)
		} else {
			ap.Actuals = actualsOf(*a, lines)
		}
	}
	s.render(w, r, status, ui.CashActuals(s.page(i18n.CashActualsTitle, ui.CashPath, p, m), ap))
}

// actualsOf are the actuals as the page shows them, each house bank and
// liquidity item with the address of its lines; lines is the query every
// one of them shares.
func actualsOf(a gen.CashActuals, lines url.Values) *ui.Actuals {
	out := &ui.Actuals{ReadDate: a.ReadDate, TimeZone: a.TimeZone, From: a.From, To: a.To}
	for _, c := range a.Currencies {
		cur := ui.ActualsCurrency{Currency: c.Currency, Inflow: moneyOf(c.Inflow), Outflow: moneyOf(c.Outflow), Total: moneyOf(c.Total), Count: c.Count,
			Unclassified: moneyOf(c.Unclassified.Amount), UnclassifiedCount: c.Unclassified.Count}
		for i, b := range c.Buckets {
			period := ui.ActualsPeriod{Start: b.Start, Inflow: moneyOf(b.Inflow), Outflow: moneyOf(b.Outflow), Total: moneyOf(b.Total), Count: b.Count,
				Unclassified: moneyOf(b.Unclassified.Amount)}
			if i < len(a.Buckets) {
				period.End = a.Buckets[i].End
			}
			cur.Periods = append(cur.Periods, period)
		}
		mine := with(lines, ui.FieldCurrency, c.Currency)
		for _, b := range c.Banks {
			cur.Banks = append(cur.Banks, ui.ActualsBank{Code: b.HouseBankCode, Active: b.Active, Total: moneyOf(b.Total), Count: b.Count,
				Lines: ui.CashFor(ui.CashActualLinesPath, with(mine, ui.FieldHouseBank, b.HouseBankID.String()))})
		}
		for _, it := range c.Items {
			item := ui.ActualsItem{Code: it.LiquidityItem.Or(""), Name: it.Name.Or(""), Level: it.Level, Total: moneyOf(it.Total)}
			if item.Code != "" {
				item.Lines = ui.CashFor(ui.CashActualLinesPath, with(mine, ui.FieldItem, item.Code))
			}
			cur.Items = append(cur.Items, item)
		}
		out.Currencies = append(out.Currencies, cur)
	}
	return out
}

// cashActualLines are the statement lines of one currency behind the
// actuals, a page at a time; without a currency, the company's local
// currency's, and without a range, the actuals' default one.
func (s *Server) cashActualLines(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, local := s.cashCompany(ctx, m, q, recentCompany(r))
	f := ui.ActualLinesFilters{CashLists: s.cashLists(ctx, m), Companies: options, Currency: cmp.Or(strings.TrimSpace(q.Get(ui.FieldCurrency)), local),
		Item: strings.TrimSpace(q.Get(ui.FieldItem)), HouseBank: q.Get(ui.FieldHouseBank), Unclassified: q.Get(ui.FieldUnclassified) == "true"}
	lp := ui.ActualLinesPage{CashState: st, Actuals: ui.CashActualsPath}
	if !st.NoCompany && !st.Invalid {
		f.From, f.To, _ = s.actualsRange(ctx, m, company, q)
		lp.Actuals = ui.CashFor(ui.CashActualsPath, url.Values{ui.FieldCompany: {company.String()}, ui.FieldFrom: {f.From}, ui.FieldTo: {f.To}})
	}
	for k, v := range map[string]string{ui.FieldCurrency: f.Currency, ui.FieldFrom: f.From, ui.FieldTo: f.To} {
		// The next page's link carries what is shown (defaultCompanyIn).
		q.Set(k, v)
	}
	params, valid := lineParams(&f, company, q.Get("page"))
	lp.Filters = f
	lp.Invalid = lp.Invalid || !valid
	status := cashStatus(lp.CashState)
	switch {
	case st.NoCompany || lp.Invalid:
	case f.CurrencyError != "" || f.FromError != "" || f.ToError != "":
		status = http.StatusUnprocessableEntity
	case f.Currency == "" || f.From == "" || f.To == "":
	default:
		res, err := s.API.ListCashActualLines(ctx, params)
		page, isPage := res.(*gen.CashActualLinePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listCashActualLines", res, err)
			if !show {
				return
			}
			lp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashActualLinesRefusedTitle, prob, m), int(prob.Status)
		} else {
			lp.Lines = lineListOf(*page, q, m)
		}
	}
	s.render(w, r, status, ui.CashActualLines(s.page(i18n.CashActualLinesTitle, ui.CashPath, p, m), lp))
}

// lineParams are the API's parameters of the lines the filters ask for; a
// currency that is no code and a date that is none are the filters'
// errors, and a house bank that is no id makes the address not valid.
func lineParams(f *ui.ActualLinesFilters, company uuid.UUID, page string) (gen.ListCashActualLinesParams, bool) {
	params := gen.ListCashActualLinesParams{LegalEntityID: company, Currency: f.Currency, LiquidityItem: optional(f.Item),
		Unclassified: flagged(f.Unclassified), PageSize: gen.NewOptInt32(linePageSize), PageToken: optional(page)}
	if f.Currency != "" && !currencyCode.MatchString(f.Currency) {
		f.CurrencyError = i18n.CashCurrencyInvalid
	}
	var from, to gen.OptDate
	from, f.FromError = dateParam(f.From)
	to, f.ToError = dateParam(f.To)
	params.From, params.To = from.Value, to.Value
	var valid bool
	params.HouseBankID, valid = idParam(f.HouseBank)
	return params, valid
}

// lineListOf is a page of statement lines as the page shows it, with the
// API's total and count of every page's; q is the address's query, which
// the next page's keeps. A statement is linked for a person who may read
// statements (the API shows it to no one else).
func lineListOf(page gen.CashActualLinePage, q url.Values, m me) *ui.ActualLineList {
	out := &ui.ActualLineList{Total: moneyOf(page.Total), Count: page.Count}
	for _, l := range page.Items {
		row := ui.ActualLineRow{Date: l.ValueDate, Bank: l.HouseBankCode, Status: labelOf(ui.CashLineStatuses, l.Status),
			Match: labelOf(ui.CashActualMatches, string(l.Match)), Unclassified: l.Unclassified, Amount: moneyOf(l.Amount), Share: moneyOf(l.Share)}
		if st, ok := l.Statement.Get(); ok {
			row.Reference = st.StatementRef + " / " + strconv.Itoa(int(st.LineNo))
			if m.may(permReadStatements) {
				row.Statement = statementPath(st.StatementID)
			}
		}
		for _, sh := range l.Shares {
			row.Shares = append(row.Shares, ui.ActualShare{Item: sh.LiquidityItem.Or(""), Amount: moneyOf(sh.Amount)})
		}
		for _, sup := range l.Suppliers {
			row.Suppliers = append(row.Suppliers, strings.TrimSpace(sup.Number+" "+sup.Name))
		}
		out.Rows = append(out.Rows, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		out.More = ui.CashFor(ui.CashActualLinesPath, with(q, "page", next))
	}
	return out
}
