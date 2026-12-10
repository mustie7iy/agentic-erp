package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Statements is the bank statements' list (ADR-0052 §2, T73g), a list of
// the design system (ADR-0085): the statements by status (the header's
// tabs), company and house bank (the filters), a gap said where a
// statement does not follow the one before it; above the list, the
// upload of a bank's file for a person who may import and the house
// banks with their reports.
func Statements(s Shell, l StatementList) templ.Component {
	return Screen(s, statementsPage(l))
}

// statementsPage fills the list.
func statementsPage(l StatementList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.BankTitle), Sub: ds.M(i18n.BankLead), Tabs: statusTabs(i18n.BankStatusNav, l.Tabs)},
		Filters: bankFilters(l.Filter),
	}
	above := statementNotices(l)
	switch {
	case l.Invalid:
		above = append(above, ds.Message{Tone: ds.Danger, ID: "bank-invalid", Title: ds.M(i18n.BankRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		above = append(above, RefusalMessage(*l.Refusal))
	default:
		p.Table = statementsTable(l)
	}
	if l.Upload != nil {
		above = append(above, ds.Card{Body: uploadForm(*l.Upload)})
	}
	if len(l.Banks) > 0 {
		above = append(above, ds.Card{Title: ds.M(i18n.BankHouseBanks), Body: houseBanksTable(l.Banks)})
	}
	p.Notice = ds.Group(above...)
	return p
}

// statementNotices say what was just imported, why an import was
// refused, and what a gap means when the page lists one.
func statementNotices(l StatementList) []templ.Component {
	var out []templ.Component
	if l.Done != "" {
		out = append(out, ds.Message{Tone: ds.Success, ID: "bank-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(l.Done)})
	}
	if l.UploadRefusal != nil {
		out = append(out, RefusalMessage(*l.UploadRefusal))
	}
	for _, r := range l.Rows {
		if r.Gap {
			return append(out, ds.Message{Tone: ds.Warning, ID: "bank-gap", Body: ds.M(i18n.BankGapNotice)})
		}
	}
	return out
}

// statusTabs are a list's statuses as the header's tabs, each a link
// keeping the other filters.
func statusTabs(label i18n.Key, tabs []StatusTab) ds.Tabs {
	out := ds.Tabs{Label: ds.M(label)}
	for _, t := range tabs {
		out.Items = append(out.Items, ds.Tab{Label: ds.M(t.Label), Href: t.Path, Current: t.Current})
	}
	return out
}

// bankFilters are the list's company (T73i2) and house bank, a plain GET
// form that keeps the status; a choice that could not be listed is not
// offered.
func bankFilters(f BankFilter) ds.FilterBar {
	bar := ds.FilterBar{Action: BankPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: withEvery(i18n.FilterCompanyAll, options(f.Companies))})
	}
	if f.Banks != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "filter-bank", Name: FieldHouseBank, Label: ds.M(i18n.BankFilterBank),
			Options: withEvery(i18n.BankFilterAll, options(f.Banks))})
	}
	return bar
}

// withEvery are a filter's choices after the one that chooses none.
func withEvery(every i18n.Key, choices []ds.Option) []ds.Option {
	return append([]ds.Option{{Label: ds.M(every)}}, choices...)
}

// statementsTable is a page of statements. A statement's reference and
// number are the bank's: codes, never translated.
func statementsTable(l StatementList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.BankListLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.StatementTitle)}, {Label: ds.M(i18n.StatementStatus)}, {Label: ds.M(i18n.StatementBank)},
			{Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.StatementSequence)}, {Label: ds.M(i18n.StatementOpening), Numeric: true},
			{Label: ds.M(i18n.StatementClosing), Numeric: true}, {Label: ds.M(i18n.StatementLineCount), Numeric: true},
			{Label: ds.M(i18n.BankItsReport), Hidden: true}},
		Empty:      ds.Empty{Icon: "building-bank", Title: ds.M(i18n.BankEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Ref), statementTag(r.Status), ds.Code(headerBank(r.Bank, r.Account)), party(r.Company), code(r.Sequence),
			balanceOn(r.Opening, r.OpeningDay), balanceOn(r.Closing, r.ClosingDay), number(r.Lines),
			ds.Link{Label: ds.M(i18n.BankItsReport), Href: r.BankReport},
		}})
	}
	return t
}

