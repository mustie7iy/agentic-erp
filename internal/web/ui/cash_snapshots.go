package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The snapshots of the liquidity forecast (ADR-0051 §6; lane scrcash, PO
// 2026-12-22): the list, one taken on demand, a snapshot with its totals
// per currency and its export to a treasury system, and the lines it
// kept. Every amount is the API's.

// The snapshots' addresses.
const (
	CashSnapshotsPath   = CashPath + "/snapshots"
	NewCashSnapshotPath = CashSnapshotsPath + "/new"
)

// CashSnapshotPath is a snapshot's page, CashSnapshotFlowsPath the lines
// it kept, CashSnapshotExportPath where its export is sent.
func CashSnapshotPath(id string) string       { return CashSnapshotsPath + "/" + id }
func CashSnapshotFlowsPath(id string) string  { return CashSnapshotPath(id) + "/flows" }
func CashSnapshotExportPath(id string) string { return CashSnapshotPath(id) + "/export" }

// The snapshots' and exports' fields besides the cash screens' filters.
const (
	FieldSnapshotKind = "kind"
	FieldName         = "name"
	FieldConnector    = "connector_id"
	FieldSnapshot     = "cash_snapshot_id"
)

// CashSnapshotKinds name how a snapshot was taken.
var (
	CashSnapshotKinds = map[string]i18n.Key{"daily": i18n.CashSnapshotDaily, "on_demand": i18n.CashSnapshotOnDemand}
	cashSnapshotKinds = []string{"daily", "on_demand"}
	cashSources       = []string{"in_transit", "payment_run", "memo", "payable", "payable_blocked", "invoice_unposted", "down_payment", "purchase_order",
		"receivable", "receivable_blocked", "sales_order"}
)

// SnapshotFilters are the snapshots' filters as the person chose them.
type SnapshotFilters struct {
	Companies          []Option
	Kind, From, To     string
	FromError, ToError i18n.Key
}

// SnapshotList is the snapshots' page: newest first, as the API orders
// them; New is the form of one taken now, Exports the exports' list, each
// "" for a person who may not.
type SnapshotList struct {
	Tabs         CashTabs
	Filters      SnapshotFilters
	New, Exports string
	CashState
	Rows []SnapshotRow
	More string
}

// SnapshotRow is a snapshot as the list shows it.
type SnapshotRow struct {
	Path          string
	Date          time.Time
	Kind          Label
	Name, Company string
	TakenAt       time.Time
	Horizon       time.Time
	Totals        []Money
}

// CashSnapshots are the snapshots of the liquidity forecast.
func CashSnapshots(s Shell, l SnapshotList) templ.Component { return Screen(s, snapshotsPage(l)) }

// snapshotsPage fills the list.
func snapshotsPage(l SnapshotList) ds.ListPage {
	f := l.Filters
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.CashSnapshotsTitle), Sub: ds.M(i18n.CashSnapshotsLead), Tabs: cashTabs(l.Tabs, CashSnapshotsPath)},
		Filters: ds.FilterBar{Action: CashSnapshotsPath, Fields: append(cashCompany("snapshots-company", f.Companies),
			cashSelect("snapshots-kind", FieldSnapshotKind, i18n.CashSnapshotKind, i18n.CashSnapshotEveryKind, cashSnapshotKinds, CashSnapshotKinds, f.Kind),
			reportDate("snapshots-from", FieldFrom, i18n.CashFilterFrom, "", f.From, f.FromError),
			reportDate("snapshots-to", FieldTo, i18n.CashFilterTo, "", f.To, f.ToError))}}
	var actions []templ.Component
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.CashSnapshotTake), Kind: ds.Primary, Icon: "add", Href: l.New,
			Attrs: templ.Attributes{"id": "snapshot-new"}})
	}
	if l.Exports != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.CashExportsTitle), Href: l.Exports, Attrs: templ.Attributes{"id": "snapshot-exports"}})
	}
	if len(actions) > 0 {
		p.Header.Actions = ds.Group(actions...)
	}
	if m := l.message(); m != nil {
		p.Notice = m
		return p
	}
	t := reportTable(i18n.CashSnapshotsTitle, i18n.CashSnapshotsEmpty, l.More, reportCol(i18n.CashSnapshotDate), reportCol(i18n.CashSnapshotKind),
		reportCol(i18n.CashSnapshotName), reportCol(i18n.CashCompany), reportCol(i18n.CashSnapshotTakenAt), reportCol(i18n.CashSnapshotHorizon),
		reportNum(i18n.CashSnapshotTotals))
	t.Empty = ds.Empty{Icon: "history", Title: ds.M(i18n.CashSnapshotsEmpty), Body: ds.M(i18n.CashSnapshotsEmptyBody)}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Date), labelTag(r.Kind, ds.Neutral), ds.Data(r.Name),
			ds.Code(r.Company), ds.DateTime(r.TakenAt), ds.Date(r.Horizon), snapshotTotals(r.Totals)}})
	}
	p.Table = t
	return p
}

