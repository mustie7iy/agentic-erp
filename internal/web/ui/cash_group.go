package ui

import (
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The group's liquidity forecast (ADR-0051 §9, §10, §15; lane scrcash, PO
// 2026-12-22): every company the person may act in, each currency summed
// over them and never converted, and the API's own conversion into the
// group currency, which says the currencies it could not convert. The
// views add nothing up.

// CashGroupPath is the group's forecast.
const CashGroupPath = CashPath + "/group"

// GroupFilters are the group forecast's parameters as the person chose
// them.
type GroupFilters struct {
	Grain, To, Certainty string
	ToError              i18n.Key
	Blocked              bool
}

// GroupPage is the group forecast's page: the filters, and the forecast
// or why there is none.
type GroupPage struct {
	Tabs    CashTabs
	Filters GroupFilters
	CashState
	Forecast *GroupForecast
}

// GroupForecast is the forecast across the companies as the API computed
// it.
type GroupForecast struct {
	ReadDate   time.Time
	Currency   string // the group currency
	Converted  GroupConverted
	Companies  []GroupCompany
	Currencies []ForecastCurrency
}

// GroupConverted is the forecast in the group currency: the opening, each
// period's total and closing, the total and what follows the periods;
// Incomplete are the currencies some company could not convert.
type GroupConverted struct {
	Opening, Total, Beyond Money
	Incomplete             []string
	Periods                []ForecastPeriod
}

// GroupCompany is a company the forecast sums: its own forecast's page,
// the date its figures are read on, the rates its currencies were
// converted at and those it could not convert.
type GroupCompany struct {
	Code, Name     string
	Forecast       string
	ReadDate       time.Time
	TimeZone       string
	Rates          []GroupRate
	Incomplete     []string
	TermExceptions int32
}

// GroupRate is the rate a currency was converted into the group currency
// at, as the API gives it.
type GroupRate struct {
	Currency, RateType, Rate string
	ValidFrom                time.Time
	Stale                    bool
}

// CashGroup is the group's liquidity forecast.
func CashGroup(s Shell, gp GroupPage) templ.Component { return Screen(s, groupPage(gp)) }

// groupFilters are the group forecast's parameters as a GET form.
func groupFilters(f GroupFilters) ds.FilterBar {
	return ds.FilterBar{Action: CashGroupPath, Fields: []ds.Field{
		cashSelect("group-grain", FieldGrain, i18n.CashFilterGrain, i18n.CashGrainCompany, cashGrains, CashGrains, f.Grain),
		reportDate("group-to", FieldTo, i18n.CashFilterTo, i18n.CashFilterToHint, f.To, f.ToError),
		cashSelect("group-certainty", FieldCertainty, i18n.CashFilterCertainty, i18n.CashCertaintyAll, cashCertainties, CashCertainties, f.Certainty),
		{Kind: ds.CheckboxField, ID: "group-blocked", Name: FieldBlocked, Label: ds.M(i18n.CashFilterBlocked), Checked: f.Blocked}}}
}

// groupPage fills the dashboard: the group currency's tiles, chart and
// periods, the companies, then each currency's periods.
func groupPage(gp GroupPage) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.CashGroupTitle), Sub: ds.M(i18n.CashGroupLead), Tabs: cashTabs(gp.Tabs, CashGroupPath)},
		Notice: cashNotice(groupFilters(gp.Filters), gp.CashState)}
	if gp.Forecast == nil {
		return p
	}
	g := *gp.Forecast
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashReadDate), Value: ds.Date(g.ReadDate)},
		{Label: ds.M(i18n.CashGroupCurrency), Value: ds.Code(g.Currency)}}}
	if len(g.Companies) == 0 {
		p.Notice = ds.Group(groupFilters(gp.Filters), ds.Empty{Icon: "building", Title: ds.M(i18n.CashNoCompany), Body: ds.M(i18n.CashNoCompanyBody)})
		return p
	}
	c := g.Converted
	note := ds.Msg{}
	if len(c.Incomplete) > 0 {
		note = ds.M(i18n.CashTileIncomplete, strings.Join(c.Incomplete, ", "))
	}
	p.Tiles = []ds.Stat{cashTile(ds.M(i18n.CashTileOpening), c.Opening, note, 4), cashTile(ds.M(i18n.CashTileNet), c.Total, note, 4),
		cashTile(ds.M(i18n.CashTileBeyond), c.Beyond, note, 4)}
	converted := ForecastCurrency{Currency: g.Currency, Periods: c.Periods}
	p.Cards = []templ.Component{forecastChart(converted, g.ReadDate),
		ds.Card{Title: ds.M(i18n.CashGroupConvertedTitle, g.Currency), Body: groupPeriodsTable(converted, i18n.CashGroupConvertedTitle), Span: 6},
		ds.Card{Title: ds.M(i18n.CashGroupCompaniesTitle), Body: groupCompaniesTable(g.Companies), Span: 6}}
	for _, cur := range g.Currencies {
		p.Cards = append(p.Cards, ds.Card{Title: ds.M(i18n.CashPeriodsTitle, cur.Currency), Body: groupPeriodsTable(cur, i18n.CashPeriodsTitle),
			Foot: groupCurrencyFacts(cur), Span: 6})
	}
	return p
}

