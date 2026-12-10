package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ChecksSection is the pre-close checks in the period's page: what htmx
// puts in the place of the link to them.
func ChecksSection(v ChecksView) templ.Component {
	intro := ds.Card{Title: ds.M(i18n.ChecksTitle), Body: ds.M(i18n.ChecksLead)}
	return ds.Live{Body: ds.Group(append([]templ.Component{intro}, checkCards(v)...)...)}.Part()
}

// ChecksPage is the pre-close checks as a page of their own, for a
// browser without htmx.
func ChecksPage(s Shell, v ChecksView) templ.Component {
	return Screen(s, checksDocument(v))
}

// checksDocument fills the checks' page.
func checksDocument(v ChecksView) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JobClose), Href: ClosePath}, {Label: ds.M(i18n.ChecksTitle)}},
			Title: ds.M(i18n.ChecksTitle), Sub: ds.M(i18n.ChecksLead)},
		Body: ds.Group(checkCards(v)...),
	}
	if v.Period != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ChecksBack), Href: v.Period}
	}
	return p
}

// checkCards are the three checks, or that the address names no period.
func checkCards(v ChecksView) []templ.Component {
	if v.Invalid {
		return []templ.Component{ds.Message{Tone: ds.Danger, ID: "checks-invalid", Body: ds.M(i18n.FilterInvalid)}}
	}
	return []templ.Component{grirCheck(v.GRIR), ledgerCheck(v.Ledgers), statementCheck(v.Statements)}
}

// checkResult is a check's result in words: whether it found nothing to
// look at.
func checkResult(ok bool) templ.Component {
	if ok {
		return ds.Tag{Label: ds.M(i18n.CheckClear), Tone: ds.Success}
	}
	return ds.Tag{Label: ds.M(i18n.CheckAttention), Tone: ds.Warning}
}

// reportLink links a check to the report that shows all it found.
func reportLink(path string) templ.Component {
	if path == "" {
		return nil
	}
	return ds.Link{Label: ds.M(i18n.CheckReport), Href: path, Standalone: true}
}

// more says a check found more than it shows.
func more(found bool, body []templ.Component) []templ.Component {
	if !found {
		return body
	}
	return append(body, ds.Message{Body: ds.M(i18n.CheckMore)})
}

// grirCheck is the GR/IR positions still open: received and not invoiced,
// or invoiced and not received. Their orders' numbers are data.
func grirCheck(c GRIRCheck) ds.Card {
	card := ds.Card{Title: ds.M(i18n.CheckGRIRTitle)}
	if c.Refusal != nil {
		card.Body = ds.Group(ds.M(i18n.CheckGRIRLead), RefusalMessage(*c.Refusal))
		return card
	}
	card.Aside, card.Foot = checkResult(len(c.Positions) == 0), reportLink(c.Report)
	card.Body = ds.Group(more(c.More, []templ.Component{ds.M(i18n.CheckGRIRLead), ds.Inert(grirTable(c.Positions))})...)
	return card
}

// grirTable is the open GR/IR positions.
func grirTable(positions []GRIRPosition) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CheckGRIRTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.GRIROrder)}, {Label: ds.M(i18n.GRIRItem)}, {Label: ds.M(i18n.GRIRReceived), Numeric: true},
			{Label: ds.M(i18n.GRIRInvoiced), Numeric: true}, {Label: ds.M(i18n.GRIRBalance), Numeric: true}, {Label: ds.M(i18n.GRIRLast)}},
		Empty: ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.CheckGRIRNone)},
	}
	for _, p := range positions {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(p.Order), ds.Count(p.Item), ds.Money(p.Received, p.Unit), ds.Money(p.Invoiced, p.Unit),
			moneyValue(p.Balance), ds.Date(p.Last)}})
	}
	return t
}

// ledgerCheck is the ledger's reconciliation with another ledger the
// company keeps: each ledger's trial balance and the accounts that
// differ.
func ledgerCheck(c LedgerCheck) ds.Card {
	card := ds.Card{Title: ds.M(i18n.CheckLedgerTitle)}
	switch {
	case c.Unknown:
		card.Body = ds.M(i18n.CheckLedgerUnknown)
	case c.Single:
		card.Body = ds.M(i18n.CheckLedgerSingle)
	case c.Refusal != nil:
		card.Body = RefusalMessage(*c.Refusal)
	default:
		card.Aside, card.Foot = checkResult(len(c.Differences) == 0 && balanced(c.Trials)), reportLink(c.Report)
		card.Body = ds.Group(more(c.More, []templ.Component{ds.M(i18n.CheckLedgerLead, c.Ledger, c.Compare), trialsTable(c.Trials),
			ds.Inert(differencesTable(c.Differences))})...)
	}
	return card
}

