package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The cash actuals (ADR-0051 §11; lane scrcash, PO 2026-12-22): a
// company's bank statement lines by value date over a range, per
// currency, by period, house bank and liquidity item, and the lines
// behind them a page at a time. Every figure is the API's: the views add
// none up and convert none.

// CashActualsPath is the actuals, CashActualLinesPath the statement lines
// behind them.
const (
	CashActualsPath     = CashPath + "/actuals"
	CashActualLinesPath = CashActualsPath + "/lines"
)

// CashActualMatches and CashLineStatuses name what classified a statement
// line and where it stands in reconciliation; a value not here is shown
// as the API writes it.
var (
	CashActualMatches = map[string]i18n.Key{"payment": i18n.CashMatchPayment, "posting_rule": i18n.CashMatchPostingRule,
		"incoming": i18n.CashMatchIncoming, "excluded": i18n.CashMatchExcluded, "unmatched": i18n.CashMatchUnmatched}
	CashLineStatuses = map[string]i18n.Key{"unmatched": i18n.CashLineUnmatched, "proposed": i18n.CashLineProposed, "matched": i18n.CashLineMatched,
		"excluded": i18n.CashLineExcluded, "pending_approval": i18n.CashLinePending, "posted": i18n.CashLinePosted}
)

// ActualsFilters are the actuals' parameters as the person chose them.
type ActualsFilters struct {
	Companies          []Option
	From, To, Grain    string
	FromError, ToError i18n.Key
}

// ActualsPage is the actuals' page: the filters, and the actuals or why
// there are none; Lines is the way to the statement lines of the range,
// "" before a range is chosen.
type ActualsPage struct {
	Tabs    CashTabs
	Filters ActualsFilters
	CashState
	Lines   string
	Actuals *Actuals
}

// Actuals are a company's actual cash flows as the API read them.
type Actuals struct {
	ReadDate   time.Time
	TimeZone   string
	From, To   time.Time
	Currencies []ActualsCurrency
}

// ActualsCurrency is one currency's actuals: over the range, per period,
// per house bank and per liquidity item.
type ActualsCurrency struct {
	Currency               string
	Inflow, Outflow, Total Money
	Count                  int32
	Unclassified           Money
	UnclassifiedCount      int32
	Periods                []ActualsPeriod
	Banks                  []ActualsBank
	Items                  []ActualsItem
}

// ActualsPeriod is a period's money in and out, their total, how many
// lines, and what of it has no decided match.
type ActualsPeriod struct {
	Start, End             time.Time
	Inflow, Outflow, Total Money
	Count                  int32
	Unclassified           Money
}

// ActualsBank is a house bank's lines over the range; Lines leads to
// them.
type ActualsBank struct {
	Code   string
	Active bool
	Total  Money
	Count  int32
	Lines  string
}

// ActualsItem is a liquidity item's row: its and its descendants' shares
// over the range; Code is "" for what no derivation rule assigns, which
// leads to no lines of its own.
type ActualsItem struct {
	Code, Name string
	Level      int32
	Total      Money
	Lines      string
}

// CashActuals is a company's cash actuals.
func CashActuals(s Shell, ap ActualsPage) templ.Component { return Screen(s, actualsPage(ap)) }

// actualsFilters are the actuals' parameters as a GET form.
func actualsFilters(f ActualsFilters) ds.FilterBar {
	from := reportDate("actuals-from", FieldFrom, i18n.CashFilterFrom, "", f.From, f.FromError)
	to := reportDate("actuals-to", FieldTo, i18n.CashFilterTo, "", f.To, f.ToError)
	from.Required, to.Required = true, true
	return ds.FilterBar{Action: CashActualsPath, Fields: append(cashCompany("actuals-company", f.Companies), from, to,
		cashSelect("actuals-grain", FieldGrain, i18n.CashFilterGrain, i18n.CashGrainDefault, cashGrains, CashGrains, f.Grain))}
}