// houseBanksTable are the house banks: code, masked account and
// currency, the company, and the way to each bank's statements and its
// reconciliation report.
func houseBanksTable(banks []HouseBank) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.BankHouseBanks),
		Columns: []ds.Column{{Label: ds.M(i18n.StatementBank)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.BankItsStatements), Hidden: true},
			{Label: ds.M(i18n.BankItsReport), Hidden: true}},
	}
	for _, b := range banks {
		bank := []templ.Component{ds.Code(bankText(b)), ds.Value(" "), ds.Code(b.Currency)}
		if b.Inactive {
			bank = append(bank, ds.Value(" "), ds.Tag{Label: ds.M(i18n.BankInactive)})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Group(bank...), party(b.Company),
			ds.Link{Label: ds.M(i18n.BankItsStatements), Href: b.Statements}, ds.Link{Label: ds.M(i18n.BankItsReport), Href: b.Report}}})
	}
	return t
}

// uploadForm imports a bank's statement file: the house bank, the file's
// format and the file, posted as a multipart form with the CSRF token
// and a fresh idempotency key. Its button is the page's primary action.
func uploadForm(f UploadForm) ds.Form {
	formats := make([]ds.Option, 0, len(UploadFormats))
	for _, o := range UploadFormats {
		formats = append(formats, ds.Option{Value: o.Value, Label: ds.M(formatText[o.Value]), Selected: o.Value == f.Format})
	}
	form := ds.Form{
		Action: UploadPath, Multipart: true, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.UploadTitle), Fields: []ds.Field{
			{Kind: ds.SelectField, ID: "upload-bank", Name: FieldHouseBank, Label: ds.M(i18n.UploadBank), Options: options(f.Banks), Error: problem(f.BankError)},
			{Kind: ds.SelectField, ID: "upload-format", Name: FieldFormat, Label: ds.M(i18n.UploadFormat), Options: formats, Error: problem(f.FormatError)},
			{ID: "upload-file", Name: FieldFile, Label: ds.M(i18n.UploadFile), Help: ds.M(i18n.UploadFileHint), Error: problem(f.FileError), Wide: true,
				Attrs: templ.Attributes{"type": "file"}},
		}}},
		Actions: ds.Button{Label: ds.M(i18n.UploadSubmit), Kind: ds.Primary, Icon: "arrow-upload", Submit: true},
	}
	if f.Again {
		form.Note = ds.M(i18n.UploadChooseAgain)
	}
	return form
}

// problem is what is wrong with a field, none for "".
func problem(k i18n.Key) ds.Msg {
	if k == "" {
		return ds.Msg{}
	}
	return ds.M(k)
}

// statementTag is a statement's status: a gap warns, a reconciled
// statement is done; the word says it.
func statementTag(l Label) ds.Tag {
	switch l.Key {
	case i18n.StatementStatusGap:
		return ds.Tag{Label: labelMsg(l), Tone: ds.Warning}
	case i18n.StatementStatusReconciled:
		return ds.Tag{Label: labelMsg(l), Tone: ds.Success}
	default:
		return ds.Tag{Label: labelMsg(l)}
	}
}

// money is an amount as the API gives it, with its currency.
func money(m Money) ds.Amount { return ds.Money(m.Amount, m.Currency) }

// balanceOn is a balance and the day it is of.
func balanceOn(m Money, day time.Time) templ.Component {
	return ds.Group(money(m), ds.Value(" "), ds.Date(day))
}

// number is a count or a line's number.
func number(n int32) ds.Msg { return ds.Raw(strconv.Itoa(int(n))) }

// code is a code or reference as another party gave it, the dash for
// none.
func code(s string) templ.Component {
	if s == "" {
		return ds.Dash
	}
	return ds.Code(s)
}

// party is a company or a payee by name, the dash for one that could not
// be named.
func party(name string) templ.Component {
	if name == "" {
		return ds.Dash
	}
	return ds.Principal{Name: name}
}