// snapshotTotals are a snapshot's totals, one per currency, each in its
// own; never added up.
func snapshotTotals(totals []Money) templ.Component {
	var parts []templ.Component
	for _, m := range totals {
		parts = append(parts, money(m), ds.Value(" "))
	}
	if len(parts) == 0 {
		return none
	}
	return ds.Group(parts...)
}

// SnapshotForm is the form of a snapshot taken now: the company and the
// name, what was typed, what is wrong with it and the API's refusal.
type SnapshotForm struct {
	Barred    bool
	CSRF, Key string
	Companies []Option
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
}

// NewCashSnapshot is the form of a snapshot taken now.
func NewCashSnapshot(s Shell, f SnapshotForm) templ.Component { return Screen(s, snapshotFormPage(f)) }

// snapshotFormPage fills the form page.
func snapshotFormPage(f SnapshotForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CashSnapshotTake), Sub: ds.M(i18n.CashSnapshotTakeLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashSnapshotsTitle), Href: CashSnapshotsPath}, {Label: ds.M(i18n.CashSnapshotTake)}}}
	if f.Barred {
		return barredPage(header, i18n.CashSnapshotBarredTitle, i18n.CashSnapshotBarred)
	}
	company := cashFormCompany("snapshot-company", f.Companies, f.Values[FieldCompany])
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{company,
		{ID: "snapshot-name", Name: FieldName, Label: ds.M(i18n.CashSnapshotName), Help: ds.M(i18n.CashSnapshotNameHelp), Required: true, Wide: true}})
	form := ds.Form{ID: "snapshot-form", Action: NewCashSnapshotPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Fields: fields}}, Actions: formActions(i18n.CashSnapshotTake, "snapshot-save", i18n.CashBack, CashSnapshotsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "snapshot-errors", Title: ds.M(i18n.CashFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// SnapshotPage is a snapshot: its facts, its totals per currency each
// leading to its lines, its export for a person who may send one, and
// the way to its exports.
type SnapshotPage struct {
	Date                   time.Time
	Kind                   Label
	Name, Company          string
	TakenAt                time.Time
	TimeZone               string
	Horizon, DocumentLevel time.Time
	ConfigVersion          int32
	Currencies             []SnapshotCurrency
	Export                 *ExportForm
	Exports                string
	Done                   i18n.Key
}

// SnapshotCurrency is a snapshot's totals in one currency; Flows leads to
// its lines.
type SnapshotCurrency struct {
	Currency                        string
	Total, Blocked, BlockedReceipts Money
	Lines                           int32
	Flows                           string
}

// ExportForm is a snapshot's export to a treasury channel: chosen from the
// channels the person may read, or typed by its id when they may read
// none; what was chosen, what is wrong with it and the API's refusal.
type ExportForm struct {
	Action, CSRF, Key string
	Channels          []Option // nil: the channel is typed
	Channel           string
	Error             i18n.Key
	Refusal           *Refusal
}

// CashSnapshot is a snapshot's page.
func CashSnapshot(s Shell, sp SnapshotPage) templ.Component { return Screen(s, snapshotDocument(sp)) }

// snapshotDocument fills the document.
func snapshotDocument(sp SnapshotPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashSnapshotsTitle), Href: CashSnapshotsPath}, {Label: ds.M(i18n.CashSnapshotTitle)}},
		Title:      ds.M(i18n.CashSnapshotTitle), Code: sp.Date.Format(time.DateOnly), Status: labelTag(sp.Kind, ds.Neutral),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashCompany), Value: ds.Code(sp.Company)},
			{Label: ds.M(i18n.CashSnapshotTakenAt), Value: ds.DateTime(sp.TakenAt)}, {Label: ds.M(i18n.CashTimeZone), Value: ds.Code(sp.TimeZone)}}}},
		Notice: doneOrRefused("snapshot-done", sp.Done, exportRefusal(sp.Export))}
	if sp.Exports != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CashExportsTitle), Href: sp.Exports, Attrs: templ.Attributes{"id": "snapshot-exports"}}
	}
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.CashSnapshotFacts), Body: ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.CashSnapshotName), Value: ds.Data(sp.Name)}, {Label: ds.M(i18n.CashSnapshotHorizon), Value: ds.Date(sp.Horizon)},
		{Label: ds.M(i18n.CashSnapshotDocumentLevel), Value: ds.Date(sp.DocumentLevel)},
		{Label: ds.M(i18n.CashSnapshotConfig), Value: number(sp.ConfigVersion)}}}},
		ds.Card{Title: ds.M(i18n.CashSnapshotCurrencies), Body: snapshotCurrencies(sp.Currencies)}}
	if sp.Export != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.CashExportTitle), Body: exportForm(*sp.Export)})
	}
	p.Body = ds.Group(cards...)
	return p
}