// actualsPage fills the dashboard: three tiles, the chart and three
// tables per currency.
func actualsPage(ap ActualsPage) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.CashActualsTitle), Sub: ds.M(i18n.CashActualsLead),
		Tabs: cashTabs(ap.Tabs, CashActualsPath)}, Notice: cashNotice(actualsFilters(ap.Filters), ap.CashState)}
	if ap.Lines != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CashActualLinesTitle), Icon: "list", Href: ap.Lines, Attrs: templ.Attributes{"id": "actuals-lines"}}
	}
	if ap.Actuals == nil {
		if ap.message() == nil && ap.Filters.FromError == "" && ap.Filters.ToError == "" {
			p.Notice = ds.Group(actualsFilters(ap.Filters), ds.Empty{Icon: "calendar", Title: ds.M(i18n.CashChooseRange), Body: ds.M(i18n.CashChooseRangeBody)})
		}
		return p
	}
	a := *ap.Actuals
	p.Header.Facts = cashRead(a.ReadDate, a.TimeZone)
	if len(a.Currencies) == 0 {
		p.Notice = ds.Group(actualsFilters(ap.Filters), ds.Empty{Icon: "wallet", Title: ds.M(i18n.CashActualsEmpty), Body: ds.M(i18n.CashActualsEmptyBody)})
	}
	for _, c := range a.Currencies {
		p.Tiles = append(p.Tiles, cashTile(ds.M(i18n.CashInflow), c.Inflow, ds.Msg{}, 4), cashTile(ds.M(i18n.CashOutflow), c.Outflow, ds.Msg{}, 4),
			cashTile(ds.M(i18n.CashTileNet), c.Total, ds.M(i18n.CashLineCount, c.Count), 4))
		p.Cards = append(p.Cards, actualsChart(c, a.From),
			ds.Card{Title: ds.M(i18n.CashPeriodsTitle, c.Currency), Body: actualsPeriodsTable(c), Foot: actualsUnclassified(c), Span: 12},
			ds.Card{Title: ds.M(i18n.CashBanksTitle), Body: actualsBanksTable(c), Span: 6},
			ds.Card{Title: ds.M(i18n.CashItemsTitle, c.Currency), Body: actualsItemsTable(c), Span: 6})
	}
	return p
}

// actualsChart is the net flow of each period, which may be below zero:
// a bar per period at its whole units, the exact amount beside it.
func actualsChart(c ActualsCurrency, from time.Time) ds.SignedChart {
	points := make([]ds.SignedPoint, 0, len(c.Periods))
	for _, p := range c.Periods {
		points = append(points, ds.SignedPoint{Label: p.Start.Format(time.DateOnly), Axis: p.Start.Format("01-02"),
			Value: wholeUnits(p.Total.Amount), Exact: money(p.Total)})
	}
	return ds.SignedChart{Title: ds.M(i18n.CashActualsChartTitle, c.Currency), Sub: ds.M(i18n.CashChartSub, from.Format(time.DateOnly)),
		Category: ds.M(i18n.CashPeriod), Series: ds.M(i18n.CashNet), Span: 12, Points: points}
}

// actualsUnclassified is what of the currency's lines has no decided
// match yet, which their direction's default item classifies.
func actualsUnclassified(c ActualsCurrency) templ.Component {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.CashActualsUnclassified),
		Value: ds.Group(money(c.Unclassified), ds.Value(" "), ds.M(i18n.CashLineCount, c.UnclassifiedCount))}}}
}

// actualsPeriodsTable is a currency by period.
func actualsPeriodsTable(c ActualsCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashPeriodsTitle, c.Currency), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashActualsNoLines)},
		Columns: []ds.Column{reportCol(i18n.CashPeriod), reportCol(i18n.CashPeriodEnd), reportNum(i18n.CashInflow), reportNum(i18n.CashOutflow),
			reportNum(i18n.CashNet), reportNum(i18n.CashLines), reportNum(i18n.CashActualsUnclassified)}}
	for _, p := range c.Periods {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(p.Start), ds.Date(p.End), money(p.Inflow), money(p.Outflow), money(p.Total),
			number(p.Count), money(p.Unclassified)}})
	}
	return t
}

