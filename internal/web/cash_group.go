package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The group's liquidity forecast (getGroupLiquidityForecast, ADR-0051
// §10; lane scrcash, PO 2026-12-22): the companies the person may act in,
// summed per currency and converted into the group currency by the API.
// Its tabs are the cash screens of the company the person came from.

// cashGroup is the group's forecast in the periods the address names.
func (s *Server) cashGroup(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	company, _ := uuid.Parse(recentCompany(r)) // no company remembered: the tabs name none
	gp := ui.GroupPage{Tabs: cashTabs(m, company, ui.CashGroupPath), Filters: ui.GroupFilters{Grain: q.Get(ui.FieldGrain),
		To: strings.TrimSpace(q.Get(ui.FieldTo)), Certainty: q.Get(ui.FieldCertainty), Blocked: q.Get(ui.FieldBlocked) == "true"}}
	params := gen.GetGroupLiquidityForecastParams{Grain: optional(gp.Filters.Grain), MinCertainty: optional(gp.Filters.Certainty),
		IncludeBlocked: flagged(gp.Filters.Blocked)}
	params.To, gp.Filters.ToError = dateParam(gp.Filters.To)
	status := http.StatusOK
	if gp.Filters.ToError != "" {
		status = http.StatusUnprocessableEntity
	} else {
		res, err := s.API.GetGroupLiquidityForecast(ctx, params)
		g, isForecast := res.(*gen.GroupLiquidityForecast)
		if !isForecast {
			prob, show := s.refusal(w, r, p, "getGroupLiquidityForecast", res, err)
			if !show {
				return
			}
			gp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashGroupRefusedTitle, prob, m), int(prob.Status)
		} else {
			gp.Forecast = groupOf(*g, m)
		}
	}
	s.render(w, r, status, ui.CashGroup(s.page(i18n.CashGroupTitle, ui.CashPath, p, m), gp))
}

// groupOf is the group's forecast as the page shows it: each company
// linked to its own forecast for a person who may read it.
func groupOf(g gen.GroupLiquidityForecast, m me) *ui.GroupForecast {
	ends := make(map[string]time.Time, len(g.Buckets))
	for _, b := range g.Buckets {
		ends[b.Start.Format(time.DateOnly)] = b.End
	}
	c := g.Converted
	out := &ui.GroupForecast{ReadDate: g.ReadDate, Currency: g.GroupCurrency, Converted: ui.GroupConverted{Opening: moneyOf(c.Opening),
		Total: moneyOf(c.Total), Beyond: moneyOf(c.Beyond), Incomplete: c.IncompleteCurrencies}}
	for _, b := range c.Buckets {
		out.Converted.Periods = append(out.Converted.Periods, ui.ForecastPeriod{Start: b.Start, End: ends[b.Start.Format(time.DateOnly)],
			Net: moneyOf(b.Total), Closing: moneyOf(b.Closing)})
	}
	for _, co := range g.Companies {
		gc := ui.GroupCompany{Code: co.CompanyCode, Name: co.Name, ReadDate: co.ReadDate, TimeZone: co.TimeZone, Incomplete: co.IncompleteCurrencies,
			TermExceptions: co.TermExceptions.Count}
		if m.may(permReadCashForecast) {
			gc.Forecast = ui.CashFor(ui.CashForecastPath, url.Values{ui.FieldCompany: {co.LegalEntityID.String()}})
		}
		for _, r := range co.Rates {
			gc.Rates = append(gc.Rates, ui.GroupRate{Currency: r.Currency, RateType: r.RateType, Rate: string(r.Rate), ValidFrom: r.ValidFrom, Stale: r.Stale})
		}
		out.Companies = append(out.Companies, gc)
	}
	for _, cur := range g.Currencies {
		fc := ui.ForecastCurrency{Currency: cur.Currency, Opening: moneyOf(cur.Opening.Amount), Total: moneyOf(cur.Total), Beyond: moneyOf(cur.Beyond.Amount),
			BeyondCount: cur.Beyond.Count, BlockedPayables: ui.ForecastBlocked{Amount: moneyOf(cur.Blocked.Amount), Count: cur.Blocked.Count},
			BlockedReceipts: ui.ForecastBlocked{Amount: moneyOf(cur.BlockedReceipts.Amount), Count: cur.BlockedReceipts.Count}}
		for _, b := range cur.Buckets {
			fc.Periods = append(fc.Periods, ui.ForecastPeriod{Start: b.Start, End: ends[b.Start.Format(time.DateOnly)], Net: moneyOf(b.Total),
				Closing: moneyOf(b.Closing)})
		}
		out.Currencies = append(out.Currencies, fc)
	}
	return out
}
