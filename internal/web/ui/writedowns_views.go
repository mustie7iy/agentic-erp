package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NRVs is the net realisable values' list (listNetRealizableValues):
// each value per its valuation's price unit, in the company's currency,
// filtered by key date and company. A value is entered from its
// valuation's page, so the list has no primary action.
func NRVs(s Shell, l NRVList, done bool) templ.Component { return Screen(s, nrvsPage(l, done)) }

// nrvsPage fills the list: the notice of a value just entered, and a
// filter that is not valid or the API's refusal in the table's place.
func nrvsPage(l NRVList, done bool) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.NRVTitle), Sub: ds.M(i18n.NRVLead),
		Actions: ds.Button{Label: ds.M(i18n.WriteDownTitle), Href: WriteDownsPath}},
		Filters: keyDateFilters(NRVPath, "nrv", l.KeyDate, l.KeyDateError, l.Companies)}
	var notices []templ.Component
	if done {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "nrv-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(i18n.NRVDone)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.NRVRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	case l.KeyDateError == "":
		p.Table = nrvTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// keyDateFilters are a list's key date and company, a plain GET form;
// the companies are offered only when they could be listed.
func keyDateFilters(action, id, keyDate string, keyDateError i18n.Key, companies []Option) ds.FilterBar {
	bar := ds.FilterBar{Action: action, Clear: action, Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: id + "-key-date", Name: FieldKeyDate,
		Label: ds.M(i18n.NRVKeyDate), Value: keyDate}, keyDateError)}}
	if companies != nil {
		bar.Fields = append(bar.Fields, companyChoice(id+"-company", companies))
	}
	return bar
}

// nrvTable is a page of values, each leading to its valuation.
func nrvTable(l NRVList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NRVTitle),
		Columns: columns([]i18n.Key{i18n.ValuationMaterial, i18n.ValuationDescription, i18n.ValuationPlant, i18n.ValuationCompany, i18n.NRVKeyDate,
			i18n.NRVValue, i18n.ValuationPer}, i18n.NRVValue, i18n.ValuationPer),
		Empty:      ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.NRVEmpty), Body: ds.M(i18n.NRVEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Valuation, Cells: []templ.Component{code(r.Material), ds.Data(r.Description), code(r.Plant),
			code(r.Company), ds.Date(r.KeyDate), money(r.Price), number(r.PriceUnit)}})
	}
	return t
}

// NewNRV is the form that enters a valuation's net realisable value for
// a key date (loadNetRealizableValues): the valuation's facts above it,
// the value per its price unit in its company's currency.
func NewNRV(s Shell, f NRVForm) templ.Component { return Screen(s, newNRVPage(f)) }

// newNRVPage fills the page, under the values in the breadcrumb.
func newNRVPage(f NRVForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.NRVNewTitle), Sub: ds.M(i18n.NRVNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NRVTitle), Href: NRVPath}, {Label: ds.M(i18n.NRVNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.NRVBarredTitle, i18n.NRVBarred)
	}
	header.Facts = ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.ValuationMaterial), Value: ds.Group(codeLink(f.Material, f.ValuationPath), ds.Value(" "), ds.Data(f.Description))},
		{Label: ds.M(i18n.ValuationPlant), Value: code(f.Plant)},
		{Label: ds.M(i18n.ValuationCompany), Value: code(f.Company)},
		{Label: ds.M(i18n.ValuationPriceLabel), Value: money(f.Price)},
		{Label: ds.M(i18n.ValuationPer), Value: ds.Group(number(f.PriceUnit), ds.Value(" "), code(f.Unit))},
	}}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.DateField, ID: "nrv-key-date", Name: FieldKeyDate, Label: ds.M(i18n.NRVKeyDate), Value: f.KeyDate, Required: true},
			f.KeyDateError),
		msgError(ds.Field{Kind: ds.AmountField, ID: "nrv-price", Name: FieldNRVPrice, Label: ds.M(i18n.NRVValue), Help: ds.M(i18n.NRVValueHint),
			Unit: f.Price.Currency, Value: f.Value, Required: true}, f.ValueError),
	}
	form := ds.Form{ID: "nrv-form", Action: NewNRVPath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldValuation, Value: f.Valuation}},
		Sections: []ds.Section{{Fields: fields}},
		Actions:  formActions(i18n.NRVSave, "nrv-save", i18n.NRVBack, NRVPath)}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// WriteDowns is the write-down runs' list (listNetRealizableValueRuns),
// the latest first, with the form that computes one above it for a
// person who may.
func WriteDowns(s Shell, l WriteDownList) templ.Component { return Screen(s, writeDownsPage(l)) }

