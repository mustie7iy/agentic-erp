package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Reconciliation is a house bank's reconciliation report (ADR-0047,
// T49h), a document of the design system (ADR-0085): the bank's
// statements against the ledger, what explains the difference and what
// is left unexplained, for the period and per statement.
func Reconciliation(s Shell, rp ReconciliationPage) templ.Component {
	return Screen(s, reconDocument(rp))
}

// reconDocument fills the report.
func reconDocument(rp ReconciliationPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.BankTitle), Href: BankPath}, {Label: ds.M(i18n.ReconTitle)}},
		Title:      ds.M(i18n.ReconTitle), Code: bankText(rp.Bank), Sub: ds.M(i18n.ReconLead),
	}}
	body := []templ.Component{ds.Card{Body: reconFilters(rp.Filters)}}
	switch {
	case rp.Refusal != nil:
		p.Notice = RefusalMessage(*rp.Refusal)
	case rp.Summary != nil:
		body = append(body, reconSummary(*rp.Summary))
		if len(rp.Statements) == 0 {
			body = append(body, ds.Empty{Icon: "building-bank", Title: ds.M(i18n.ReconEmpty)})
		}
		for _, st := range rp.Statements {
			body = append(body, reconStatement(st))
		}
		body = append(body, ds.Pagination{Next: rp.More})
	}
	p.Body = ds.Group(body...)
	return p
}

// reconFilters are the report's period and line status: a plain GET
// form, so a report is an address to keep or share.
func reconFilters(f ReconFilters) ds.Form {
	statuses := []ds.Option{{Label: ds.M(i18n.ReconLineStatusAll)}}
	for _, o := range f.Statuses {
		statuses = append(statuses, ds.Option{Value: o.Value, Label: ds.M(o.Label), Selected: o.Selected})
	}
	return ds.Form{
		Action: f.Path, Get: true,
		Sections: []ds.Section{{Title: ds.M(i18n.ReconFilters), Fields: []ds.Field{
			{Kind: ds.DateField, ID: "recon-from", Name: "closing_date_from", Label: ds.M(i18n.ReconFrom), Help: ds.M(i18n.FilterDateHint), Value: f.From,
				Error: problem(f.FromError)},
			{Kind: ds.DateField, ID: "recon-to", Name: "closing_date_to", Label: ds.M(i18n.ReconTo), Help: ds.M(i18n.FilterDateHint), Value: f.To,
				Error: problem(f.ToError)},
			{Kind: ds.SelectField, ID: "recon-status", Name: "line_status", Label: ds.M(i18n.ReconLineStatus), Options: statuses},
		}}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.FilterApply), Submit: true}, ds.Button{Label: ds.M(i18n.FilterClear), Kind: ds.Subtle, Href: f.Path}),
	}
}

// reconSummary is the period's figures: its statements, its opening
// balance, the bank against the book on its last closing date, and its
// lines by status.
func reconSummary(sm ReconSummary) ds.Card {
	body := []templ.Component{ds.Note{Body: ds.M(i18n.ReconStatements, sm.Statements)}}
	if sm.Opening != nil && sm.OpeningDay != nil {
		body = append(body, ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ReconOpening), Value: balanceOn(*sm.Opening, *sm.OpeningDay)}}})
	}
	body = append(body, lineCounts(sm.Counts))
	if sm.Figures != nil {
		body = append(body, ds.LineItems{Totals: figureTotals(*sm.Figures)})
	}
	return ds.Card{Title: ds.M(i18n.ReconSummary), Body: ds.Group(body...)}
}

// lineCounts is how many lines are in each status.
func lineCounts(counts []Count) ds.Facts {
	var facts ds.Facts
	for _, c := range counts {
		facts.Items = append(facts.Items, ds.Fact{Label: labelMsg(c.Status), Value: number(c.N)})
	}
	return facts
}

