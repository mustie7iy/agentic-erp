package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The liquidity forecast's variance (ADR-0051 §11; lane scrcash, PO
// 2026-12-22): what a snapshot forecast for a period against what the
// statements show, per currency, period and liquidity item, with the
// variance attributed to its causes, and the documents behind it. Every
// figure is the API's, each currency alone.

// The variance's addresses.
const (
	CashVariancePath          = CashPath + "/variance"
	CashVarianceDocumentsPath = CashVariancePath + "/documents"
)

// The variance's fields besides the cash screens' filters.
const (
	FieldLag         = "lag"
	FieldSide        = "side"
	FieldAttribution = "attribution"
)

// The variance's choices.
var (
	CashVarianceLags  = map[string]i18n.Key{"0": i18n.CashLag0, "7": i18n.CashLag7, "30": i18n.CashLag30}
	cashVarianceLags  = []string{"0", "7", "30"}
	CashVarianceGrain = map[string]i18n.Key{"day": i18n.CashGrainDay, "week": i18n.CashGrainWeek, "month": i18n.CashGrainMonth}
	cashVarianceGrain = []string{"day", "week", "month"}
	CashSides         = map[string]i18n.Key{"forecast": i18n.CashSideForecast, "actual": i18n.CashSideActual}
	cashSides         = []string{"forecast", "actual"}
	CashAttributions  = map[string]i18n.Key{"timing": i18n.CashAttrTiming, "amount": i18n.CashAttrAmount, "new": i18n.CashAttrNew,
		"missing": i18n.CashAttrMissing, "unclassified": i18n.CashAttrUnclassified}
	cashAttributions = []string{"timing", "amount", "new", "missing", "unclassified"}
)

// VarianceFilters are the variance's parameters as the person chose them.
type VarianceFilters struct {
	Companies          []Option
	From, To, Lag      string
	Grain              string
	FromError, ToError i18n.Key
}

// LiquidityVariancePage is the variance's page: the tabs, the filters, and the
// variance or why there is none; Comments leads to the comments on it.
type LiquidityVariancePage struct {
	Tabs     CashTabs
	Filters  VarianceFilters
	Comments string
	CashState
	Variance *Variance
}

// Variance is a company's variance as the page shows it.
type Variance struct {
	ReadDate, SnapshotDate time.Time
	Snapshot               string
	DocumentLevel          time.Time
	Beyond                 *[2]time.Time
	Currencies             []VarianceCurrency
}

// VarianceFigures are a forecast, its actual and the variance, its size in
// percent as the API wrote it ("" without one).
type VarianceFigures struct {
	Forecast, Actual, Variance Money
	Percent                    string
}

// VarianceCell is a period's or the periods' figures with the variance
// attributed to its causes.
type VarianceCell struct {
	VarianceFigures
	Timing, Amount, New, Missing, Unclassified Money
}

// VarianceCurrency is one currency's variance: per period, over the
// periods, beyond them and per liquidity item.
type VarianceCurrency struct {
	Currency string
	Periods  []VariancePeriod
	Total    VarianceCell
	Beyond   *VarianceFigures
	Items    []VarianceItem
}

// VariancePeriod is a period's variance.
type VariancePeriod struct {
	Start, End time.Time
	VarianceCell
}

// VarianceItem is a liquidity item's row: its figures over the periods,
// the documents behind them and the way to explain it, each "" for a
// person who may not.
type VarianceItem struct {
	Code, Name         string
	Level              int32
	Total              VarianceCell
	Documents, Comment string
}

// CashVariance is the variance's page.
func CashVariance(s Shell, vp LiquidityVariancePage) templ.Component { return Screen(s, lvPage(vp)) }

// lvFilters are the variance's parameters as a GET form.
func lvFilters(action string, f VarianceFilters, hidden []ds.Hidden) ds.FilterBar {
	from := reportDate("variance-from", FieldFrom, i18n.CashFilterFrom, "", f.From, f.FromError)
	to := reportDate("variance-to", FieldTo, i18n.CashFilterTo, i18n.CashVarianceToHint, f.To, f.ToError)
	from.Required, to.Required = true, true
	lag := cashSelect("variance-lag", FieldLag, i18n.CashVarianceLag, "", cashVarianceLags, CashVarianceLags, f.Lag)
	lag.Options = lag.Options[1:]
	grain := cashSelect("variance-grain", FieldGrain, i18n.CashFilterGrain, "", cashVarianceGrain, CashVarianceGrain, f.Grain)
	grain.Options = grain.Options[1:]
	return ds.FilterBar{Action: action, Hidden: hidden, Fields: append(cashCompany("variance-company", f.Companies), from, to, lag, grain)}
}

