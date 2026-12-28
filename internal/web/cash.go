package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Cash: the cash position, the liquidity forecast and its flows (batch 117, lane cash; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory, the cash position and what the
// three pages share; cash_forecast.go holds the forecast and its flows.
// Every figure is the API's, computed at the read (ADR-0051 §8-§9): the
// workspace adds no amounts up, converts none and never puts two
// currencies into one figure.

// The permissions the cash screens' tabs are hidden by: each the
// x-permission of the operation its screen reads.
const (
	permReadCashPosition = "cash.position.read"
	permReadCashForecast = "cash.forecast.read"
)

// cashDays is how many days the position shows until the address says
// (the API's default), maxCashDays the most the API gives.
const (
	cashDays    = 14
	maxCashDays = 31
)

// cashRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) cashRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CashPath, s.signedIn(s.cashPosition))
	route("GET "+ui.CashForecastPath, s.signedIn(s.cashForecast))
	route("GET "+ui.CashFlowsPath, s.signedIn(s.cashFlows))
}

// cashScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The position
// makes four calls, the forecast three, and its flows three and their
// filters' two pick lists.
var cashScreens = map[string][]Operation{
	"GET " + ui.CashPath:         {opMe, opCompanies, {ID: "getCashPosition", HiddenBy: permReadCashPosition}, opHouseBanks},
	"GET " + ui.CashForecastPath: {opMe, opCompanies, {ID: "getLiquidityForecast", HiddenBy: permReadCashForecast}},
	"GET " + ui.CashFlowsPath:    {opMe, opCompanies, {ID: "listLiquidityForecastFlows", HiddenBy: permReadCashForecast}, opPickList},
}

// cashLists are the pick lists of a cash screen's fields (ADR-0087): the
// currencies and the tenant's liquidity items, read for their
// drop-downs under the lookup's permission; a person without it types
// the codes as before.
func (s *Server) cashLists(ctx context.Context, m me) ui.CashLists {
	return ui.CashLists{Currencies: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil),
		Items: s.lookupList(ctx, m, ui.LookupLiquidityItem, uuid.Nil)}
}

// cashCompany is the company a cash page is of: the one its address
// names, else the default (defaultCompany), with the filter's choices
// and its local currency ("" when the person may not see it); the state
// says that there is none to show, or that the address names none.
func (s *Server) cashCompany(ctx context.Context, m me, q url.Values, recent string) ([]ui.Option, uuid.UUID, ui.CashState, string) {
	entities := s.entities(ctx, m)
	options := companyOptions(companyNames(entities), q.Get(ui.FieldCompany))
	asked := defaultCompanyIn(q, recent, options)
	if asked == "" {
		return options, uuid.Nil, ui.CashState{NoCompany: true}, ""
	}
	id, err := uuid.Parse(asked)
	return options, id, ui.CashState{Invalid: err != nil}, entities[id].LocalCurrency
}

// cashTabs are the cash screens' tabs for the company: the current one,
// and the other when the person may read it.
func cashTabs(m me, company uuid.UUID, current string) ui.CashTabs {
	path := func(base, perm string) string {
		if base != current && !m.may(perm) {
			return ""
		}
		q := url.Values{}
		if company != uuid.Nil {
			q.Set(ui.FieldCompany, company.String())
		}
		return ui.CashFor(base, q)
	}
	return ui.CashTabs{Position: path(ui.CashPath, permReadCashPosition), Forecast: path(ui.CashForecastPath, permReadCashForecast),
		Group: path(ui.CashGroupPath, permReadCashForecast), Actuals: path(ui.CashActualsPath, permReadCashForecast),
		Snapshots: path(ui.CashSnapshotsPath, permReadCashForecast), Variance: path(ui.CashVariancePath, permReadCashForecast),
		Memos: path(ui.CashMemosPath, permReadMemos)}
}

// cashStatus is the status of a cash page that shows no figures of the
// API's: 400 for an address that holds no filter of the page's, else 200.
func cashStatus(st ui.CashState) int {
	if st.Invalid {
		return http.StatusBadRequest
	}
	return http.StatusOK
}