// figureTotals are the figures as totals: the bank against the book on
// the date, then what explains the difference, then what is left
// unexplained, which is the one that matters.
func figureTotals(f Figures) []ds.Total {
	ledger := templ.Component(ds.M(i18n.ReconNoLedger))
	if f.Ledger != nil {
		ledger = money(*f.Ledger)
	}
	totals := []ds.Total{
		{Label: ds.M(i18n.ReconAsOf), Value: ds.Date(f.AsOf)},
		{Label: ds.M(i18n.ReconClosing), Value: money(f.Closing)},
		{Label: ds.M(i18n.ReconLedger), Value: ledger},
		{Label: ds.M(i18n.ReconExcluded), Value: money(f.Excluded)},
		{Label: ds.M(i18n.ReconInTransit), Value: money(f.InTransit)},
		{Label: ds.M(i18n.ReconPostedLater), Value: money(f.PostedLater)},
	}
	switch {
	case f.Unexplained == nil:
	case Zero(f.Unexplained.Amount):
		totals = append(totals, ds.Total{Label: ds.M(i18n.ReconUnexplained), Value: ds.Tag{Label: ds.M(i18n.ReconExplained), Tone: ds.Success}, Grand: true})
	default:
		totals = append(totals, ds.Total{Label: ds.M(i18n.ReconUnexplained), Grand: true,
			Value: ds.Group(money(*f.Unexplained), ds.Value(" "), ds.Tag{Label: ds.M(i18n.ReconUnexplainedTag), Tone: ds.Warning})})
	}
	return totals
}

// reconStatement is one statement of the report, the target of the links
// to it: its figures, its lines' counts and its lines.
func reconStatement(st ReconStatement) ds.Region {
	facts := ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.StatementTitle), Value: ds.Link{Label: ds.Raw(st.Ref), Href: st.Path, Code: true}},
		{Label: ds.M(i18n.StatementSequence), Value: code(st.Sequence)},
		{Label: ds.M(i18n.StatementOpening), Value: balanceOn(st.Opening, st.OpeningDay)},
	}}
	return ds.Region{ID: st.Anchor, Stack: true, Body: ds.Card{Title: ds.Raw(st.Ref), Aside: statementTag(st.Status),
		Body: ds.Group(facts, lineCounts(st.Counts), ds.LineItems{Table: reconLines(st.Path, st.Lines), Totals: figureTotals(st.Figures)})}}
}

// reconLines are a statement's lines in the report: each with its match
// by kind and rule, the agent's last proposal's outcome, and its posting
// date or the approval request it waits for. A line's number is the way
// to it on its statement's page, where it is decided; the links also
// give the keyboard the table's region when it scrolls sideways on a
// phone. None draws no table.
func reconLines(statement string, lines []ReconLine) ds.Table {
	if len(lines) == 0 {
		return ds.Table{}
	}
	t := ds.Table{
		Caption: ds.M(i18n.StatementLines),
		Columns: []ds.Column{{Label: ds.M(i18n.LineNo)}, {Label: ds.M(i18n.LineBooked)}, {Label: ds.M(i18n.LineCode)}, {Label: ds.M(i18n.LineStatus)},
			{Label: ds.M(i18n.ReconMatch)}, {Label: ds.M(i18n.MatchPostingDay)}, {Label: ds.M(i18n.LineAmountLabel), Numeric: true}},
	}
	for _, l := range lines {
		t.Rows = append(t.Rows, ds.Row{Href: statement + "#line-" + strconv.Itoa(int(l.No)), Cells: []templ.Component{number(l.No), ds.Date(l.BookingDay), reconCode(l), lineTag(l.Status), reconMatch(l),
			reconPosting(l), money(l.Amount)}})
	}
	return t
}

// reconCode is a line's transaction code, a reversal said beside it.
func reconCode(l ReconLine) templ.Component {
	if !l.Reversal {
		return code(l.Code)
	}
	return ds.Group(code(l.Code), ds.Value(" "), ds.Tag{Label: ds.M(i18n.LineReversalYes), Small: true})
}

// reconMatch is a line's live match by kind and rule, and the outcome of
// the agent's last proposal a person decided.
func reconMatch(l ReconLine) templ.Component {
	parts := []templ.Component{ds.M(i18n.LineNone)}
	if l.Match != nil {
		parts[0] = labelMsg(*l.Match)
	}
	if l.Rule != nil {
		parts = append(parts, ds.Value(" "), labelMsg(*l.Rule))
	}
	if l.Outcome != nil {
		parts = append(parts, ds.Value(" "), ds.M(i18n.LineLastProposal), ds.Value(" "), labelMsg(*l.Outcome))
	}
	return ds.Group(parts...)
}

// reconPosting is when a line posted, or the approval request its
// posting waits for.
func reconPosting(l ReconLine) templ.Component {
	switch {
	case l.PostingDay != nil:
		return ds.Date(*l.PostingDay)
	case l.Approval != "":
		return ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: l.Approval}
	}
	return ds.M(i18n.LineNone)
}
