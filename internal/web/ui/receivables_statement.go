package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ReceivableStatementFilters are the statement's filters as the address
// holds them: the company, the customer (its number, or its id from a
// link) and the period.
type ReceivableStatementFilters struct {
	Companies     []Option // nil: the companies could not be listed
	Customer      string
	CustomerError i18n.Key
	From, To      string
	FromError     i18n.Key
	ToError       i18n.Key
}

// ReceivableBalance is a statement's balances in one document currency,
// each beside its figure in the company's currency, as the API returned
// them.
type ReceivableBalance struct {
	Currency                                  string
	Opening, Debits, Credits, Closing         Money
	OpeningLC, DebitsLC, CreditsLC, ClosingLC Money
	Lines                                     int64
}

// ReceivableLine is a line of the statement: a customer line posted in the
// period, or what a clearing across currencies settled (Kind); its entry
// by number, linked when the person may read entries; still open on the
// period's last day with its due date, or the clearing that closed it.
type ReceivableLine struct {
	Kind           Label
	Item           bool // a customer line, not a clearing's
	Posting        time.Time
	Type           string
	Number, Entry  string
	Reference      string
	SpecialGL      string
	Amount         Money
	AmountLC       Money
	Open           bool
	Due            *time.Time
	ClearedOn      *time.Time
	ClearingNumber string
	ClearingEntry  string
}

// ReceivableStatement is the statement the API returned: its company and
// customer (linked to the customer's page when the person may read it),
// its period, its balances per currency and a page of its lines.
type ReceivableStatement struct {
	CompanyCode, CompanyName string
	Currency                 string
	CustomerNumber           string
	CustomerName             string
	CustomerPage             string
	From, To                 time.Time
	Balances                 []ReceivableBalance
	Lines                    []ReceivableLine
}

// ReceivableStatementPage is the statement's page: its filters, and the
// statement, or why there is none (no customer chosen yet among them).
type ReceivableStatementPage struct {
	Filters    ReceivableStatementFilters
	Statement  *ReceivableStatement
	More       string
	NoCustomer bool
	NoCompany  bool
	Invalid    bool
	Refusal    *Refusal
}

// ReceivablesStatement is a customer's account statement over a period
// (getCustomerAccountStatement, T75p).
func ReceivablesStatement(s Shell, sp ReceivableStatementPage) templ.Component {
	return Screen(s, receivablesStatementPage(sp))
}

// receivablesStatementPage fills the list: the customer, company and
// period in the header, the balances per currency above the lines, and a
// page of the lines.
func receivablesStatementPage(sp ReceivableStatementPage) ds.ListPage {
	p := ds.ListPage{Header: receivablesHeader(i18n.ReceivableStatementTitle, i18n.ReceivableStatementLead),
		Filters: receivableStatementFilters(sp.Filters)}
	if st := receivableState(sp.NoCompany, sp.Invalid, sp.Refusal); st != nil {
		p.Notice = st
		return p
	}
	if sp.NoCustomer {
		p.Notice = ds.Empty{Icon: "person", Title: ds.M(i18n.ReceivableChooseCustomer), Body: ds.M(i18n.ReceivableChooseCustomerBody)}
		return p
	}
	st := sp.Statement
	if st == nil { // a filter's own error says why
		return p
	}
	customer := ds.Group(ds.Code(st.CustomerNumber), ds.Value(" "), ds.Data(st.CustomerName))
	if st.CustomerPage != "" {
		customer = ds.Group(ds.Link{Label: ds.Raw(st.CustomerNumber), Href: st.CustomerPage, Code: true}, ds.Value(" "), ds.Data(st.CustomerName))
	}
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ReceivableCustomer), Value: customer},
		{Label: ds.M(i18n.FilterCompany), Value: receivableCompany(st.CompanyCode, st.CompanyName)},
		{Label: ds.M(i18n.ReceivablePeriod), Value: ds.Group(ds.Date(st.From), ds.Value(" "), ds.M(i18n.ReceivableUntil), ds.Value(" "), ds.Date(st.To))},
		{Label: ds.M(i18n.ReceivableCurrency), Value: ds.Code(st.Currency)}}}
	p.Notice = receivableBalances(*st)
	p.Table = receivableLinesTable(st.Lines, sp.More)
	return p
}

