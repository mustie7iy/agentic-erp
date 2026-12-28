package ui

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Cash: the cash position, the liquidity forecast and its flows (batch 117, lane cash; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Cash. This file holds the
// cash position and what the three screens share; cash_forecast.go the
// forecast and cash_flows.go its flows. Every amount is the API's
// (ADR-0051): the views add none up and convert none, and two currencies
// never share a figure.

// CashPath is the cash position.
const CashPath = "/cash"

// CashForecastPath is the liquidity forecast, CashFlowsPath the flows
// behind one of its periods or liquidity items.
const (
	CashForecastPath = CashPath + "/forecast"
	CashFlowsPath    = CashForecastPath + "/flows"
)

// The cash screens' filters besides FieldCompany and FieldCurrency, named
// as the API's parameters are.
const (
	FieldDays         = "days"
	FieldGrain        = "grain"
	FieldFrom         = "from"
	FieldTo           = "to"
	FieldCertainty    = "min_certainty"
	FieldBlocked      = "include_blocked"
	FieldItem         = "liquidity_item"
	FieldUnclassified = "unclassified"
)

// CashFor is a cash screen's address with the query, "" values left out.
func CashFor(base string, q url.Values) string { return listPath(base, q) }

// The open enumerations of the cash operations the catalog names: where
// a flow comes from, how certain it is, a period's length and what a
// flow's document is. A value not here is shown as the API writes it.
var (
	CashSources = map[string]i18n.Key{"in_transit": i18n.CashSourceInTransit, "payment_run": i18n.CashSourcePaymentRun, "memo": i18n.CashSourceMemo,
		"payable": i18n.CashSourcePayable, "payable_blocked": i18n.CashSourcePayableBlocked, "invoice_unposted": i18n.CashSourceInvoiceUnposted,
		"down_payment": i18n.CashSourceDownPayment, "purchase_order": i18n.CashSourcePurchaseOrder, "receivable": i18n.CashSourceReceivable,
		"receivable_blocked": i18n.CashSourceReceivableBlocked, "sales_order": i18n.CashSourceSalesOrder}
	CashCertainties = map[string]i18n.Key{"actual": i18n.CashCertaintyActual, "confirmed": i18n.CashCertaintyConfirmed,
		"expected": i18n.CashCertaintyExpected, "planned": i18n.CashCertaintyPlanned}
	CashGrains    = map[string]i18n.Key{"day": i18n.CashGrainDay, "week": i18n.CashGrainWeek, "month": i18n.CashGrainMonth}
	CashDocuments = map[string]i18n.Key{"journal_entry": i18n.CashDocJournalEntry, "supplier_invoice": i18n.CashDocSupplierInvoice,
		"down_payment_request": i18n.CashDocDownPayment, "payment_run": i18n.CashDocPaymentRun, "memo_record": i18n.CashDocMemo,
		"purchase_order": i18n.CashDocPurchaseOrder, "sales_order": i18n.CashDocSalesOrder}
)

// The filters' choices in the order they are offered. CashDayChoices are
// how many days the position shows: a week, the API's default and its
// most.
var (
	CashDayChoices  = []int32{7, 14, 31}
	cashCertainties = []string{"actual", "confirmed", "expected", "planned"}
	cashGrains      = []string{"day", "week", "month"}
)

// CashTabs are the cash screens a person may open, each by its address
// with the company chosen; "" is one the person may not read.
type CashTabs struct{ Position, Forecast, Group, Actuals, Snapshots, Variance, Memos string }

// cashTabs are the header's tabs, the current screen marked; a screen
// alone needs none.
func cashTabs(t CashTabs, current string) ds.Tabs {
	var tabs []StatusTab
	for _, tab := range []struct {
		label i18n.Key
		path  string
		base  string
	}{{i18n.CashTabPosition, t.Position, CashPath}, {i18n.CashTabForecast, t.Forecast, CashForecastPath},
		{i18n.CashTabGroup, t.Group, CashGroupPath}, {i18n.CashTabActuals, t.Actuals, CashActualsPath},
		{i18n.CashTabSnapshots, t.Snapshots, CashSnapshotsPath}, {i18n.CashTabVariance, t.Variance, CashVariancePath},
		{i18n.CashTabMemos, t.Memos, CashMemosPath}} {
		if tab.path != "" {
			tabs = append(tabs, StatusTab{Label: tab.label, Path: tab.path, Current: tab.base == current})
		}
	}
	if len(tabs) < 2 {
		return ds.Tabs{}
	}
	return statusTabs(i18n.CashTabs, tabs)
}

// CashState is why a cash screen shows no figures: the person sees no
// company, the address holds a filter that is none, or the API refused.
type CashState struct {
	NoCompany bool
	Invalid   bool
	Refusal   *Refusal
}

// message is the state as the page says it, nil when there are figures.
func (st CashState) message() templ.Component {
	switch {
	case st.NoCompany:
		return ds.Empty{Icon: "building", Title: ds.M(i18n.CashNoCompany), Body: ds.M(i18n.CashNoCompanyBody)}
	case st.Invalid:
		return reportInvalid()
	case st.Refusal != nil:
		return RefusalMessage(*st.Refusal)
	}
	return nil
}

// cashNotice is a cash screen's notice: its filters, then what stands in
// the figures' place, if anything does.
func cashNotice(filters ds.FilterBar, st CashState) templ.Component {
	if m := st.message(); m != nil {
		return ds.Group(filters, m)
	}
	return filters
}

// cashRead are the facts every cash figure is read by: the company's
// date at the read, and the time zone that date is told in.
func cashRead(day time.Time, zone string) ds.Facts {
	return ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashReadDate), Value: ds.Date(day)}, {Label: ds.M(i18n.CashTimeZone), Value: ds.Code(zone)}}}
}

