package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The liquidity forecast (ADR-0051 §9; batch 117, lane cash): per
// currency, never converted, what the forecast opens at, the balance at
// each period's end as a chart and a table, and the liquidity items; a
// period and an item lead to the flows behind them (cash_flows.go).

// ForecastFilters are the forecast's parameters as the person chose
// them.
type ForecastFilters struct {
	Companies []Option
	Grain     string // "": the company's own periods
	To        string
	ToError   i18n.Key
	Certainty string // "": every flow
	Blocked   bool
}

// ForecastPage is the forecast's page: the filters, and the forecast or
// why there is none.
type ForecastPage struct {
	Tabs    CashTabs
	Filters ForecastFilters
	CashState
	Forecast *Forecast
}

// Forecast is a company's liquidity forecast as the API computed it at
// the read. TermExceptions counts the sales orders dated by a fallback.
type Forecast struct {
	ReadDate       time.Time
	TimeZone       string
	Blocked        bool // the blocked items are counted in the totals
	TermExceptions int32
	Currencies     []ForecastCurrency
}

// ForecastCurrency is one currency's forecast.
type ForecastCurrency struct {
	Currency                         string
	Opening                          Money
	Banks                            int32
	Stale, Gap                       bool
	Total, Beyond                    Money
	BeyondCount                      int32
	BlockedPayables, BlockedReceipts ForecastBlocked
	Periods                          []ForecastPeriod
	Items                            []ForecastItem
}

// ForecastBlocked is what blocked items add up to, as the API sums them.
type ForecastBlocked struct {
	Amount Money
	Count  int32
}

// ForecastPeriod is a period of a currency: its days, its net flow and
// the balance at its end; Flows is the address of the flows behind it.
type ForecastPeriod struct {
	Start, End   time.Time // End is zero when the API named no period for the figures
	Grain        Label
	Net, Closing Money
	Flows        string
}

// ForecastItem is a liquidity item's row: its total in the periods and
// after them; Code is "" for what no rule classifies.
type ForecastItem struct {
	Code, Name    string
	Level         int32
	Total, Beyond Money
	Flows         string
}

// CashForecast is a company's liquidity forecast.
func CashForecast(s Shell, fp ForecastPage) templ.Component { return Screen(s, forecastPage(fp)) }

// forecastFilters are the forecast's parameters as a GET form.
func forecastFilters(f ForecastFilters) ds.FilterBar {
	to := reportDate("forecast-to", FieldTo, i18n.CashFilterTo, i18n.CashFilterToHint, f.To, f.ToError)
	return ds.FilterBar{Action: CashForecastPath, Fields: append(cashCompany("forecast-company", f.Companies),
		cashSelect("forecast-grain", FieldGrain, i18n.CashFilterGrain, i18n.CashGrainCompany, cashGrains, CashGrains, f.Grain), to,
		cashSelect("forecast-certainty", FieldCertainty, i18n.CashFilterCertainty, i18n.CashCertaintyAll, cashCertainties, CashCertainties, f.Certainty),
		ds.Field{Kind: ds.CheckboxField, ID: "forecast-blocked", Name: FieldBlocked, Label: ds.M(i18n.CashFilterBlocked), Checked: f.Blocked})}
}

// forecastPage fills the dashboard: three tiles, the chart and two tables
// per currency.
func forecastPage(fp ForecastPage) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.CashForecastTitle), Sub: ds.M(i18n.CashForecastLead),
		Tabs: cashTabs(fp.Tabs, CashForecastPath)}, Notice: cashNotice(forecastFilters(fp.Filters), fp.CashState)}
	if fp.Forecast == nil {
		return p
	}
	f := *fp.Forecast
	p.Header.Facts = cashRead(f.ReadDate, f.TimeZone)
	notices := []templ.Component{forecastFilters(fp.Filters)}
	if f.TermExceptions > 0 {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "forecast-terms", Title: ds.M(i18n.CashTermsTitle),
			Body: ds.M(i18n.CashTerms, f.TermExceptions)})
	}
	if len(f.Currencies) == 0 {
		notices = append(notices, ds.Empty{Title: ds.M(i18n.CashForecastEmpty)})
	}
	p.Notice = ds.Group(notices...)
	for _, c := range f.Currencies {
		p.Tiles = append(p.Tiles, forecastTiles(c)...)
		p.Cards = append(p.Cards, forecastChart(c, f.ReadDate),
			ds.Card{Title: ds.M(i18n.CashPeriodsTitle, c.Currency), Body: forecastPeriodsTable(c), Foot: forecastBlockedFacts(c, f.Blocked), Span: 6},
			ds.Card{Title: ds.M(i18n.CashItemsTitle, c.Currency), Body: forecastItemsTable(c), Span: 6})
	}
	return p
}