// exportRefusal is the export's refusal, nil without one.
func exportRefusal(f *ExportForm) *Refusal {
	if f == nil {
		return nil
	}
	return f.Refusal
}

// snapshotCurrencies are a snapshot's totals per currency; a row leads to
// its lines.
func snapshotCurrencies(currencies []SnapshotCurrency) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CashSnapshotCurrencies), Density: "compact", Empty: ds.Empty{Title: ds.M(i18n.CashSnapshotNoCurrency)},
		Columns: []ds.Column{reportCol(i18n.CashCurrency), reportNum(i18n.CashTotal), reportNum(i18n.CashBlockedPayables),
			reportNum(i18n.CashBlockedReceipts), reportNum(i18n.CashLines)}}
	for _, c := range currencies {
		t.Rows = append(t.Rows, ds.Row{Href: c.Flows, Cells: []templ.Component{ds.Code(c.Currency), money(c.Total), money(c.Blocked),
			money(c.BlockedReceipts), number(c.Lines)}})
	}
	return t
}

// exportForm sends the snapshot to a treasury channel: a real form
// posting the CSRF token and its own idempotency key.
func exportForm(f ExportForm) ds.ActionForm {
	channel := ds.Field{ID: "export-channel", Name: FieldConnector, Label: ds.M(i18n.CashExportChannel), Required: true, Value: f.Channel,
		Error: keyMsg(f.Error)}
	if f.Channels == nil {
		channel.Help, channel.Code = ds.M(i18n.CashExportChannelHelp), true
	} else {
		channel.Kind, channel.Options = ds.SelectField, []ds.Option{{Label: ds.M(i18n.CashExportChoose)}}
		for _, c := range f.Channels {
			channel.Options = append(channel.Options, ds.Option{Value: c.Value, Label: ds.Raw(c.Text), Selected: c.Value == f.Channel})
		}
	}
	return ds.ActionForm{ID: "export-form", Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Help: ds.M(i18n.CashExportHelp), Fields: []ds.Field{channel},
		Submit: ds.Button{Label: ds.M(i18n.CashExportSend), Kind: ds.Primary, Attrs: templ.Attributes{"id": "export-send"}}}
}

// SnapshotFlowFilters are the parameters of a snapshot's lines as the
// person chose them.
type SnapshotFlowFilters struct {
	CashLists
	Currency, Item, Source, From, To  string
	Unclassified                      bool
	CurrencyError, FromError, ToError i18n.Key
}

// SnapshotFlowsPage is the page of a snapshot's lines: the filters, and
// the lines or why there are none; Snapshot is the way back.
type SnapshotFlowsPage struct {
	Snapshot, Action string
	Date             time.Time
	Filters          SnapshotFlowFilters
	CashState
	Flows *SnapshotFlowList
}

// SnapshotFlowList is a page of a snapshot's lines with the API's total
// and count of every page's.
type SnapshotFlowList struct {
	Total Money
	Count int32
	Rows  []SnapshotFlowRow
	More  string
}

// SnapshotFlowRow is a line the snapshot kept: a document's flow, or a
// period's sum beyond the document level (End set, Flows the flows it
// sums).
type SnapshotFlowRow struct {
	Line              int32
	Date, End         time.Time
	Source, Certainty Label
	Late              bool
	Item, Bank        string
	Partner           string
	Document          Label
	Number            string
	Flows             int32
	Amount            Money
}

// CashSnapshotFlows are the lines a snapshot kept.
func CashSnapshotFlows(s Shell, fp SnapshotFlowsPage) templ.Component {
	return Screen(s, snapshotFlowsPage(fp))
}