// receivableStatementFilters are the statement's filters.
func receivableStatementFilters(f ReceivableStatementFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ReceivablesStatementPath}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, reportSelect("statement-company", FieldCompany, i18n.FilterCompany, f.Companies, ""))
	}
	bar.Fields = append(bar.Fields,
		reportField("statement-customer", ReceivablesCustomer, i18n.ReceivableCustomer, i18n.ReceivableCustomerHint, f.Customer, f.CustomerError),
		reportDate("statement-from", FieldFrom, i18n.ReceivableFrom, i18n.FilterDateHint, f.From, f.FromError),
		reportDate("statement-to", FieldTo, i18n.ReceivableTo, i18n.FilterDateHint, f.To, f.ToError))
	return bar
}

// receivableBalances are the statement's balances, a card per document
// currency: what was open the day before the period, its debits and
// credits, and what is open on its last day, each beside its figure in the
// company's currency; a customer without items says so.
func receivableBalances(st ReceivableStatement) templ.Component {
	if len(st.Balances) == 0 {
		return ds.Empty{Title: ds.M(i18n.ReceivableNoBalances)}
	}
	cards := make([]templ.Component, 0, len(st.Balances))
	for _, b := range st.Balances {
		t := ds.Table{Caption: ds.M(i18n.ReceivableBalancesIn, b.Currency), Density: "compact", Columns: []ds.Column{reportCol(i18n.ReceivableBalance),
			{Label: ds.M(i18n.ReceivableInCurrency, b.Currency), Numeric: true}, {Label: ds.M(i18n.ReceivableInCompanyCurrency, st.Currency), Numeric: true}}}
		for _, r := range []struct {
			label   i18n.Key
			doc, lc Money
		}{{i18n.ReceivableOpening, b.Opening, b.OpeningLC}, {i18n.ReceivableDebits, b.Debits, b.DebitsLC},
			{i18n.ReceivableReductions, b.Credits, b.CreditsLC}, {i18n.ReceivableClosing, b.Closing, b.ClosingLC}} {
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.M(r.label), money(r.doc), money(r.lc)}})
		}
		cards = append(cards, ds.Card{Title: ds.M(i18n.ReceivableBalancesIn, b.Currency), Aside: ds.M(i18n.ReceivableLineCount, b.Lines), Body: t})
	}
	return ds.Group(cards...)
}

// receivableLinesTable is a page of the statement's lines in posting order.
func receivableLinesTable(lines []ReceivableLine, more string) ds.Table {
	t := reportTable(i18n.ReceivableLinesTitle, i18n.ReceivableLinesEmpty, more,
		reportCol(i18n.ReceivablePosting), reportCol(i18n.ReceivableDocument), reportCol(i18n.ReceivableType), reportCol(i18n.ReceivableReference),
		reportNum(i18n.ReceivableAmount), reportNum(i18n.ReceivableAmountLC), reportCol(i18n.ReceivableState))
	for _, l := range lines {
		document := code(l.Number)
		if l.Entry != "" {
			document = reportEntry(l.Number, l.Entry)
		}
		kind := []templ.Component{ds.Code(l.Type)}
		if l.SpecialGL != "" {
			kind = append(kind, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ReceivableSpecialGL, l.SpecialGL), Small: true})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(l.Posting), document, ds.Group(kind...), ds.Data(l.Reference), money(l.Amount),
			money(l.AmountLC), receivableLineState(l)}})
	}
	return t
}

// receivableLineState is where a line stands on the period's last day: open
// and when it is due, cleared on a day by an entry, closed without a
// clearing (by a reversal), or a clearing's own line.
func receivableLineState(l ReceivableLine) templ.Component {
	switch {
	case !l.Item:
		return labelTag(l.Kind, ds.Info)
	case l.Open && l.Due != nil:
		return ds.Group(ds.Tag{Label: ds.M(i18n.ReceivableOpen), Tone: ds.Warning}, ds.Value(" "), ds.M(i18n.ReceivableDue), ds.Value(" "), ds.Date(*l.Due))
	case l.Open:
		return ds.Tag{Label: ds.M(i18n.ReceivableOpen), Tone: ds.Warning}
	case l.ClearedOn != nil:
		by := code(l.ClearingNumber)
		if l.ClearingEntry != "" {
			by = reportEntry(l.ClearingNumber, l.ClearingEntry)
		}
		return ds.Group(ds.Tag{Label: ds.M(i18n.ReceivableCleared), Tone: ds.Success}, ds.Value(" "), ds.Date(*l.ClearedOn), ds.Value(" "), by)
	}
	return ds.Tag{Label: ds.M(i18n.ReceivableClosed)}
}
