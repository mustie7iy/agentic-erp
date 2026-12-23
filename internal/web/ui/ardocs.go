package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Receivables' documents without a screen until lane scrcoll (ADR-0063
// As built V005, V011; ADR-0049 As built, bad debt relief; ADR-0085):
// customer down payments, customer refunds and bad debt reliefs. Each is
// a list by company, the latest first as the API orders it, and a
// document's page with its facts, its lines and the person's decisions on
// it, each an action form; the handlers say which cell holds what, and
// the views draw them. Every amount is the API's, none added up here.

// The kinds of receivables document.
const (
	ArDownPayments = "down-payments"
	ArRefunds      = "refunds"
	ArReliefs      = "reliefs"
)

// The lists' addresses; a document's page is under its list.
const (
	CustomerDownPaymentsPath = "/customer-down-payments"
	CustomerRefundsPath      = "/customer-refunds"
	BadDebtReliefsPath       = "/bad-debt-reliefs"
)

// ArRequestRefund is the form that refunds a credit memo request's
// credit memo (refundCreditMemoRequest), linked from the refunds' list.
const ArRequestRefund = "request-refund"

// ArInvoiceEdit is the verb of a draft customer document's change, under
// its page (updateCustomerInvoice).
const ArInvoiceEdit = "edit"

// FieldArInvoiceID filters the bad debt reliefs by their invoice.
const FieldArInvoiceID = "customer_invoice_id"

// ArHidden is a hidden field of a list's filter.
func ArHidden(name, value string) ds.Hidden { return ds.Hidden{Name: name, Value: value} }

// ArLink is a link of a list to another of the area's screens, by kind.
type ArLink struct{ Kind string }

// arLinkOf is the link.
func arLinkOf(l ArLink) ds.Link {
	if l.Kind == ArRequestRefund {
		return ds.Link{Label: ds.M(i18n.ArDocRequestRefundLink), Href: CollNewPath(CollRequestRefund, nil), Standalone: true}
	}
	return ds.Link{Label: ds.M(arTextsOf[l.Kind].title), Href: arPaths[l.Kind], Standalone: true}
}

// arPaths are the kinds' lists.
var arPaths = map[string]string{ArDownPayments: CustomerDownPaymentsPath, ArRefunds: CustomerRefundsPath, ArReliefs: BadDebtReliefsPath}

// ArDocListPath is the kind's list with the query.
func ArDocListPath(kind string, q url.Values) string { return listPath(arPaths[kind], q) }

// ArDocPath is a document's page.
func ArDocPath(kind, id string) string { return arPaths[kind] + "/" + id }

// arTexts are what a kind's screens say.
type arTexts struct {
	title, lead, refused, empty, emptyBody, newLabel, record i18n.Key
	icon                                                     string
	columns                                                  []i18n.Key
}

// arTextsOf are the kinds' texts and columns, the amounts last.
var arTextsOf = map[string]arTexts{
	ArDownPayments: {i18n.ArDocDownPaymentsTitle, i18n.ArDocDownPaymentsLead, i18n.ArDocDownPaymentsRefused, i18n.ArDocDownPaymentsEmpty,
		i18n.ArDocDownPaymentsEmptyBody, i18n.ArDocDownPaymentsNew, i18n.ArDocDownPaymentTitle, "money-hand",
		[]i18n.Key{i18n.ArDocNumber, i18n.CollectionCustomer, i18n.ArDocDueDate, i18n.CollectionStatus, i18n.ArDocAmount, i18n.ArDocLeft}},
	ArRefunds: {i18n.ArDocRefundsTitle, i18n.ArDocRefundsLead, i18n.ArDocRefundsRefused, i18n.ArDocRefundsEmpty, i18n.ArDocRefundsEmptyBody,
		i18n.ArDocRefundsNew, i18n.ArDocRefundTitle, "receipt-money",
		[]i18n.Key{i18n.ArDocNumber, i18n.CollectionCustomer, i18n.ArDocRequestedOn, i18n.CollectionStatus, i18n.ArDocAmount}},
	ArReliefs: {i18n.ArDocReliefsTitle, i18n.ArDocReliefsLead, i18n.ArDocReliefsRefused, i18n.ArDocReliefsEmpty, i18n.ArDocReliefsEmptyBody, "",
		i18n.ArDocReliefTitle, "scales",
		[]i18n.Key{i18n.ArDocInvoice, i18n.CollectionCustomer, i18n.ArDocPostingDate, i18n.ArDocWrittenOff, i18n.ArDocTaxRecovered}},
}