// snapshotFlowFilters are the lines' parameters as a GET form.
func snapshotFlowFilters(action string, f SnapshotFlowFilters) ds.FilterBar {
	currency := reportField("snapflows-currency", FieldCurrency, i18n.CashCurrency, i18n.CashCurrencyHint, f.Currency, f.CurrencyError)
	currency = barCurrency(currency, f.Currencies, f.Currency, "")
	currency.Required = true
	item := reportField("snapflows-item", FieldItem, i18n.CashItem, "", f.Item, "")
	item.Code, item.Pick = true, inBar(cashChoice(f.Items, f.Item, i18n.CashEveryItem))
	return ds.FilterBar{Action: action, Fields: []ds.Field{currency, item,
		cashSelect("snapflows-source", FieldSource, i18n.CashSource, i18n.CashEverySource, cashSources, CashSources, f.Source),
		reportDate("snapflows-from", FieldFrom, i18n.CashFilterFrom, "", f.From, f.FromError),
		reportDate("snapflows-to", FieldTo, i18n.CashFilterTo, "", f.To, f.ToError),
		{Kind: ds.CheckboxField, ID: "snapflows-unclassified", Name: FieldUnclassified, Label: ds.M(i18n.CashFilterUnclassified), Checked: f.Unclassified}}}
}

// snapshotFlowsPage fills the list.
func snapshotFlowsPage(fp SnapshotFlowsPage) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CashSnapshotsTitle), Href: CashSnapshotsPath},
		{Label: ds.M(i18n.CashSnapshotTitle), Href: fp.Snapshot}, {Label: ds.M(i18n.CashSnapshotFlowsTitle)}}, Title: ds.M(i18n.CashSnapshotFlowsTitle),
		Sub: ds.M(i18n.CashSnapshotFlowsLead)}, Filters: snapshotFlowFilters(fp.Action, fp.Filters)}
	if m := fp.message(); m != nil {
		p.Notice = m
		return p
	}
	if fp.Flows == nil {
		p.Notice = ds.Empty{Title: ds.M(i18n.CashFlowsChoose), Body: ds.M(i18n.CashSnapshotFlowsChoose)}
		return p
	}
	l := *fp.Flows
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CashSnapshotDate), Value: ds.Date(fp.Date)}}}
	p.Filters.Summary = ds.M(i18n.CashLineCount, l.Count)
	t := reportTable(i18n.CashSnapshotFlowsTitle, i18n.CashFlowsEmpty, l.More, reportNum(i18n.CashLine), reportCol(i18n.CashDay),
		reportCol(i18n.CashSource), reportCol(i18n.CashCertainty), reportCol(i18n.CashItem), reportCol(i18n.CashBank), reportCol(i18n.CashPartner),
		reportCol(i18n.CashDocuments), reportNum(i18n.CashFlows), reportNum(i18n.CashAmount))
	for _, r := range l.Rows {
		day := templ.Component(ds.Date(r.Date))
		if !r.End.IsZero() {
			day = ds.M(i18n.CashDayRange, r.Date.Format(time.DateOnly), r.End.Format(time.DateOnly))
		}
		doc := none
		if r.Document != (Label{}) {
			doc = ds.Group(labelMsg(r.Document), ds.Value(" "), code(r.Number))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(r.Line), day, labelMsg(r.Source), cashFlowTags(r.Certainty, r.Late),
			code(r.Item), code(r.Bank), party(r.Partner), doc, number(r.Flows), money(r.Amount)}})
	}
	if len(l.Rows) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.CashLinesTotal), nil, nil, nil, nil, nil, nil, nil, nil, money(l.Total)}
	}
	p.Table = t
	return p
}

// cashFormCompany is a form's company, chosen from the companies the
// person sees, the one chosen marked.
func cashFormCompany(id string, companies []Option, chosen string) ds.Field {
	f := ds.Field{Kind: ds.SelectField, ID: id, Name: FieldCompany, Label: ds.M(i18n.CashCompany), Required: true,
		Options: []ds.Option{{Label: ds.M(i18n.CashChooseCompany)}}}
	for _, c := range companies {
		f.Options = append(f.Options, ds.Option{Value: c.Value, Label: ds.Raw(c.Text), Selected: c.Value == chosen})
	}
	return f
}

// CashSnapshotsFor is the snapshots' list with the query.
func CashSnapshotsFor(q url.Values) string { return listPath(CashSnapshotsPath, q) }