// writeDownsPage fills the list: the computation's form and its refusal
// are its notices.
func writeDownsPage(l WriteDownList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.WriteDownTitle), Sub: ds.M(i18n.WriteDownLead),
		Actions: ds.Button{Label: ds.M(i18n.NRVTitle), Href: NRVPath}},
		Filters: keyDateFilters(WriteDownsPath, "write-downs", l.KeyDate, l.KeyDateError, l.Companies)}
	var notices []templ.Component
	if l.ComputeRefusal != nil {
		notices = append(notices, RefusalMessage(*l.ComputeRefusal))
	}
	if l.Compute != nil {
		notices = append(notices, ds.Card{Body: writeDownComputeForm(*l.Compute)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.WriteDownRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	case l.KeyDateError == "":
		p.Table = writeDownsTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// writeDownComputeForm computes a run (runComputeForm).
func writeDownComputeForm(f WriteDownCompute) ds.Form {
	return runComputeForm(f, computeWords{id: "write-down-compute", action: NewWriteDownPath, company: i18n.ValuationCompany, keyDate: i18n.NRVKeyDate,
		title: i18n.WriteDownComputeTitle, lead: i18n.WriteDownComputeLead, submit: i18n.WriteDownComputeSubmit})
}

// computeWords are a run list's computation form's id, address and words.
type computeWords struct {
	id, action                            string
	company, keyDate, title, lead, submit i18n.Key
}

// runComputeForm computes a run: the company and the key date, posted
// with the CSRF token and the form's own key; its fields' ids and its
// button's are the form's with "-company", "-key-date" and "-button".
// Its button is the list's primary action.
func runComputeForm(f WriteDownCompute, c computeWords) ds.Form {
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: c.id + "-company", Name: FieldCompany, Label: ds.M(c.company), Options: options(f.Companies),
			Required: true}, f.CompanyError),
		msgError(ds.Field{Kind: ds.DateField, ID: c.id + "-key-date", Name: FieldKeyDate, Label: ds.M(c.keyDate), Value: f.KeyDate, Required: true},
			f.KeyDateError),
	}
	return ds.Form{ID: c.id, Action: c.action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(c.title), Help: ds.M(c.lead), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(c.submit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": c.id + "-button"}}}
}

// writeDownColumns are the list's caption, empty state and columns.
var writeDownColumns = runsWords{caption: i18n.WriteDownTitle, empty: i18n.WriteDownEmpty, hint: i18n.WriteDownEmptyHint,
	labels: []i18n.Key{i18n.ValuationCompany, i18n.NRVKeyDate, i18n.WriteDownStatus, i18n.WriteDownCarrying, i18n.WriteDownAmount,
		i18n.WriteDownLines, i18n.WriteDownWrittenDown, i18n.WriteDownComputedAt},
	numeric: []i18n.Key{i18n.WriteDownCarrying, i18n.WriteDownAmount, i18n.WriteDownLines, i18n.WriteDownWrittenDown}}

// writeDownsTable is a page of runs, each leading to its page.
func writeDownsTable(l WriteDownList) ds.Table {
	t := runListTable(writeDownColumns, l.More)
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, runListRow(r.Path, r.Company, r.KeyDate, writeDownStatus(r.Status), r.CreatedAt, money(r.Carrying), money(r.WriteDown),
			number(r.Lines), number(r.WrittenDown)))
	}
	return t
}

// runsWords are a run list's caption, empty state and columns (those
// named numeric right-aligned).
type runsWords struct {
	caption, empty, hint i18n.Key
	labels, numeric      []i18n.Key
}

// runListTable is a run list's table without its rows, more its next
// page.
func runListTable(w runsWords, more string) ds.Table {
	return ds.Table{Caption: ds.M(w.caption), Columns: columns(w.labels, w.numeric...),
		Empty: ds.Empty{Icon: "money-calculator", Title: ds.M(w.empty), Body: ds.M(w.hint)}, Pagination: ds.Pagination{Next: more}}
}

// runListRow is a run of a list leading to its page: its company, key date
// and status, its figures, and when it was computed.
func runListRow(path, company string, keyDate time.Time, status ds.Tag, at time.Time, figures ...templ.Component) ds.Row {
	cells := append([]templ.Component{code(company), ds.Date(keyDate), status}, figures...)
	return ds.Row{Href: path, Cells: append(cells, ds.DateTime(at))}
}

// writeDownStatus is a run's status in its words: posted is the
// allowance in force.
func writeDownStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.WriteDownStatusPosted:
		return labelTag(l, ds.Success)
	case i18n.WriteDownStatusComputed:
		return labelTag(l, ds.Info)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// writeDownEntry is a journal entry's number in its year, linked where
// the person may open it; the dash for none.
func writeDownEntry(e *WriteDownEntry) templ.Component {
	if e == nil {
		return none
	}
	return ds.Group(codeLink(e.Number, e.Path), ds.Value(" "), ds.M(i18n.ValuationEntryYear, strconv.FormatInt(int64(e.Year), 10)))
}