// trialsTable is each ledger's trial balance check in local currency.
func trialsTable(trials []TrialView) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CheckTrialResult), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.CheckTrialLedger)}, {Label: ds.M(i18n.CheckTrialDebits), Numeric: true},
			{Label: ds.M(i18n.CheckTrialCredits), Numeric: true}, {Label: ds.M(i18n.CheckTrialResult)}},
	}
	for _, tb := range trials {
		result := ds.Status{Label: ds.M(i18n.CheckTrialUnbalanced), Tone: ds.Danger}
		if tb.Balanced {
			result = ds.Status{Label: ds.M(i18n.CheckTrialBalanced), Tone: ds.Success}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(tb.Ledger), moneyValue(tb.Debit), moneyValue(tb.Credit), result}})
	}
	return t
}

// differencesTable is the accounts whose balances differ between the
// ledgers, each linked to the entries behind it where they can be named.
func differencesTable(differences []DifferenceView) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CheckLedgerTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.DifferenceAccount)}, {Label: ds.M(i18n.DifferenceCurrency)}, {Label: ds.M(i18n.DifferenceBalance), Numeric: true},
			{Label: ds.M(i18n.DifferenceCompare), Numeric: true}, {Label: ds.M(i18n.DifferenceAmount), Numeric: true}},
		Empty: ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.CheckLedgerNone)},
	}
	for _, d := range differences {
		t.Rows = append(t.Rows, ds.Row{Href: d.Entries, Cells: []templ.Component{ds.Code(d.Account), ds.Code(d.Currency), moneyValue(d.Balance),
			moneyValue(d.Compare), moneyValue(d.Difference)}})
	}
	return t
}

// statementCheck is the company's bank statements not reconciled, each
// linked to its page and its bank's reconciliation report, and the
// company's lists of them by status.
func statementCheck(c StatementCheck) ds.Card {
	card := ds.Card{Title: ds.M(i18n.CheckStatementsTitle)}
	if c.Refusal != nil {
		card.Body = RefusalMessage(*c.Refusal)
		return card
	}
	card.Aside = checkResult(len(c.Rows) == 0)
	card.Body = ds.Group(more(c.More, []templ.Component{ds.Inert(openStatementsTable(c.Rows))})...)
	card.Foot = ds.Group(ds.Link{Label: ds.M(i18n.CheckStatementsImported), Href: c.Imported, Standalone: true},
		ds.Link{Label: ds.M(i18n.CheckStatementsGap), Href: c.Gap, Standalone: true})
	return card
}

// openStatementsTable is the statements not reconciled. A statement's
// reference is the bank's: data.
func openStatementsTable(rows []StatementRow) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CheckStatementsTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.StatementSequence)}, {Label: ds.M(i18n.StatementStatus)}, {Label: ds.M(i18n.StatementBank)},
			{Label: ds.M(i18n.StatementClosing), Numeric: true}, {Label: ds.M(i18n.StatementLineCount), Numeric: true}, {Label: ds.M(i18n.BankItsReport)}},
		Empty: ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.CheckStatementsNone)},
	}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Ref), statementState(r), ds.Data(headerBank(r.Bank, r.Account)),
			ds.Group(moneyValue(r.Closing), ds.Value(" "), ds.Date(r.ClosingDay)), ds.Count(r.Lines),
			ds.Link{Label: ds.M(i18n.BankItsReport), Href: r.BankReport}}})
	}
	return t
}

// statementState is a statement's status in words, a gap after the
// previous statement said beside it.
func statementState(r StatementRow) templ.Component {
	tone := ds.Neutral
	switch r.Status.Key {
	case i18n.StatementStatusReconciled:
		tone = ds.Success
	case i18n.StatementStatusGap:
		tone = ds.Warning
	default: // imported, or a status the workspace does not know: the word says it
	}
	state := []templ.Component{ds.Tag{Label: labelMsg(r.Status), Tone: tone}}
	if r.Gap {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.StatementGapShort), Tone: ds.Warning})
	}
	return ds.Group(state...)
}