// lvPage fills the dashboard: per currency the variance's figures as
// tiles, its variance per period as a chart, the periods and the items.
func lvPage(vp LiquidityVariancePage) ds.DashboardPage {
	filters := lvFilters(CashVariancePath, vp.Filters, nil)
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.CashVarianceTitle), Sub: ds.M(i18n.CashVarianceLead),
		Tabs: cashTabs(vp.Tabs, CashVariancePath)}, Notice: cashNotice(filters, vp.CashState)}
	if vp.Comments != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CashCommentsTitle), Icon: "comment", Href: vp.Comments, Attrs: templ.Attributes{"id": "variance-comments"}}
	}
	if vp.Variance == nil {
		if vp.message() == nil && vp.Filters.FromError == "" && vp.Filters.ToError == "" {
			p.Notice = ds.Group(filters, ds.Empty{Icon: "calendar", Title: ds.M(i18n.CashChooseRange), Body: ds.M(i18n.CashVarianceChoose)})
		}
		return p
	}
	v := *vp.Variance
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashReadDate), Value: ds.Date(v.ReadDate)},
		{Label: ds.M(i18n.CashSnapshotDate), Value: codeLink(v.SnapshotDate.Format(time.DateOnly), v.Snapshot)},
		{Label: ds.M(i18n.CashSnapshotDocumentLevel), Value: ds.Date(v.DocumentLevel)}}}
	notes := []templ.Component{filters}
	if len(v.Currencies) == 0 {
		notes = append(notes, ds.Empty{Icon: "data-bar-vertical", Title: ds.M(i18n.CashVarianceEmpty), Body: ds.M(i18n.CashVarianceEmptyBody)})
	}
	if v.Beyond != nil {
		notes = append(notes, ds.Note{Body: ds.M(i18n.CashVarianceBeyond, v.Beyond[0].Format(time.DateOnly), v.Beyond[1].Format(time.DateOnly))})
	}
	p.Notice = ds.Group(notes...)
	for _, c := range v.Currencies {
		p.Tiles = append(p.Tiles, cashTile(ds.M(i18n.CashForecastFigure), c.Total.Forecast, ds.Msg{}, 4),
			cashTile(ds.M(i18n.CashActualFigure), c.Total.Actual, ds.Msg{}, 4), cashTile(ds.M(i18n.CashVarianceFigure), c.Total.Variance, ds.Msg{}, 4))
		p.Cards = append(p.Cards, lvChart(c),
			ds.Card{Title: ds.M(i18n.CashVarianceCurrencyTitle, c.Currency), Body: lvTotals(c), Span: 12},
			ds.Card{Title: ds.M(i18n.CashVariancePeriods, c.Currency), Body: lvPeriods(c), Span: 12},
			ds.Card{Title: ds.M(i18n.CashVarianceItems, c.Currency), Body: lvItems(c), Span: 12})
	}
	return p
}

// lvChart is the variance of each period, which may be below zero: a bar
// per period at its whole units, the exact amount beside it.
func lvChart(c VarianceCurrency) ds.SignedChart {
	chart := ds.SignedChart{Title: ds.M(i18n.CashVarianceChartTitle, c.Currency), Category: ds.M(i18n.CashPeriod),
		Series: ds.M(i18n.CashVarianceFigure), Span: 12}
	for _, p := range c.Periods {
		chart.Points = append(chart.Points, ds.SignedPoint{Label: p.Start.Format(time.DateOnly), Axis: p.Start.Format("01-02"),
			Value: wholeUnits(p.Variance.Amount), Exact: money(p.Variance)})
	}
	return chart
}

// lvPercent is a variance's size in percent as the API wrote it.
func lvPercent(p string) templ.Component {
	if p == "" {
		return none
	}
	return ds.M(i18n.CashPercent, p)
}