// wholeUnits is an amount's whole units, towards zero: where a chart's
// bar is placed, never a figure of its own (the exact amount stands
// beside it). An amount that is no number is
// drawn as zero.
func wholeUnits(amount string) int64 {
	whole, _, _ := strings.Cut(amount, ".")
	// The error is a text that is no number, which gives zero, or a number
	// beyond 64 bits, which gives the largest that fits: both are drawn.
	n, _ := strconv.ParseInt(whole, 10, 64)
	return n
}

// cashTile is an amount as a stat tile: the amount as the API wrote it,
// every digit and its sign, and its currency after it. A compact figure
// would cut a balance short and show one between zero and minus one as
// zero, and a tile's title is not read on a phone (batch 117's review).
func cashTile(label ds.Msg, m Money, note ds.Msg, span int) ds.Stat {
	return ds.Stat{Label: label, Value: ds.Raw(m.Amount), Unit: ds.Raw(m.Currency), Exact: m.Amount + " " + m.Currency,
		Note: note, Span: span}
}

// cashFlowTags say how certain a flow is, and that it is late.
func cashFlowTags(certainty Label, late bool) templ.Component {
	tag := labelTag(certainty, ds.Neutral)
	if !late {
		return tag
	}
	return ds.Group(tag, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CashLate), Tone: ds.Warning})
}

// cashSelect is a filter chosen from the catalog's names of an open
// enumeration's values, after the choice that names none.
func cashSelect(id, name string, label, every i18n.Key, values []string, names map[string]i18n.Key, chosen string) ds.Field {
	f := ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label), Options: []ds.Option{{Label: ds.M(every), Selected: chosen == ""}}}
	for _, v := range values {
		f.Options = append(f.Options, ds.Option{Value: v, Label: ds.M(names[v]), Selected: v == chosen})
	}
	return f
}

// CashLists are the pick lists of the cash screens' fields (lookups.go,
// ADR-0087): the currencies and the tenant's liquidity items, both
// drop-downs.
type CashLists struct {
	Currencies, Items Lookup
}

// cashChoice is the drop-down of a cash field that holds value. A
// filter that narrows by the list names every entry as its empty choice
// (every); a field that must be chosen ("") has the drop-down's own.
func cashChoice(l Lookup, value string, every i18n.Key) *ds.Pick {
	pick := l.Choose(value, every != "", "")
	if every != "" && pick != nil && len(pick.Options) > 0 {
		pick.Options[0].Label = ds.M(every)
	}
	return pick
}

