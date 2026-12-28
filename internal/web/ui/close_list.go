package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Periods is the posting periods of a company and ledger in a fiscal
// year (ADR-0052 §2, T73i), each linked to its page, and the way to the
// company's revaluation. It is the worked example of the list template
// (ds.ListPage, README.md): the header, the filters as a plain GET form,
// so a year's periods are an address to keep or share, and the table.
func Periods(s Shell, l PeriodList) templ.Component {
	return Screen(s, periodsPage(l))
}

// periodsPage fills the list.
func periodsPage(l PeriodList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.CloseTitle), Sub: ds.M(i18n.CloseLead)},
		Filters: periodFilters(l.Filters),
	}
	if l.Revalue != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CloseRevalue), Href: l.Revalue}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.PeriodsRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = periodsTable(l)
	}
	return p
}

// periodFilters are the list's choice of company, ledger and year (one
// of the company's fiscal years); a choice that could not be listed is
// not offered.
func periodFilters(f PeriodFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: ClosePath}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "periods-company", Name: FieldCompany,
			Label: ds.M(i18n.FilterCompany), Options: options(f.Companies)})
	}
	if f.Ledgers != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "periods-ledger", Name: FieldLedger,
			Label: ds.M(i18n.PeriodLedger), Options: options(f.Ledgers)})
	}
	year := ds.Field{ID: "periods-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.PeriodYearHint), Value: f.Year,
		Attrs: templ.Attributes{"inputmode": "numeric"}}
	if f.YearError != "" {
		year.Error = ds.M(f.YearError)
	}
	bar.Fields = append(bar.Fields, filtered(year, f.Years.Choose(f.Year, false, "#periods-company")))
	return bar
}

// options are a select's choices: names as the API gives them.
func options(in []Option) []ds.Option {
	out := make([]ds.Option, 0, len(in))
	for _, o := range in {
		out = append(out, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Selected})
	}
	return out
}

// periodsTable is a year's periods, a page at a time.
func periodsTable(l PeriodList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.PeriodsCaption),
		Columns: []ds.Column{{Label: ds.M(i18n.PeriodNumber)}, {Label: ds.M(i18n.PeriodStart)}, {Label: ds.M(i18n.PeriodEnd)},
			{Label: ds.M(i18n.PeriodStatus)}, {Label: ds.M(i18n.PeriodUpdatedBy)}, {Label: ds.M(i18n.PeriodUpdatedAt)}},
		Empty:      ds.Empty{Icon: "calendar-month", Title: ds.M(i18n.PeriodsEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	// The day of the last change alone, in UTC, as the period's own page
	// shows it: no screen states a time's zone yet, and a time without one
	// would be read as the company's.
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.M(i18n.PeriodHeading, r.Period, yearText(r.Year)),
			ds.Date(r.Start), ds.Date(r.End), periodState(r),
			principal(r.UpdatedBy), ds.Date(r.UpdatedAt.UTC()),
		}})
	}
	return t
}

// periodState is a period's state in words: its status, a special period
// and an unlock that waits for approval said beside it.
func periodState(r PeriodRow) templ.Component {
	state := []templ.Component{ds.Tag{Label: labelMsg(r.Status), Tone: periodTone(r.Status)}}
	if r.Special {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.PeriodSpecial)})
	}
	if r.UnlockPending {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.PeriodUnlockPendingTag), Tone: ds.Warning})
	}
	return ds.Group(state...)
}

// periodTone is the tone of a period's status; the word says it.
func periodTone(l Label) string {
	switch l.Key {
	case i18n.PeriodStatusOpen:
		return ds.Success
	case i18n.PeriodStatusClosed:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// labelMsg is an open enumeration's value as a text: the catalog's name
// for it, or the value as it is.
func labelMsg(l Label) ds.Msg {
	if l.Key == "" {
		return ds.Raw(l.Raw)
	}
	return ds.M(l.Key)
}

// RefusalMessage is the API's refusal as a message of the design system
// (ADR-0052 §8), for a screen built from it: the code's message in the
// person's language, or the API's own title for a code the catalog does
// not hold; the permissions a segregation-of-duties rule bars; and the
// code and trace id for support. The figures and issues an invoice's
// refusal carries are added by invoiceRefusal (invoice_list.go).
func RefusalMessage(r Refusal) ds.Message {
	body := []templ.Component{ds.M(i18n.RefusalOther, r.Fallback)}
	if r.Message != "" {
		body[0] = ds.M(r.Message)
	}
	if len(r.Barred) > 0 {
		body = append(body, ds.Value(" "), ds.M(i18n.RefusalBarred))
		for _, p := range r.Barred {
			body = append(body, ds.Value(" "), ds.Code(p))
		}
	}
	facts := ds.Facts{Rows: true}
	if r.Code != "" {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.RefusalCode), Value: ds.Code(r.Code)})
	}
	if r.Trace != "" {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.RefusalTrace), Value: ds.Code(r.Trace)})
	}
	if len(facts.Items) > 0 {
		body = append(body, facts)
	}
	return ds.Message{Tone: ds.Danger, ID: refusalID(r), Title: ds.M(r.Title), Body: ds.Group(body...)}
}