// lvTotals are a currency's figures over the periods with the
// variance's causes, and beyond them where the API compared any.
func lvTotals(c VarianceCurrency) ds.Facts {
	t := c.Total
	var f ds.Facts
	for _, x := range []struct {
		label i18n.Key
		value templ.Component
	}{{i18n.CashForecastFigure, money(t.Forecast)}, {i18n.CashActualFigure, money(t.Actual)}, {i18n.CashVarianceFigure, money(t.Variance)},
		{i18n.CashVariancePercent, lvPercent(t.Percent)}, {i18n.CashAttrTiming, money(t.Timing)}, {i18n.CashAttrAmount, money(t.Amount)},
		{i18n.CashAttrNew, money(t.New)}, {i18n.CashAttrMissing, money(t.Missing)}, {i18n.CashAttrUnclassified, money(t.Unclassified)}} {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(x.label), Value: x.value})
	}
	if b := c.Beyond; b != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.CashVarianceBeyondFigure), Value: ds.Group(money(b.Variance), ds.Value(" "), lvPercent(b.Percent))})
	}
	return f
}

// lvPeriods are a currency's periods, each with its figures.
func lvPeriods(c VarianceCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashVariancePeriods, c.Currency), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashPeriodsEmpty)},
		Columns: []ds.Column{reportCol(i18n.CashPeriod), reportNum(i18n.CashForecastFigure), reportNum(i18n.CashActualFigure),
			reportNum(i18n.CashVarianceFigure), reportNum(i18n.CashVariancePercent)}}
	for _, pr := range c.Periods {
		day := templ.Component(ds.Date(pr.Start))
		if !pr.End.Equal(pr.Start) {
			day = ds.M(i18n.CashDayRange, pr.Start.Format(time.DateOnly), pr.End.Format(time.DateOnly))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{day, money(pr.Forecast), money(pr.Actual), money(pr.Variance), lvPercent(pr.Percent)}})
	}
	return t
}

// lvItems are a currency's rows by liquidity item, with its level, leading to its documents and to its comment.
func lvItems(c VarianceCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashVarianceItems, c.Currency), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashItemsEmpty)},
		Columns: []ds.Column{reportCol(i18n.CashItem), reportCol(i18n.CashItemName), reportNum(i18n.CashLevel), reportNum(i18n.CashForecastFigure),
			reportNum(i18n.CashActualFigure),
			reportNum(i18n.CashVarianceFigure), reportNum(i18n.CashVariancePercent), reportCol(i18n.CashVarianceExplain)}}
	for _, it := range c.Items {
		name := templ.Component(ds.Data(it.Name))
		if it.Code == "" {
			name = ds.M(i18n.CashUnclassified)
		}
		var explain []templ.Component
		if it.Documents != "" {
			explain = append(explain, ds.Link{Label: ds.M(i18n.CashVarianceDocumentsLink), Href: it.Documents})
		}
		if it.Comment != "" {
			explain = append(explain, ds.Value(" · "), ds.Link{Label: ds.M(i18n.CashCommentWrite), Href: it.Comment})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(it.Code), name, number(it.Level), money(it.Total.Forecast),
			money(it.Total.Actual), money(it.Total.Variance), lvPercent(it.Total.Percent), ds.Group(explain...)}})
	}
	return t
}

// VarianceDocFilters are the documents' parameters as the person chose
// them: the variance's, the row's, and the side, cause and currency.
type VarianceDocFilters struct {
	CashLists
	Variance          VarianceFilters
	Item              string
	Unclassified      bool
	Side, Attribution string
	Currency          string
	CurrencyError     i18n.Key
}

// VarianceDocsPage is the page of the documents behind the variance.
type VarianceDocsPage struct {
	Filters  VarianceDocFilters
	Variance string
	CashState
	Docs *VarianceDocList
}

// VarianceDocList is a page of the variance's documents.
type VarianceDocList struct {
	SnapshotDate, DocumentLevel time.Time
	Count                       int32
	Rows                        []VarianceDocRow
	More                        string
}

// VarianceDocRow is a contribution to the variance with the documents it
// is known by that the person may see.
type VarianceDocRow struct {
	Side, Attribution Label
	Currency, Item    string
	Date, Bucket      time.Time
	Amount            Money
	Documents         []VarianceDocRef
	Count             int32
	Supplier          string
}