// forecastTiles are what a currency opens at (and whether its statements
// can be relied on), its net flows in the periods and what follows them.
func forecastTiles(c ForecastCurrency) []ds.Stat {
	note := ds.M(i18n.CashTileBanks, c.Banks)
	switch {
	case c.Gap:
		note = ds.M(i18n.CashGap)
	case c.Stale:
		note = ds.M(i18n.CashStale)
	}
	return []ds.Stat{cashTile(ds.M(i18n.CashTileOpening), c.Opening, note, 4), cashTile(ds.M(i18n.CashTileNet), c.Total, ds.Msg{}, 4),
		cashTile(ds.M(i18n.CashTileBeyond), c.Beyond, ds.M(i18n.CashFlowCount, c.BeyondCount), 4)}
}

// forecastChart is the balance at each period's end, which may be below
// zero: a bar per period at the balance's whole units, the exact amount
// in its tooltip and its table.
func forecastChart(c ForecastCurrency, from time.Time) ds.SignedChart {
	chart := ds.SignedChart{Title: ds.M(i18n.CashChartTitle, c.Currency), Sub: ds.M(i18n.CashChartSub, from.Format(time.DateOnly)),
		Category: ds.M(i18n.CashPeriod), Series: ds.M(i18n.CashBalance), Span: 12}
	for _, p := range c.Periods {
		chart.Points = append(chart.Points, ds.SignedPoint{Label: p.Start.Format(time.DateOnly), Axis: p.Start.Format("01-02"),
			Value: wholeUnits(p.Closing.Amount), Exact: money(p.Closing)})
	}
	return chart
}

// forecastEmpty is a currency's table with no flow: a currency with an
// opening balance and nothing expected up to the date chosen, said with
// what to change (the crawl's empty lists).
func forecastEmpty(title i18n.Key) ds.Empty {
	return ds.Empty{Icon: "wallet", Title: ds.M(title), Body: ds.M(i18n.CashForecastEmptyBody)}
}

// forecastPeriodsTable is a currency by period; a row leads to its flows.
func forecastPeriodsTable(c ForecastCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashPeriodsTitle, c.Currency), Density: "compact", Empty: forecastEmpty(i18n.CashPeriodsEmpty),
		Columns: []ds.Column{reportCol(i18n.CashPeriod), reportCol(i18n.CashPeriodEnd), reportCol(i18n.CashGrain), reportNum(i18n.CashNet),
			reportNum(i18n.CashClosing)}}
	for _, p := range c.Periods {
		t.Rows = append(t.Rows, ds.Row{Href: p.Flows, Cells: []templ.Component{ds.Date(p.Start), ds.Date(p.End), labelMsg(p.Grain), money(p.Net),
			money(p.Closing)}})
	}
	return t
}

// forecastBlockedFacts are what the blocked items add up to, and whether the
// totals count them.
func forecastBlockedFacts(c ForecastCurrency, counted bool) templ.Component {
	state := ds.Tag{Label: ds.M(i18n.CashNotCounted)}
	if counted {
		state = ds.Tag{Label: ds.M(i18n.CashCounted), Tone: ds.Info}
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.CashBlockedTitle), Value: state},
		{Label: ds.M(i18n.CashBlockedPayables), Value: forecastBlockedAmount(c.BlockedPayables)},
		{Label: ds.M(i18n.CashBlockedReceipts), Value: forecastBlockedAmount(c.BlockedReceipts)}}}
}

// forecastBlockedAmount is a sum of blocked items and how many flows it holds.
func forecastBlockedAmount(b ForecastBlocked) templ.Component {
	return ds.Group(money(b.Amount), ds.Value(" "), ds.M(i18n.CashFlowCount, b.Count))
}

// forecastItemsTable is a currency by liquidity item; a row leads to its flows.
func forecastItemsTable(c ForecastCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashItemsTitle, c.Currency), Density: "compact", Empty: forecastEmpty(i18n.CashItemsEmpty),
		Columns: []ds.Column{reportCol(i18n.CashItem), reportCol(i18n.CashItemName), reportNum(i18n.CashLevel), reportNum(i18n.CashTotal),
			reportNum(i18n.CashTileBeyond)}}
	for _, it := range c.Items {
		var item templ.Component = ds.M(i18n.CashUnclassified)
		if it.Code != "" {
			item = ds.Code(it.Code)
		}
		t.Rows = append(t.Rows, ds.Row{Href: it.Flows, Cells: []templ.Component{item, ds.Data(it.Name), number(it.Level), money(it.Total),
			money(it.Beyond)}})
	}
	return t
}