// arNumeric are the columns of amounts, right-aligned.
var arNumeric = []i18n.Key{i18n.ArDocAmount, i18n.ArDocLeft, i18n.ArDocWrittenOff, i18n.ArDocTaxRecovered, i18n.ArDocTax, i18n.ArDocLocalAmount}

// ArCell is one value a list's row or a document's fact shows: an amount,
// a date, a code (linked when Href is set), a party, a status or a text;
// none of them: the dash.
type ArCell struct {
	Money  *Money
	Date   *time.Time
	Code   string
	Href   string
	Party  *PartyName
	Status *Label
	Text   string
}

// arCell draws the cell.
func arCell(c ArCell) templ.Component {
	switch {
	case c.Money != nil:
		return money(*c.Money)
	case c.Date != nil:
		return ds.Date(*c.Date)
	case c.Code != "":
		return codeLink(c.Code, c.Href)
	case c.Party != nil:
		return ds.Party{Name: c.Party.Name, Number: c.Party.Number, Href: c.Href}
	case c.Status != nil:
		return labelTag(*c.Status, arTone(c.Status.Raw))
	case c.Text != "":
		return ds.Data(c.Text)
	}
	return none
}

// arTone is a status's tone; its word says it.
func arTone(raw string) string {
	switch raw {
	case "requested":
		return ds.Warning
	case "received", "posted":
		return ds.Info
	case "cleared", "paid":
		return ds.Success
	default:
		return ds.Neutral
	}
}

// ArDocRow is one document of a list: its page and its cells in the
// kind's columns' order.
type ArDocRow struct {
	Path  string
	Cells []ArCell
}

// ArDocList is a list of one kind.
type ArDocList struct {
	Kind      string
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Hidden    []ds.Hidden // the list's other filters, kept by the company's
	Invalid   bool
	Refusal   *Refusal
	New       string
	Links     []ArLink // the area's other screens
	Rows      []ArDocRow
	More      string
}

// ArDocs is the list on the list template (ADR-0085).
func ArDocs(s Shell, l ArDocList) templ.Component {
	x := arTextsOf[l.Kind]
	list := statusList{Title: x.title, Lead: x.lead, TabsLabel: i18n.CollectionStatusNav, NewLabel: x.newLabel, RefusedTitle: x.refused,
		Path: arPaths[l.Kind], FilterID: "ar-" + l.Kind + "-company", New: l.New, Status: l.Status, Tabs: l.Tabs, Companies: l.Companies,
		Invalid: l.Invalid, Refusal: l.Refusal}
	p := list.page(func() ds.Table { return arTable(l, x) })
	p.Filters.Hidden = append(p.Filters.Hidden, l.Hidden...)
	p.Header.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.ArInvoiceNav), Href: ArInvoicesPath}, {Label: ds.M(x.title)}}
	if len(l.Links) > 0 {
		links := make([]templ.Component, 0, len(l.Links))
		for _, k := range l.Links {
			links = append(links, arLinkOf(k))
		}
		p.Toolbar = ds.Toolbar{Start: ds.Group(links...)}
	}
	return Screen(s, p)
}

// arTable is a page of documents, each linked to its page.
func arTable(l ArDocList, x arTexts) ds.Table {
	t := ds.Table{Caption: ds.M(x.title), Columns: columns(x.columns, arNumeric...),
		Empty:      ds.Empty{Icon: x.icon, Title: ds.M(x.empty), Body: ds.M(x.emptyBody)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		cells := make([]templ.Component, 0, len(r.Cells))
		for _, c := range r.Cells {
			cells = append(cells, arCell(c))
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: cells})
	}
	return t
}

// ArFact is one fact of a document.
type ArFact struct {
	Label i18n.Key
	Cell  ArCell
}

// ArLines are a document's lines: their caption, columns and rows.
type ArLines struct {
	Caption i18n.Key
	Columns []i18n.Key
	Rows    [][]ArCell
}

// ArField is one field of a decision's form: its kind (a ds field kind),
// name, label, help, value, an amount's currency, the options of a
// choice, and what is wrong with it.
type ArField struct {
	Kind     string
	Name     string
	Label    i18n.Key
	Help     i18n.Key
	Value    string
	Unit     string
	Options  []Option
	Optional bool
	Error    i18n.Key
}