// actualsBanksTable is a currency by house bank; a row leads to its
// lines.
func actualsBanksTable(c ActualsCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashBanksTitle), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashBanksEmpty)},
		Columns: []ds.Column{reportCol(i18n.CashBank), reportCol(i18n.CashState), reportNum(i18n.CashLines), reportNum(i18n.CashTotal)}}
	for _, b := range c.Banks {
		state := ds.Tag{Label: ds.M(i18n.CashActive), Tone: ds.Success}
		if !b.Active {
			state = ds.Tag{Label: ds.M(i18n.CashInactive)}
		}
		t.Rows = append(t.Rows, ds.Row{Href: b.Lines, Cells: []templ.Component{ds.Code(b.Code), state, number(b.Count), money(b.Total)}})
	}
	return t
}

// actualsItemsTable is a currency by liquidity item, depth first; a
// row with an item leads to its lines.
func actualsItemsTable(c ActualsCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashItemsTitle, c.Currency), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashItemsEmpty)},
		Columns: []ds.Column{reportCol(i18n.CashItem), reportCol(i18n.CashItemName), reportNum(i18n.CashLevel), reportNum(i18n.CashTotal)}}
	for _, it := range c.Items {
		var item templ.Component = ds.M(i18n.CashUnclassified)
		if it.Code != "" {
			item = ds.Code(it.Code)
		}
		t.Rows = append(t.Rows, ds.Row{Href: it.Lines, Cells: []templ.Component{item, ds.Data(it.Name), number(it.Level), money(it.Total)}})
	}
	return t
}

// ActualLinesFilters are the lines' parameters as the person chose them;
// HouseBank is kept as the address names it.
type ActualLinesFilters struct {
	CashLists
	Companies                         []Option
	Currency, From, To, Item          string
	HouseBank                         string
	Unclassified                      bool
	CurrencyError, FromError, ToError i18n.Key
}

// ActualLinesPage is the statement lines' page: the filters, and the
// lines or why there are none; Actuals is the way back.
type ActualLinesPage struct {
	Actuals string
	Filters ActualLinesFilters
	CashState
	Lines *ActualLineList
}

// ActualLineList is a page of statement lines, with the API's total and
// count of every page's.
type ActualLineList struct {
	Total Money
	Count int32
	Rows  []ActualLineRow
	More  string
}

// ActualLineRow is one statement line: its day and bank, its statement
// and line where the person may read them (Statement links to it), its
// reconciliation's status and what classified it, its amount, the share
// the selection takes and its shares by item.
type ActualLineRow struct {
	Date          time.Time
	Bank          string
	Reference     string // the statement's reference and the line's number; "" when not shown
	Statement     string
	Status, Match Label
	Unclassified  bool
	Amount, Share Money
	Shares        []ActualShare
	Suppliers     []string
}

// ActualShare is the part of a line's amount a liquidity item has; Item
// is "" for a part no rule assigns.
type ActualShare struct {
	Item   string
	Amount Money
}

// CashActualLines are the statement lines behind the actuals.
func CashActualLines(s Shell, lp ActualLinesPage) templ.Component {
	return Screen(s, actualLinesPage(lp))
}