// cashCurrency is the currency's field as a drop-down of the currencies
// (cashChoice). The hint that says how a code is typed goes with the
// typing: a drop-down has none.
func cashCurrency(f ds.Field, l Lookup, value string, every i18n.Key) ds.Field {
	f.Code, f.Pick = true, cashChoice(l, value, every)
	if f.Pick != nil && !f.Pick.Unread {
		f.Help = ds.Msg{}
	}
	return f
}

// barCurrency is cashCurrency in a filter bar (inBar): a person who may
// not read the currencies keeps the field typed with its own hint.
func barCurrency(f ds.Field, l Lookup, value string, every i18n.Key) ds.Field {
	out := cashCurrency(f, l, value, every)
	if out.Pick = inBar(out.Pick); out.Pick == nil {
		out.Code = f.Code
	}
	return out
}

// cashCompany is the company filter; the companies that could not be
// listed are not offered.
func cashCompany(id string, companies []Option) []ds.Field {
	if companies == nil {
		return nil
	}
	return []ds.Field{reportSelect(id, FieldCompany, i18n.FilterCompany, companies, "")}
}

// CashPage is the cash position's page: the filters, and the position or
// why there is none.
type CashPage struct {
	Tabs      CashTabs
	Companies []Option
	Days      int32 // how many days are shown
	CashState
	Position *CashPosition
}

// CashPosition is a company's cash position as the API computed it at
// the read.
type CashPosition struct {
	ReadDate   time.Time
	TimeZone   string
	Currencies []CashCurrency
	Converted  *CashConverted
	Banks      []CashBank
}

// CashCurrency is the banks of one currency summed by the API, by day.
type CashCurrency struct {
	Currency string
	Days     []CashDay
}

// CashDay is a day: what it opens and closes at, what is available with
// the credit line, and its flows.
type CashDay struct {
	Date                        time.Time
	Opening, Closing, Available Money
	Flows                       []CashFlow
}

// CashFlow are a day's flows of one source and certainty.
type CashFlow struct {
	Source, Certainty Label
	Late              bool
	Count             int32
	Amount            Money
}

// CashConverted is every currency's first day converted by the API into
// the display currency and summed; Incomplete are the currencies it left
// out for want of a rate.
type CashConverted struct {
	Day        time.Time
	Closing    Money
	Incomplete []string
}

// CashBank is a house bank account's position: what its first day opens
// at, by which statement and whether that can be relied on, and the
// first day's closing balance; BIC and Inactive are the house bank's own,
// empty when the house banks could not be read.
type CashBank struct {
	Code, Account, Currency, BIC string
	Inactive                     bool
	StatementDate                time.Time // zero: no statement before the first day
	Stale, Gap                   bool
	Opening                      Money
	Closing, Available           *Money // the first day's; nil when the API gave no day
	CreditLine                   *Money
}

// Cash is a company's cash position (ADR-0051 §8): each currency's
// closing balance of the first day as a tile, the house bank accounts
// with their statements' state, and each currency by day with the
// movements expected.
func Cash(s Shell, cp CashPage) templ.Component { return Screen(s, cashPage(cp)) }

// cashPage fills the dashboard.
func cashPage(cp CashPage) ds.DashboardPage {
	filters := ds.FilterBar{Action: CashPath, Fields: cashCompany("cash-company", cp.Companies)}
	days := ds.Field{Kind: ds.SelectField, ID: "cash-days", Name: FieldDays, Label: ds.M(i18n.CashFilterDays)}
	for _, d := range CashDayChoices {
		days.Options = append(days.Options, ds.Option{Value: strconv.Itoa(int(d)), Label: ds.M(i18n.CashDaysOption, d), Selected: d == cp.Days})
	}
	filters.Fields = append(filters.Fields, days)
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.CashTitle), Sub: ds.M(i18n.CashLead), Tabs: cashTabs(cp.Tabs, CashPath)},
		Notice: cashNotice(filters, cp.CashState)}
	if cp.Position == nil {
		return p
	}
	pos := *cp.Position
	p.Header.Facts = cashRead(pos.ReadDate, pos.TimeZone)
	p.Tiles = cashPositionTiles(pos)
	p.Cards = []templ.Component{ds.Card{Title: ds.M(i18n.CashBanksTitle), Body: cashBanksTable(pos.Banks), Span: 12}}
	for _, c := range pos.Currencies {
		p.Cards = append(p.Cards, ds.Card{Title: ds.M(i18n.CashDaysTitle, c.Currency), Body: cashDaysTable(c), Span: 6},
			ds.Card{Title: ds.M(i18n.CashMovesTitle, c.Currency), Body: cashMovesTable(c), Span: 6})
	}
	return p
}

