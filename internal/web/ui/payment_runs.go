package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Runs is the payment runs' list (ADR-0052 §2, T73f) on the list template
// (ADR-0085): the runs by status as tabs, filtered by company and number
// in a plain GET form, each linked to its page, and above them the
// proposal of a run for a person who may propose.
func Runs(s Shell, l RunList) templ.Component {
	return Screen(s, runsPage(l))
}

// runsPage fills the list: the proposal and the refusals are its notices.
func runsPage(l RunList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.PaymentsTitle), Sub: ds.M(i18n.PaymentsLead), Tabs: runTabs(l.Tabs)},
		Filters: runFilters(l.Filters),
	}
	var notices []templ.Component
	if l.ProposeRefusal != nil {
		notices = append(notices, RefusalMessage(*l.ProposeRefusal))
	}
	if l.Propose != nil {
		notices = append(notices, ds.Card{Body: proposeFormView(*l.Propose)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.PaymentsRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = runsTable(l)
	}
	p.Notice = ds.Group(notices...)
	return p
}

// runTabs are the run statuses as tabs, each a link keeping the other
// filters.
func runTabs(tabs []StatusTab) ds.Tabs {
	out := ds.Tabs{Label: ds.M(i18n.PaymentsStatusNav)}
	for _, t := range tabs {
		out.Items = append(out.Items, ds.Tab{Label: ds.M(t.Label), Href: t.Path, Current: t.Current})
	}
	return out
}

// runFilters are the list's filters, a plain GET form keeping the status,
// so a filtered list is an address to keep or share. The companies are
// not offered when they could not be listed.
func runFilters(f RunFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: PaymentsPath, Hidden: []ds.Hidden{{Name: "status", Value: f.Status}}, Clear: RunsPath(statusOnly(f.Status))}
	if f.Companies != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: append(all, options(f.Companies)...)})
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "filter-number", Name: "document_number", Label: ds.M(i18n.FilterNumber),
		Help: ds.M(i18n.PaymentsNumberHint), Value: f.Number, Code: true})
	return bar
}

// runsTable is a page of runs, the newest payment date first.
func runsTable(l RunList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.PaymentsListLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.FilterNumber)}, {Label: ds.M(i18n.RunStatus)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.RunBank)},
			{Label: ds.M(i18n.RunDate)}, {Label: ds.M(i18n.RunDueBy)}, {Label: ds.M(i18n.RunTotal), Numeric: true}, {Label: ds.M(i18n.RunProposedBy)}},
		Empty:      ds.Empty{Icon: "payment", Title: ds.M(i18n.PaymentsEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), payTag(r.Status, runTone(r.Status)), payData(r.Company), runBank(r.Bank),
			ds.Date(r.RunDate), ds.Date(r.DueBy), payMoney(r.Total), payName(r.ProposedBy),
		}})
	}
	return t
}

// runBank is a run's house bank by its code, or that the suppliers'
// payment methods choose one per payment.
func runBank(code string) templ.Component {
	if code == "" {
		return ds.M(i18n.RunBankByMethod)
	}
	return ds.Code(code)
}

// proposeFormView proposes a run: the company, a house bank or none, the
// run's currency, the payment date and the due date, posted with the
// CSRF token and a fresh idempotency key. Its button is the list's
// primary action.
func proposeFormView(f ProposeForm) ds.Form {
	fields := []ds.Field{msgError(ds.Field{Kind: ds.SelectField, ID: "propose-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany),
		Options: options(f.Companies), Required: true}, f.CompanyError)}
	if f.Banks != nil {
		none := []ds.Option{{Value: "", Label: ds.M(i18n.ProposeBankAny)}}
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "propose-bank", Name: FieldHouseBank, Label: ds.M(i18n.ProposeBank),
			Options: append(none, options(f.Banks)...)})
	}
	fields = append(fields,
		msgError(ds.Field{ID: "propose-currency", Name: FieldCurrency, Label: ds.M(i18n.ProposeCurrency), Help: ds.M(i18n.ProposeCurrencyHint),
			Value: f.Currency, Code: true}, f.CurrencyError),
		msgError(ds.Field{Kind: ds.DateField, ID: "propose-rundate", Name: FieldRunDate, Label: ds.M(i18n.ProposeRunDate), Help: ds.M(i18n.FilterDateHint),
			Value: f.RunDate, Required: true}, f.RunDateError),
		msgError(ds.Field{Kind: ds.DateField, ID: "propose-dueby", Name: FieldDueBy, Label: ds.M(i18n.ProposeDueBy), Help: ds.M(i18n.FilterDateHint),
			Value: f.DueBy, Required: true}, f.DueByError))
	return ds.Form{Action: ProposePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ProposeTitle), Help: ds.M(i18n.ProposeLead), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(i18n.ProposeSubmit), Kind: ds.Primary, Submit: true}}
}

// msgError is the field with what is wrong with it, "" for nothing.
func msgError(f ds.Field, err i18n.Key) ds.Field {
	if err != "" {
		f.Error = ds.M(err)
	}
	return f
}