// groupPeriodsTable is a currency by period, as the API summed it.
func groupPeriodsTable(c ForecastCurrency, caption i18n.Key) ds.Table {
	t := ds.Table{Caption: ds.M(caption, c.Currency), Density: "compact", Empty: forecastEmpty(i18n.CashPeriodsEmpty),
		Columns: []ds.Column{reportCol(i18n.CashPeriod), reportCol(i18n.CashPeriodEnd), reportNum(i18n.CashNet), reportNum(i18n.CashClosing)}}
	for _, p := range c.Periods {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(p.Start), ds.Date(p.End), money(p.Net), money(p.Closing)}})
	}
	return t
}

// groupCurrencyFacts are what a currency opens at, its total, what follows
// the periods and its blocked items, each as the API summed it.
func groupCurrencyFacts(c ForecastCurrency) templ.Component {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.CashOpening), Value: money(c.Opening)},
		{Label: ds.M(i18n.CashTotal), Value: money(c.Total)},
		{Label: ds.M(i18n.CashTileBeyond), Value: ds.Group(money(c.Beyond), ds.Value(" "), ds.M(i18n.CashFlowCount, c.BeyondCount))},
		{Label: ds.M(i18n.CashBlockedPayables), Value: forecastBlockedAmount(c.BlockedPayables)},
		{Label: ds.M(i18n.CashBlockedReceipts), Value: forecastBlockedAmount(c.BlockedReceipts)}}}
}

// groupCompaniesTable are the companies summed, each linked to its own
// forecast, with the rates it was converted at and what it could not
// convert.
func groupCompaniesTable(companies []GroupCompany) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashGroupCompaniesTitle), Density: "compact",
		Columns: []ds.Column{reportCol(i18n.CashCompany), reportCol(i18n.CashReadDate), reportCol(i18n.CashGroupRates),
			reportCol(i18n.CashGroupIncomplete), reportNum(i18n.CashGroupTerms)}}
	for _, c := range companies {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Group(codeLink(c.Code, c.Forecast), ds.Value(" "), ds.Data(c.Name)),
			ds.Group(ds.Date(c.ReadDate), ds.Value(" "), ds.Code(c.TimeZone)), groupRates(c.Rates), groupIncomplete(c.Incomplete),
			number(c.TermExceptions)}})
	}
	return t
}

// groupRates are a company's rates into the group currency, each said
// out of date where it is.
func groupRates(rates []GroupRate) templ.Component {
	var parts []templ.Component
	for _, r := range rates {
		parts = append(parts, ds.Code(r.Currency), ds.Value(" "), ds.Raw(r.Rate), ds.Value(" "), ds.Code(r.RateType), ds.Value(" "), ds.Date(r.ValidFrom),
			ds.Value(" "))
		if r.Stale {
			parts = append(parts, ds.Tag{Label: ds.M(i18n.CashRateStale), Tone: ds.Warning}, ds.Value(" "))
		}
	}
	if len(parts) == 0 {
		return none
	}
	return ds.Group(parts...)
}

// groupIncomplete are the currencies a company could not convert, as a
// warning, or the dash.
func groupIncomplete(currencies []string) templ.Component {
	if len(currencies) == 0 {
		return none
	}
	return ds.Tag{Label: ds.M(i18n.CashTileIncomplete, strings.Join(currencies, ", ")), Tone: ds.Warning}
}