// cashPositionTiles are each currency's closing balance of the first day,
// then the API's converted total of them, which says the currencies it
// could not convert.
func cashPositionTiles(pos CashPosition) []ds.Stat {
	var tiles []ds.Stat
	for _, c := range pos.Currencies {
		if len(c.Days) > 0 {
			d := c.Days[0]
			tiles = append(tiles, cashTile(ds.M(i18n.CashTileClosing), d.Closing, ds.M(i18n.CashTileDay, d.Date.Format(time.DateOnly)), 4))
		}
	}
	if c := pos.Converted; c != nil {
		note := ds.M(i18n.CashTileDay, c.Day.Format(time.DateOnly))
		if len(c.Incomplete) > 0 {
			note = ds.M(i18n.CashTileIncomplete, strings.Join(c.Incomplete, ", "))
		}
		tiles = append(tiles, cashTile(ds.M(i18n.CashTileConverted), c.Closing, note, 4))
	}
	return tiles
}

// cashBanksTable are the house bank accounts, each in its own currency.
func cashBanksTable(banks []CashBank) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashBanksTitle), Empty: ds.Empty{Icon: "building-bank", Title: ds.M(i18n.CashBanksEmpty)},
		Columns: []ds.Column{reportCol(i18n.CashBank), reportCol(i18n.CashAccount), reportCol(i18n.CashCurrency), reportCol(i18n.CashBIC),
			reportCol(i18n.CashStatement), reportCol(i18n.CashState), reportNum(i18n.CashOpening), reportNum(i18n.CashClosing),
			reportNum(i18n.CashAvailable), reportNum(i18n.CashCreditLine)}}
	for _, b := range banks {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(b.Code), ds.Code(b.Account), ds.Code(b.Currency), code(b.BIC),
			ds.Date(b.StatementDate), cashBankState(b), money(b.Opening), optionalMoney(b.Closing), optionalMoney(b.Available), optionalMoney(b.CreditLine)}})
	}
	return t
}

// cashBankState says whether the bank's opening balance can be relied on, in
// words: its statement is out of date or one is missing, and the house
// bank is inactive.
func cashBankState(b CashBank) templ.Component {
	var tags []templ.Component
	add := func(on bool, label i18n.Key, tone string) {
		if on {
			tags = append(tags, ds.Tag{Label: ds.M(label), Tone: tone}, ds.Value(" "))
		}
	}
	add(b.Stale, i18n.CashStale, ds.Warning)
	add(b.Gap, i18n.CashGap, ds.Danger)
	add(b.Inactive, i18n.CashInactive, ds.Neutral)
	add(len(tags) == 0, i18n.CashCurrent, ds.Success)
	return ds.Group(tags...)
}

// cashDaysTable is a currency day by day.
func cashDaysTable(c CashCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashDaysTitle, c.Currency), Density: "compact",
		Columns: []ds.Column{reportCol(i18n.CashDay), reportNum(i18n.CashOpening), reportNum(i18n.CashClosing), reportNum(i18n.CashAvailable)}}
	for _, d := range c.Days {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(d.Date), money(d.Opening), money(d.Closing), money(d.Available)}})
	}
	return t
}

// cashMovesTable are the movements expected in a currency, by day, source
// and certainty.
func cashMovesTable(c CashCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashMovesTitle, c.Currency), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashMovesNone)},
		Columns: []ds.Column{reportCol(i18n.CashDay), reportCol(i18n.CashSource), reportCol(i18n.CashCertainty), reportNum(i18n.CashCount),
			reportNum(i18n.CashAmount)}}
	for _, d := range c.Days {
		for _, f := range d.Flows {
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(d.Date), labelMsg(f.Source), cashFlowTags(f.Certainty, f.Late),
				number(f.Count), money(f.Amount)}})
		}
	}
	return t
}
