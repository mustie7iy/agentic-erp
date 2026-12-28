package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The liquidity forecast (getLiquidityForecast, ADR-0051 §9) and the
// flows behind one of its periods or liquidity items
// (listLiquidityForecastFlows); batch 117, lane cash. Each currency
// stands alone, as the API gives it: no display currency is asked for,
// so nothing is converted. A filter the workspace cannot read as a date
// or a currency code is said beside its field; every other one is the
// API's to judge, and its refusal is shown.

// flowPageSize is how many flows a page shows.
const flowPageSize = 50

// forecastQuery are the parameters the forecast and its flows share, as
// an address holds them.
type forecastQuery struct {
	company   uuid.UUID
	certainty string
	blocked   bool
}

// values are the query as a cash page's address names it, with more.
func (fq forecastQuery) values(more url.Values) url.Values {
	q := url.Values{ui.FieldCompany: {fq.company.String()}, ui.FieldCertainty: {fq.certainty}}
	if fq.blocked {
		q.Set(ui.FieldBlocked, "true")
	}
	for k, v := range more {
		q[k] = v
	}
	return q
}

// optional is a text parameter, unset when empty.
func optional(v string) gen.OptString {
	if v == "" {
		return gen.OptString{}
	}
	return gen.NewOptString(v)
}

// flagged is a parameter that is true when its box is ticked, else unset
// (the API's default, false).
func flagged(on bool) gen.OptBool {
	if !on {
		return gen.OptBool{}
	}
	return gen.NewOptBool(true)
}

// cashForecast is a company's liquidity forecast in its own periods, or
// in one grain up to a day.
func (s *Server) cashForecast(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, _ := s.cashCompany(ctx, m, q, recentCompany(r))
	fq := forecastQuery{company: company, certainty: q.Get(ui.FieldCertainty), blocked: q.Get(ui.FieldBlocked) == "true"}
	fp := ui.ForecastPage{Tabs: cashTabs(m, company, ui.CashForecastPath), CashState: st, Filters: ui.ForecastFilters{Companies: options,
		Grain: q.Get(ui.FieldGrain), To: strings.TrimSpace(q.Get(ui.FieldTo)), Certainty: fq.certainty, Blocked: fq.blocked}}
	params := gen.GetLiquidityForecastParams{LegalEntityID: company, Grain: optional(fp.Filters.Grain), MinCertainty: optional(fq.certainty),
		IncludeBlocked: flagged(fq.blocked)}
	params.To, fp.Filters.ToError = dateParam(fp.Filters.To)
	status := cashStatus(st)
	switch {
	case st.NoCompany || st.Invalid:
	case fp.Filters.ToError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.GetLiquidityForecast(ctx, params)
		f, isForecast := res.(*gen.LiquidityForecast)
		if !isForecast {
			prob, show := s.refusal(w, r, p, "getLiquidityForecast", res, err)
			if !show {
				return
			}
			fp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashForecastRefusedTitle, prob, m), int(prob.Status)
		} else {
			fp.Forecast = forecastOf(*f, fq)
		}
	}
	s.render(w, r, status, ui.CashForecast(s.page(i18n.CashForecastTitle, ui.CashPath, p, m), fp))
}

// forecastOf is the forecast as the page shows it, each period and each
// liquidity item with the address of its flows.
func forecastOf(f gen.LiquidityForecast, fq forecastQuery) *ui.Forecast {
	out := &ui.Forecast{ReadDate: f.ReadDate, TimeZone: f.TimeZone, Blocked: f.IncludeBlocked, TermExceptions: f.TermExceptions.Count}
	buckets := make(map[string]gen.LiquidityForecastBucket, len(f.Buckets))
	last := ""
	for _, b := range f.Buckets {
		buckets[b.Start.Format(time.DateOnly)] = b
		last = b.End.Format(time.DateOnly)
	}
	for _, c := range f.Currencies {
		cur := ui.ForecastCurrency{Currency: c.Currency, Opening: moneyOf(c.Opening.Amount), Banks: c.Opening.Banks, Stale: c.Opening.Stale,
			Gap: c.Opening.Gap, Total: moneyOf(c.Total), Beyond: moneyOf(c.Beyond.Amount), BeyondCount: c.Beyond.Count,
			BlockedPayables: ui.ForecastBlocked{Amount: moneyOf(c.Blocked.Amount), Count: c.Blocked.Count},
			BlockedReceipts: ui.ForecastBlocked{Amount: moneyOf(c.BlockedReceipts.Amount), Count: c.BlockedReceipts.Count}}
		for _, b := range c.Buckets {
			cur.Periods = append(cur.Periods, forecastPeriod(b, buckets, c.Currency, fq))
		}
		for _, it := range c.Items {
			cur.Items = append(cur.Items, forecastItem(it, c.Currency, last, fq))
		}
		out.Currencies = append(out.Currencies, cur)
	}
	return out
}

// forecastPeriod is a currency's period: the API's bucket that starts on
// its day gives its end and its length, and its flows are those of its
// days.
func forecastPeriod(b gen.LiquidityForecastBucketFlows, buckets map[string]gen.LiquidityForecastBucket, currency string, fq forecastQuery) ui.ForecastPeriod {
	start := b.Start.Format(time.DateOnly)
	p := ui.ForecastPeriod{Start: b.Start, Net: moneyOf(b.Total), Closing: moneyOf(b.Closing)}
	more := url.Values{ui.FieldCurrency: {currency}, ui.FieldFrom: {start}}
	if bucket, ok := buckets[start]; ok {
		p.End, p.Grain = bucket.End, labelOf(ui.CashGrains, bucket.Grain)
		more.Set(ui.FieldTo, bucket.End.Format(time.DateOnly))
	}
	p.Flows = ui.CashFor(ui.CashFlowsPath, fq.values(more))
	return p
}

