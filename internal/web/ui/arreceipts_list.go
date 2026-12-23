package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ArReceipts is the incoming payments' list (ADR-0063 §6, batch 119) on
// the list template (ADR-0085): the payments of a company or of every
// one, the latest first, each linked to its page, with the way to the
// receipts that still wait to be applied.
func ArReceipts(s Shell, l ArReceiptList) templ.Component {
	return Screen(s, arReceiptsPage(l))
}

// arReceiptsPage fills the list. The receipts to apply are the page's
// primary action: a payment begins with one.
func arReceiptsPage(l ArReceiptList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ArReceiptTitle), Sub: ds.M(i18n.ArReceiptLead),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.ArReceiptUnappliedLink), Kind: ds.Primary, Href: l.Unapplied},
			ds.Button{Label: ds.M(i18n.RefundTitle), Icon: "money-hand", Href: l.Refunds, Attrs: templ.Attributes{"id": "arreceipts-refunds"}})},
		Filters: companyFilter(ArReceiptsPath, "arreceipts-company", l.Companies, nil)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ArReceiptRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = arReceiptsTable(l)
	}
	return p
}

// arReceiptsTable is a page of incoming payments. The customer's name is
// another party's: data.
func arReceiptsTable(l ArReceiptList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ArReceiptTitle),
		Columns: columns([]i18n.Key{i18n.ArReceiptNumber, i18n.ArReceiptDate, i18n.ArReceiptCompany, i18n.ArReceiptCustomer, i18n.ArReceiptAmount,
			i18n.ArReceiptStatus}, i18n.ArReceiptAmount),
		Empty:      ds.Empty{Icon: "money-hand", Title: ds.M(i18n.ArReceiptEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), ds.Date(r.Date), party(r.Company), partyCell(r.Customer), money(r.Amount), arReceiptState(r.Reset),
		}})
	}
	return t
}

// arReceiptState says whether a payment's application holds or was reset.
func arReceiptState(reset bool) ds.Tag {
	if reset {
		return ds.Tag{Label: ds.M(i18n.ArReceiptStatusReset), Tone: ds.Warning}
	}
	return ds.Tag{Label: ds.M(i18n.ArReceiptStatusApplied), Tone: ds.Success}
}

// ArUnapplied is the receipts of a company not yet applied on the list
// template: each with the statement line that posted it, linked to the
// statement, and the way to apply it.
func ArUnapplied(s Shell, l ArUnappliedList) templ.Component {
	return Screen(s, arUnappliedPage(l))
}

// arUnappliedPage fills the list: the receipts are a company's, so the
// company is chosen, the first until another is.
func arUnappliedPage(l ArUnappliedList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArReceiptTitle), Href: ArReceiptsPath}, {Label: ds.M(i18n.ArReceiptUnappliedLink)}},
		Title:      ds.M(i18n.ArReceiptUnappliedLink), Sub: ds.M(i18n.ArReceiptUnappliedLead)},
		Filters: ds.FilterBar{Action: UnappliedArReceiptsPath}}
	if l.Companies != nil {
		// The receipts are one company's: no choice of every company.
		p.Filters.Fields = []ds.Field{{Kind: ds.SelectField, ID: "arunapplied-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(l.Companies)}}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ArReceiptUnappliedRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = arUnappliedTable(l)
	}
	return p
}

// arUnappliedTable is a page of receipts. The text is the bank's: data.
func arUnappliedTable(l ArUnappliedList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ArReceiptUnappliedLink),
		Columns: append(columns([]i18n.Key{i18n.ArReceiptUnappliedEntry, i18n.ArReceiptDate, i18n.ArReceiptUnappliedText,
			i18n.ArReceiptUnappliedBank, i18n.ArReceiptUnappliedStatement, i18n.ArReceiptAmount}, i18n.ArReceiptAmount),
			ds.Column{Label: ds.M(i18n.ArReceiptApply), Hidden: true}),
		Empty:      ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.ArReceiptUnappliedEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		apply := templ.Component(none)
		if r.Apply != "" {
			apply = ds.Actions{{Label: ds.M(i18n.ArReceiptApply), Href: r.Apply}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			codeLink(r.Number, r.Entry), ds.Date(r.Date), ds.Excerpt(r.Text), code(r.Bank), arStatementLine(r.Statement, r.StatementRef, r.Line),
			money(r.Amount), apply,
		}})
	}
	return t
}

// arStatementLine is the bank statement and line that posted a receipt,
// linked to the statement for a person who may read it (statement ""
// otherwise); the dash when the API names none.
func arStatementLine(statement, ref string, line int32) templ.Component {
	switch {
	case ref == "" && statement == "":
		return none
	case statement == "":
		return ds.M(i18n.ArReceiptStatementLine, ref, line)
	}
	return ds.Link{Label: ds.M(i18n.ArReceiptStatementLine, ref, line), Href: statement}
}
