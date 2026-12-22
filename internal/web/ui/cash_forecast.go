package ui

import (
	"cmp"
	"context"
	"io"
	"math"
	"slices"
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
		p.Cards = append(p.Cards, forecastChart(c, f.ReadDate), forecastSankey(c),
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

// sankeyItems is the most top liquidity items a currency's Sankey draws
// one by one, the largest by their whole units without their sign; the
// rest are drawn as one node of what comes in and one of what goes out,
// each item still in the items table with its exact amount (a Sankey of
// every item went over a page's 100 KB with three currencies).
const sankeyItems = 6

// forecastSankey is where a currency's cash comes from and goes in the
// periods (the PO's cash flow view, 11 Dec 2026): from the opening
// balance and the top liquidity items that bring cash in, through the
// periods' flows, to the items that take it out and the balance at the
// last period's end; a negative opening balance stands with what goes
// out and a negative closing balance with what comes in, so that both
// sides hold the same. The top items (level 0) are the ones that add up
// to the currency's total (the API's contract), so none is counted
// twice. Each node and flow stands at its amount's whole units, its
// exact amount in its tooltip and the table. The periods' node and the
// other items' are sized by the whole units they join, which is no
// figure of the API's: they say their names alone, never a value.
func forecastSankey(c ForecastCurrency) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		if len(c.Periods) == 0 {
			return nil
		}
		s := ds.Sankey{Title: ds.M(i18n.CashSankeyTitle, c.Currency), Sub: ds.M(i18n.CashSankeySub), Source: ds.M(i18n.CashSankeyFrom),
			Target: ds.M(i18n.CashSankeyTo), Series: ds.M(i18n.CashAmount), Span: 12,
			Nodes: []ds.SankeyNode{{Label: ds.M(i18n.CashSankeyPeriods).String(ctx), Column: 1, Tone: ds.ChartTotal, Unvalued: true}}}
		s = sankeyFlow(s, ds.M(i18n.CashOpening).String(ctx), ds.M(i18n.CashSankeyOverdraft).String(ctx), wholeUnits(c.Opening.Amount), c.Opening,
			ds.ChartTotal, ds.ChartNegative)
		drawn, rest := sankeyTop(c.Items)
		for _, it := range drawn {
			name := ds.M(i18n.CashUnclassified).String(ctx)
			if it.Code != "" {
				name = it.Code + " " + it.Name
			}
			s = sankeyFlow(s, name, name, wholeUnits(it.Total.Amount), it.Total, ds.ChartPositive, ds.ChartNegative)
		}
		s = sankeyOthers(ctx, s, rest)
		closing := c.Periods[len(c.Periods)-1].Closing
		s = sankeyFlow(s, ds.M(i18n.CashSankeyShortfall).String(ctx), ds.M(i18n.CashClosing).String(ctx), -wholeUnits(closing.Amount), closing,
			ds.ChartNegative, ds.ChartTotal)
		return s.Render(ctx, w)
	})
}

// sankeyTop splits the top items (level 0) into the sankeyItems largest
// by their whole units without their sign, in the API's order, and the
// rest.
func sankeyTop(items []ForecastItem) (drawn, rest []ForecastItem) {
	var top []ForecastItem
	for _, it := range items {
		if it.Level == 0 {
			top = append(top, it)
		}
	}
	if len(top) <= sankeyItems {
		return top, nil
	}
	size := func(it ForecastItem) int64 {
		v := wholeUnits(it.Total.Amount)
		if v < 0 {
			return -max(v, -math.MaxInt64)
		}
		return v
	}
	order := make([]int, len(top))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(size(top[b]), size(top[a])) })
	keep := make([]bool, len(top))
	for _, i := range order[:sankeyItems] {
		keep[i] = true
	}
	for i, it := range top {
		if keep[i] {
			drawn = append(drawn, it)
		} else {
			rest = append(rest, it)
		}
	}
	return drawn, rest
}

// sankeyOthers adds the items not drawn one by one as a node of what
// comes in and one of what goes out, each sized by its items' whole
// units (the drawing's only: ds.Sankey adds them without overflow) and
// saying its names alone; an item at zero is in neither.
func sankeyOthers(ctx context.Context, s ds.Sankey, rest []ForecastItem) ds.Sankey {
	var in, out []int64
	for _, it := range rest {
		switch v := wholeUnits(it.Total.Amount); {
		case v > 0:
			in = append(in, v)
		case v < 0:
			out = append(out, -max(v, -math.MaxInt64))
		}
	}
	note := ds.M(i18n.CashSankeyOthersNote)
	if len(in) > 0 {
		s.Links = append(s.Links, ds.SankeyLink{From: len(s.Nodes), To: 0, Value: ds.Sum(in...), Note: note})
		s.Nodes = append(s.Nodes, ds.SankeyNode{Label: ds.M(i18n.CashSankeyOthersIn, len(in)).String(ctx), Tone: ds.ChartPositive, Unvalued: true})
	}
	if len(out) > 0 {
		s.Links = append(s.Links, ds.SankeyLink{From: 0, To: len(s.Nodes), Value: ds.Sum(out...), Note: note})
		s.Nodes = append(s.Nodes, ds.SankeyNode{Label: ds.M(i18n.CashSankeyOthersOut, len(out)).String(ctx), Column: 2, Tone: ds.ChartNegative,
			Unvalued: true})
	}
	return s
}

// sankeyFlow adds a flow of v whole units to the Sankey, the exact amount
// m in its tooltip and table: above zero, from a node named in into the
// periods; below zero, from the periods into a node named out, as large
// as v without its sign; at zero, nothing. The closing balance comes in
// as minus its whole units, so that one below zero flows in as the
// shortfall.
func sankeyFlow(s ds.Sankey, in, out string, v int64, m Money, inTone, outTone string) ds.Sankey {
	node, link := ds.SankeyNode{Label: in, Tone: inTone, Exact: money(m)}, ds.SankeyLink{From: len(s.Nodes), Exact: money(m)}
	switch {
	case v > 0:
		link.Value = v
	case v < 0:
		node.Label, node.Column, node.Tone, link.From, link.To, link.Value = out, 2, outTone, 0, len(s.Nodes), -v
	default:
		return s
	}
	s.Nodes, s.Links = append(s.Nodes, node), append(s.Links, link)
	return s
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