// forecastItem is a liquidity item's row, or the row of what no rule
// classifies; its flows are those up to the last period's end, which its
// total in the periods adds up.
func forecastItem(it gen.LiquidityForecastItem, currency, last string, fq forecastQuery) ui.ForecastItem {
	out := ui.ForecastItem{Code: it.LiquidityItem.Or(""), Name: it.Name.Or(""), Level: it.Level, Total: moneyOf(it.Total), Beyond: moneyOf(it.Beyond)}
	more := url.Values{ui.FieldCurrency: {currency}, ui.FieldTo: {last}, ui.FieldItem: {out.Code}}
	if out.Code == "" {
		more.Set(ui.FieldUnclassified, "true")
	}
	out.Flows = ui.CashFor(ui.CashFlowsPath, fq.values(more))
	return out
}

// cashFlows are the flows of one currency behind a forecast's period or
// liquidity item, a page at a time; without a currency, the company's
// local currency's, else (a company the person may not see) the form that
// names one.
func (s *Server) cashFlows(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	options, company, st, local := s.cashCompany(ctx, m, q, recentCompany(r))
	fq := forecastQuery{company: company, certainty: q.Get(ui.FieldCertainty), blocked: q.Get(ui.FieldBlocked) == "true"}
	fp := ui.ForecastFlowsPage{CashState: st, Forecast: ui.CashForecastPath, Filters: ui.ForecastFlowFilters{CashLists: s.cashLists(ctx, m), Companies: options,
		Currency: cmp.Or(strings.TrimSpace(q.Get(ui.FieldCurrency)), local), From: strings.TrimSpace(q.Get(ui.FieldFrom)), To: strings.TrimSpace(q.Get(ui.FieldTo)),
		Item: strings.TrimSpace(q.Get(ui.FieldItem)), Unclassified: q.Get(ui.FieldUnclassified) == "true", Certainty: fq.certainty, Blocked: fq.blocked}}
	if company != uuid.Nil {
		fp.Forecast = ui.CashFor(ui.CashForecastPath, fq.values(nil))
	}
	if q.Get(ui.FieldCurrency) == "" && local != "" {
		// The next page's link carries the currency shown (defaultCompanyIn).
		q.Set(ui.FieldCurrency, local)
	}
	params := flowParams(&fp.Filters, fq, q.Get("page"))
	status := cashStatus(st)
	switch f := fp.Filters; {
	case st.NoCompany || st.Invalid || f.Currency == "":
	case f.CurrencyError != "" || f.FromError != "" || f.ToError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListLiquidityForecastFlows(ctx, params)
		page, isPage := res.(*gen.LiquidityForecastFlowPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listLiquidityForecastFlows", res, err)
			if !show {
				return
			}
			fp.Refusal, status = explainIn(i18n.CashProblems, i18n.CashFlowsRefusedTitle, prob, m), int(prob.Status)
		} else {
			fp.Flows = flowListOf(*page, q)
		}
	}
	s.render(w, r, status, ui.CashFlows(s.page(i18n.CashFlowsTitle, ui.CashPath, p, m), fp))
}

// flowParams are the API's parameters of the flows the filters ask for;
// a currency that is no code and a date that is none are the filters'
// errors.
func flowParams(f *ui.ForecastFlowFilters, fq forecastQuery, page string) gen.ListLiquidityForecastFlowsParams {
	params := gen.ListLiquidityForecastFlowsParams{LegalEntityID: fq.company, Currency: f.Currency, LiquidityItem: optional(f.Item),
		Unclassified: flagged(f.Unclassified), MinCertainty: optional(fq.certainty), IncludeBlocked: flagged(fq.blocked),
		PageSize: gen.NewOptInt32(flowPageSize), PageToken: optional(page)}
	if f.Currency != "" && !currencyCode.MatchString(f.Currency) {
		f.CurrencyError = i18n.CashCurrencyInvalid
	}
	params.From, f.FromError = dateParam(f.From)
	params.To, f.ToError = dateParam(f.To)
	return params
}

// flowListOf is a page of flows as the page shows it, with the API's
// total and count of every page's; q is the address's query, which the
// next page's keeps.
func flowListOf(page gen.LiquidityForecastFlowPage, q url.Values) *ui.ForecastFlowList {
	out := &ui.ForecastFlowList{ReadDate: page.ReadDate, TimeZone: page.TimeZone, Total: moneyOf(page.Total), Count: page.Count}
	for _, f := range page.Items {
		row := ui.ForecastFlowRow{Date: f.Date, Source: labelOf(ui.CashSources, f.Source), Certainty: labelOf(ui.CashCertainties, f.Certainty),
			Late: f.Late, Counted: f.Counted, Amount: moneyOf(f.Amount), Share: moneyOf(f.Share)}
		for _, partner := range []gen.OptPartnerName{f.Supplier, f.Customer} {
			if n, ok := partner.Get(); ok {
				row.Partner = strings.TrimSpace(n.Number + " " + n.Name)
			}
		}
		for _, d := range f.Documents {
			row.Documents = append(row.Documents, ui.ForecastFlowDocument{Kind: labelOf(ui.CashDocuments, d.Kind), Number: d.Number.Or("")})
		}
		// How many documents the API counted and did not list: a count of
		// documents, not an amount.
		row.Further = max(0, f.DocumentCount-int32(len(f.Documents))) //nolint:gosec // G115: a page's flow lists far fewer documents than 2^31
		out.Rows = append(out.Rows, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		out.More = ui.CashFor(ui.CashFlowsPath, with(q, "page", next))
	}
	return out
}