// ArAction is one decision on a document: its form's id, address, ETag
// and key, its title, help and button, whether it cannot be undone
// (a danger) or is the page's primary, and its fields.
type ArAction struct {
	ID, Action, CSRF, ETag, Key string
	Title, Help, Button         i18n.Key
	Danger, Primary             bool
	Currency                    string // the document's, which an amount typed is in
	Fields                      []ArField
}

// ArDocPage is a document's page.
type ArDocPage struct {
	Kind        string
	Number      string
	Status      *Label
	Company     string
	CompanyName string
	Customer    PartyName
	CustomerTo  string // the customer's page, "" where the person has none
	Amount      Money
	Facts       []ArFact
	Lines       *ArLines
	Actions     []ArAction
	Done        i18n.Key
	Refusal     *Refusal
}

// ArDoc is a document on the document template (ADR-0085).
func ArDoc(s Shell, dp ArDocPage) templ.Component {
	x := arTextsOf[dp.Kind]
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(x.title), Href: arPaths[dp.Kind]}, {Label: ds.Raw(dp.Number)}},
		Title: ds.M(x.record), Code: dp.Number,
		Facts: ds.Facts{Items: []ds.Fact{
			{Label: ds.M(i18n.CollectionCompany), Value: named(dp.Company, dp.CompanyName)},
			{Label: ds.M(i18n.CollectionCustomer), Value: ds.Party{Name: dp.Customer.Name, Number: dp.Customer.Number, Href: dp.CustomerTo}},
			{Label: ds.M(i18n.ArDocAmount), Value: money(dp.Amount)},
		}}}
	if dp.Status != nil {
		header.Status = labelTag(*dp.Status, arTone(dp.Status.Raw))
	}
	var body []templ.Component
	if len(dp.Actions) > 0 {
		d := ds.Decisions{Label: ds.M(i18n.CollectionActionsTitle)}
		for _, a := range dp.Actions {
			d.Forms = append(d.Forms, arActionForm(a))
		}
		body = append(body, d)
	}
	facts := make([]ds.Fact, 0, len(dp.Facts))
	for _, f := range dp.Facts {
		facts = append(facts, ds.Fact{Label: ds.M(f.Label), Value: arCell(f.Cell)})
	}
	body = append(body, ds.Card{Title: ds.M(x.record), Body: ds.Facts{Rows: true, Items: facts}})
	page := ds.DocumentPage{Header: header, Notice: doneOrRefused("ar-done", dp.Done, dp.Refusal), Body: ds.Group(body...)}
	if dp.Lines != nil {
		page.Lines = arLines(*dp.Lines)
	}
	return Screen(s, page)
}

// arLines draws the lines.
func arLines(l ArLines) *ds.LineItems {
	t := ds.Table{Caption: ds.M(l.Caption), Columns: columns(l.Columns, arNumeric...), Density: "compact"}
	for _, row := range l.Rows {
		cells := make([]templ.Component, 0, len(row))
		for _, c := range row {
			cells = append(cells, arCell(c))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return &ds.LineItems{Table: t}
}

// arActionForm draws a decision's form.
func arActionForm(a ArAction) ds.ActionForm {
	fields := make([]ds.Field, 0, len(a.Fields))
	for i, f := range a.Fields {
		field := ds.Field{Kind: f.Kind, ID: a.ID + "-" + strconv.Itoa(i), Name: f.Name, Label: ds.M(f.Label), Value: f.Value, Unit: f.Unit,
			Optional: f.Optional, Required: !f.Optional}
		if f.Help != "" {
			field.Help = ds.M(f.Help)
		}
		if f.Kind == ds.SelectField {
			field.Options = append([]ds.Option{{Value: "", Label: ds.M(i18n.CollectionChoose)}}, collOptions(f.Options, f.Value)...)
		}
		fields = append(fields, msgError(field, f.Error))
	}
	kind := ""
	switch {
	case a.Danger:
		kind = ds.DangerKind
	case a.Primary:
		kind = ds.Primary
	}
	hidden := sentHidden(a.ETag, a.Key)
	if a.Currency != "" {
		hidden = append(hidden, ds.Hidden{Name: FieldCurrency, Value: a.Currency})
	}
	return ds.ActionForm{ID: a.ID, Action: a.Action, CSRF: a.CSRF, Title: ds.M(a.Title), Help: ds.M(a.Help), Hidden: hidden,
		Fields: fields, Submit: ds.Button{Label: ds.M(a.Button), Kind: kind, Submit: true, Attrs: templ.Attributes{"id": a.ID + "-button"}}}
}