// VarianceDocRef is a document behind a contribution; Path is "" where
// the workspace has no page for it or the person may not read it.
type VarianceDocRef struct {
	Kind         Label
	Number, Path string
}

// CashVarianceDocuments are the documents behind the variance.
func CashVarianceDocuments(s Shell, dp VarianceDocsPage) templ.Component {
	return Screen(s, lvDocsPage(dp))
}

// lvDocsPage fills the list.
func lvDocsPage(dp VarianceDocsPage) ds.ListPage {
	f := dp.Filters
	bar := lvFilters(CashVarianceDocumentsPath, f.Variance, nil)
	item := reportField("vdocs-item", FieldItem, i18n.CashItem, "", f.Item, "")
	item.Code, item.Pick = true, inBar(cashChoice(f.Items, f.Item, i18n.CashEveryItem))
	currency := reportField("vdocs-currency", FieldCurrency, i18n.CashCurrency, i18n.CashCurrencyHint, f.Currency, f.CurrencyError)
	currency = barCurrency(currency, f.Currencies, f.Currency, i18n.CashEveryCurrency)
	bar.Fields = append(bar.Fields, item, currency,
		cashSelect("vdocs-side", FieldSide, i18n.CashSide, i18n.CashEverySide, cashSides, CashSides, f.Side),
		cashSelect("vdocs-attribution", FieldAttribution, i18n.CashAttribution, i18n.CashEveryAttribution, cashAttributions, CashAttributions, f.Attribution),
		ds.Field{Kind: ds.CheckboxField, ID: "vdocs-unclassified", Name: FieldUnclassified, Label: ds.M(i18n.CashFilterUnclassified), Checked: f.Unclassified})
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashVarianceTitle), Href: dp.Variance},
		{Label: ds.M(i18n.CashVarianceDocsTitle)}}, Title: ds.M(i18n.CashVarianceDocsTitle), Sub: ds.M(i18n.CashVarianceDocsLead)}, Filters: bar}
	if m := dp.message(); m != nil {
		p.Notice = m
		return p
	}
	if dp.Docs == nil {
		p.Notice = ds.Empty{Title: ds.M(i18n.CashChooseRange), Body: ds.M(i18n.CashVarianceChoose)}
		return p
	}
	l := *dp.Docs
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashSnapshotDate), Value: ds.Date(l.SnapshotDate)},
		{Label: ds.M(i18n.CashSnapshotDocumentLevel), Value: ds.Date(l.DocumentLevel)}}}
	p.Filters.Summary = ds.M(i18n.CashLineCount, l.Count)
	t := reportTable(i18n.CashVarianceDocsTitle, i18n.CashVarianceDocsEmpty, l.More, reportCol(i18n.CashSide), reportCol(i18n.CashAttribution),
		reportCol(i18n.CashDay), reportCol(i18n.CashPeriod), reportCol(i18n.CashItem), reportCol(i18n.CashDocuments), reportCol(i18n.CashSuppliers),
		reportNum(i18n.CashAmount))
	for _, r := range l.Rows {
		item := code(r.Item)
		if r.Item == "" {
			item = ds.M(i18n.CashUnclassified)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(r.Side), labelTag(r.Attribution, ds.Neutral), ds.Date(r.Date), ds.Date(r.Bucket),
			item, lvRefs(r.Documents, r.Count), party(r.Supplier), money(r.Amount)}})
	}
	p.Table = t
	return p
}

// lvRefs are a contribution's documents, each linked where it has a
// page, and how many more the person may not see.
func lvRefs(refs []VarianceDocRef, count int32) templ.Component {
	var parts []templ.Component
	for i, d := range refs {
		if i > 0 {
			parts = append(parts, ds.Value(", "))
		}
		parts = append(parts, labelMsg(d.Kind), ds.Value(" "), codeLink(d.Number, d.Path))
	}
	if hidden := count - int32(len(refs)); hidden > 0 {
		parts = append(parts, ds.Value(" "), ds.M(i18n.CashDocumentsHidden, hidden))
	}
	if len(parts) == 0 {
		return none
	}
	return ds.Group(parts...)
}