// daysParam is how many days the address asks for, the default when it
// names none; false when it is no number of days the API gives.
func daysParam(v string) (int32, bool) {
	if v == "" {
		return cashDays, true
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 || n > maxCashDays {
		return cashDays, false
	}
	return int32(n), true
}

// cashPosition is a company's cash position (getCashPosition): its
// currencies' balances by day and its house bank accounts, whose BIC and
// status the house banks give (listHouseBanks; unread, they are left
// out).
func (s *Server) cashPosition(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, _ := s.cashCompany(ctx, m, q, recentCompany(r))
	days, valid := daysParam(q.Get(ui.FieldDays))
	st.Invalid = st.Invalid || !valid
	cp := ui.CashPage{Tabs: cashTabs(m, company, ui.CashPath), Companies: options, Days: days, CashState: st}
	status := cashStatus(st)
	if !st.NoCompany && !st.Invalid {
		res, err := s.API.GetCashPosition(ctx, gen.GetCashPositionParams{LegalEntityID: company, Days: gen.NewOptInt32(days)})
		pos, isPosition := res.(*gen.CashPosition)
		if !isPosition {
			prob, show := s.refusal(w, r, p, "getCashPosition", res, err)
			if !show {
				return
			}
			cp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashRefusedTitle, prob, m), int(prob.Status)
		} else {
			cp.Position = positionOf(*pos, s.houseBanks(ctx, m, company))
		}
	}
	s.render(w, r, status, ui.Cash(s.page(i18n.CashTitle, ui.CashPath, p, m), cp))
}

// positionOf is the position as the page shows it. The API's converted
// total is shown where it says more than a currency's own tile: with
// several currencies, or one that is not the display currency.
func positionOf(pos gen.CashPosition, banks map[uuid.UUID]gen.HouseBank) *ui.CashPosition {
	out := &ui.CashPosition{ReadDate: pos.ReadDate, TimeZone: pos.TimeZone}
	for _, c := range pos.Currencies {
		cur := ui.CashCurrency{Currency: c.Currency}
		for _, d := range c.Days {
			cur.Days = append(cur.Days, ui.CashDay{Date: d.Date, Opening: moneyOf(d.Opening), Closing: moneyOf(d.Closing),
				Available: moneyOf(d.Available), Flows: cashFlowsOf(d.Flows)})
		}
		out.Currencies = append(out.Currencies, cur)
	}
	conv := pos.Converted
	if several := len(pos.Currencies) > 1 || (len(pos.Currencies) == 1 && pos.Currencies[0].Currency != conv.Currency); several && len(conv.Days) > 0 {
		out.Converted = &ui.CashConverted{Day: conv.Days[0].Date, Closing: moneyOf(conv.Days[0].Closing), Incomplete: conv.IncompleteCurrencies}
	}
	for _, b := range pos.Banks {
		out.Banks = append(out.Banks, cashBankOf(b, banks[b.HouseBankID]))
	}
	return out
}

// cashFlowsOf are a day's or a period's flows, their sources and
// certainties named where the catalog names them.
func cashFlowsOf(flows []gen.CashFlowTotal) []ui.CashFlow {
	out := make([]ui.CashFlow, 0, len(flows))
	for _, f := range flows {
		out = append(out, ui.CashFlow{Source: labelOf(ui.CashSources, f.Source), Certainty: labelOf(ui.CashCertainties, f.Certainty), Late: f.Late,
			Count: f.Count, Amount: moneyOf(f.Amount)})
	}
	return out
}

// cashBankOf is a house bank account's position with what its house bank
// says of it (the zero house bank when it could not be read).
func cashBankOf(b gen.CashPositionBank, bank gen.HouseBank) ui.CashBank {
	out := ui.CashBank{Code: b.HouseBankCode, Account: ui.Masked(b.AccountLast4), Currency: b.Currency, BIC: bank.Bic, Inactive: bank.Status == "inactive",
		StatementDate: b.Opening.StatementDate.Or(time.Time{}), Stale: b.Opening.Stale, Gap: b.Opening.Gap, Opening: moneyOf(b.Opening.Balance)}
	if len(b.Days) > 0 {
		closing, available := moneyOf(b.Days[0].Closing), moneyOf(b.Days[0].Available)
		out.Closing, out.Available = &closing, &available
	}
	if line, ok := b.CreditLine.Get(); ok {
		limit := moneyOf(line)
		out.CreditLine = &limit
	}
	return out
}