// actualLinesFilters are the lines' parameters as a GET form; the house
// bank a row of the actuals chose is kept.
func actualLinesFilters(f ActualLinesFilters) ds.FilterBar {
	currency := reportField("lines-currency", FieldCurrency, i18n.CashCurrency, i18n.CashCurrencyHint, f.Currency, f.CurrencyError)
	currency = barCurrency(currency, f.Currencies, f.Currency, "")
	currency.Required = true
	from := reportDate("lines-from", FieldFrom, i18n.CashFilterFrom, "", f.From, f.FromError)
	to := reportDate("lines-to", FieldTo, i18n.CashFilterTo, "", f.To, f.ToError)
	from.Required, to.Required = true, true
	item := reportField("lines-item", FieldItem, i18n.CashItem, "", f.Item, "")
	item.Code, item.Pick = true, inBar(cashChoice(f.Items, f.Item, i18n.CashEveryItem))
	bar := ds.FilterBar{Action: CashActualLinesPath, Fields: append(cashCompany("lines-company", f.Companies), currency, from, to, item,
		ds.Field{Kind: ds.CheckboxField, ID: "lines-unclassified", Name: FieldUnclassified, Label: ds.M(i18n.CashFilterUnmatched), Checked: f.Unclassified})}
	if f.HouseBank != "" {
		bar.Hidden = []ds.Hidden{{Name: FieldHouseBank, Value: f.HouseBank}}
	}
	return bar
}

// actualLinesPage fills the list: without a currency or a range, the form
// that names them.
func actualLinesPage(lp ActualLinesPage) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashActualsTitle), Href: lp.Actuals},
		{Label: ds.M(i18n.CashActualLinesTitle)}}, Title: ds.M(i18n.CashActualLinesTitle), Sub: ds.M(i18n.CashActualLinesLead)},
		Filters: actualLinesFilters(lp.Filters)}
	if m := lp.message(); m != nil {
		p.Notice = m
		return p
	}
	if lp.Lines == nil {
		p.Notice = ds.Empty{Title: ds.M(i18n.CashLinesChoose), Body: ds.M(i18n.CashLinesChooseBody)}
		return p
	}
	l := *lp.Lines
	p.Filters.Summary = ds.M(i18n.CashLineCount, l.Count)
	p.Table = actualLinesTable(l)
	return p
}

// actualLinesTable is a page of lines, and under them the API's total of
// the shares the selection takes on every page.
func actualLinesTable(l ActualLineList) ds.Table {
	t := reportTable(i18n.CashActualLinesTitle, i18n.CashActualsNoLines, l.More, reportCol(i18n.CashDay), reportCol(i18n.CashBank),
		reportCol(i18n.CashStatement), reportCol(i18n.CashState), reportCol(i18n.CashMatch), reportCol(i18n.CashShares), reportCol(i18n.CashSuppliers),
		reportNum(i18n.CashAmount), reportNum(i18n.CashShare))
	for _, r := range l.Rows {
		match := labelTag(r.Match, ds.Neutral)
		var matchCell templ.Component = match
		if r.Unclassified {
			matchCell = ds.Group(match, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CashUnmatchedTag), Tone: ds.Warning})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(r.Date), ds.Code(r.Bank), actualStatement(r), labelTag(r.Status, ds.Neutral),
			matchCell, actualShares(r.Shares), actualSuppliers(r.Suppliers), money(r.Amount), money(r.Share)}})
	}
	if len(l.Rows) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.CashLinesTotal), nil, nil, nil, nil, nil, nil, nil, money(l.Total)}
	}
	return t
}

// actualStatement is the line's statement and number, linked to the
// statement where the person may read it; the dash where it is not shown.
func actualStatement(r ActualLineRow) templ.Component {
	if r.Reference == "" {
		return none
	}
	return codeLink(r.Reference, r.Statement)
}

// actualShares are a line's parts by liquidity item.
func actualShares(shares []ActualShare) templ.Component {
	var parts []templ.Component
	for _, s := range shares {
		item := codeOrNone(s.Item)
		parts = append(parts, item, ds.Value(" "), money(s.Amount), ds.Value(" "))
	}
	if len(parts) == 0 {
		return none
	}
	return ds.Group(parts...)
}

// actualSuppliers are the suppliers the line's payments paid, for a
// person who may read them.
func actualSuppliers(names []string) templ.Component {
	var parts []templ.Component
	for _, n := range names {
		parts = append(parts, party(n), ds.Value(" "))
	}
	if len(parts) == 0 {
		return none
	}
	return ds.Group(parts...)
}
