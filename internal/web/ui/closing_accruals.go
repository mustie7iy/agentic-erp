package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Accruals is the accrual proposals' list (ADR-0058 §8, ADR-0085): the
// close agent's proposals by status as tabs, filtered by company or of
// one close, each linked to its page, with the API's totals of the
// filtered proposals above them.
func Accruals(s Shell, l AccrualList) templ.Component {
	return Screen(s, accrualsPage(l))
}

// accrualsPage fills the list.
func accrualsPage(l AccrualList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.ClosingAccrualsTitle), Sub: ds.M(i18n.ClosingAccrualsLead), Tabs: statusTabs(i18n.ClosingAccrualStatusNav, l.Tabs)},
		Filters: accrualFilters(l.Filters),
	}
	if l.Close != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ClosingAccrualClose), Href: l.Close, Icon: "tasks-app"}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClosingAccrualsRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		if len(l.Totals) > 0 {
			p.Notice = ds.Card{Title: ds.M(i18n.ClosingAccrualTotals), Body: accrualTotals(l.Totals)}
		}
		p.Table = accrualsTable(l)
	}
	return p
}

// accrualFilters are the list's filters, a plain GET form keeping the
// status and the close the list is of.
func accrualFilters(f AccrualFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: AccrualsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}, {Name: FieldClose, Value: f.Close}},
		Clear: AccrualsFor(statusOnly(f.Status))}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyFilter("accruals-company", f.Companies))
	}
	return bar
}

// accrualTotals are the filtered proposals by status and currency, as
// the API sums them: currencies are never summed together.
func accrualTotals(totals []AccrualTotal) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingAccrualTotals),
		Columns: []ds.Column{{Label: ds.M(i18n.PeriodStatus)}, {Label: ds.M(i18n.ClosingAccrualCount), Numeric: true},
			{Label: ds.M(i18n.ClosingAccrualAmount), Numeric: true}, {Label: ds.M(i18n.ClosingAccrualPosted), Numeric: true},
			{Label: ds.M(i18n.ClosingAccrualModifiedCount), Numeric: true}},
		Density: "compact",
	}
	for _, total := range totals {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelTag(total.Status, accrualTone(total.Status)), ds.Count(total.Count),
			money(total.Amount), optionalMoney(total.Posted), ds.Count(total.Modified)}})
	}
	return t
}

// accrualsTable is a page of proposals, the oldest first. A proposal's
// description is the agent's text: data.
func accrualsTable(l AccrualList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClosingAccrualsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingAccrualDescription)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.ClosingPeriod)},
			{Label: ds.M(i18n.ClosingAccrualAccount)}, {Label: ds.M(i18n.ClosingAccrualSupplier)}, {Label: ds.M(i18n.ClosingAccrualAmount), Numeric: true},
			{Label: ds.M(i18n.PeriodStatus)}, {Label: ds.M(i18n.ClosingAccrualAgent)}},
		Empty:      ds.Empty{Icon: "calendar-clock", Title: ds.M(i18n.ClosingAccrualsEmpty), Body: ds.M(i18n.ClosingAccrualsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Data(r.Description), party(r.Company), ds.M(i18n.PeriodHeading, r.Period, yearText(r.Year)), ds.Data(r.Account), party(r.Supplier),
			money(r.Amount), accrualState(r.Status, r.Modified), ds.Principal{Name: r.Agent, Agent: true},
		}})
	}
	return t
}

// accrualState is a proposal's status in words, and beside it that its
// entry was changed before it was posted.
func accrualState(status Label, modified bool) templ.Component {
	state := []templ.Component{labelTag(status, accrualTone(status))}
	if modified {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ClosingAccrualModified), Small: true})
	}
	return ds.Group(state...)
}

// accrualTone is the tone of a proposal's status; the word says it.
func accrualTone(l Label) string {
	switch l.Key {
	case i18n.ClosingAccrualStatusPosted:
		return ds.Success
	case i18n.ClosingAccrualStatusProposed, i18n.ClosingAccrualStatusPending:
		return ds.Info
	case i18n.ClosingAccrualStatusRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// Accrual is one accrual proposal on the document template: what the
// agent proposes and why, what it rests on, where it stands and what
// happens next, and its rejection. A proposal is accepted by posting its
// parked entry, on that entry's page: the page's main action while it is
// proposed.
func Accrual(s Shell, ap AccrualPage) templ.Component {
	return Screen(s, accrualDocument(ap))
}

// accrualDocument fills the document.
func accrualDocument(ap AccrualPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClosingNavAccruals), Href: AccrualsPath}, {Label: ds.M(i18n.ClosingAccrualTitle)}},
			Title:      ds.M(i18n.ClosingAccrualTitle), Status: accrualState(ap.Status, ap.Modified),
			Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.InvoiceCompany), Value: party(ap.Company)},
				{Label: ds.M(i18n.ClosingPeriod), Value: ds.M(i18n.PeriodHeading, ap.Period, yearText(ap.Year))},
				{Label: ds.M(i18n.ClosingAccrualAmount), Value: ds.Amount{Value: ap.Amount.Amount, Currency: ap.Amount.Currency, Large: true}},
				{Label: ds.M(i18n.ClosingAccrualPosting), Value: ds.Date(ap.Posting)},
				{Label: ds.M(i18n.ClosingAccrualAgent), Value: ds.Principal{Name: ap.Agent, Agent: true}},
			}},
		},
		Notice: doneOrRefused("accrual-done", ap.Done, ap.Refusal),
		Body:   ds.Group(accrualCards(ap)...),
	}
	if ap.Reject != nil {
		// Still proposed: posting its parked entry accepts it.
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ClosingAccrualParkedLink), Kind: ds.Primary, Href: ap.Parked, Attrs: templ.Attributes{"id": "accrual-parked-button"}}
	}
	return p
}

// accrualCards are the proposal's sections.
func accrualCards(ap AccrualPage) []templ.Component {
	cards := []templ.Component{
		ds.Card{Title: ds.M(i18n.ClosingAccrualProposalTitle), Body: accrualFacts(ap)},
		ds.Card{Title: ds.M(i18n.ClosingAccrualEvidenceTitle), Body: evidenceTable(ap.Evidence)},
		ds.Card{Title: ds.M(i18n.ClosingAccrualNextTitle), Body: ds.Group(accrualNext(ap)...)},
	}
	switch {
	case ap.Reject != nil:
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingAccrualRejectTitle), Body: rejectAccrualForm(*ap.Reject)})
	case ap.Why != "":
		cards = append(cards, ds.Card{Title: ds.M(i18n.ClosingAccrualRejectTitle), Body: ds.Note{Body: ds.M(ap.Why)}})
	}
	return append(cards, journalLinks(journalLink{ap.Parked, i18n.ClosingAccrualParkedLink}, journalLink{ap.Entry, i18n.ClosingAccrualEntryLink},
		journalLink{ap.Reversal, i18n.ClosingAccrualReversalLink}, journalLink{ap.Close, i18n.ClosingAccrualClose}, journalLink{ap.Audit, i18n.AuditLink})...)
}

// accrualFacts are what the agent proposes: its description and reason
// (the agent's texts: data), the accounts and centers, and the supplier.
func accrualFacts(ap AccrualPage) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.ClosingAccrualDescription), Value: ds.Data(ap.Description)},
		{Label: ds.M(i18n.ClosingAccrualReason), Value: ds.Data(ap.Reason)},
		{Label: ds.M(i18n.ClosingAccrualAccount), Value: ds.Data(ap.Account)},
		{Label: ds.M(i18n.ClosingAccrualLiability), Value: ds.Data(ap.AccrualAccount)},
		{Label: ds.M(i18n.ClosingAccrualCostCenter), Value: ds.Data(ap.CostCenter)},
		{Label: ds.M(i18n.ClosingAccrualProfitCenter), Value: ds.Data(ap.Profit)},
		{Label: ds.M(i18n.ClosingAccrualSupplier), Value: party(ap.Supplier)},
	}}
}

// evidenceTable are the documents the proposal rests on, each linked
// where the workspace has its page.
func evidenceTable(evidence []Evidence) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ClosingAccrualEvidenceTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ClosingEvidenceDocument)}, {Label: ds.M(i18n.ClosingEvidenceKind)}, {Label: ds.M(i18n.ClosingAccrualSupplier)}},
		Density: "compact"}
	for _, ev := range evidence {
		t.Rows = append(t.Rows, ds.Row{Href: ev.Path, Cells: []templ.Component{ds.Code(ev.Number), labelMsg(ev.Kind), party(ev.Supplier)}})
	}
	return t
}

// accrualNext is where the proposal stands and what happens next, as the
// API tells it: its status' sentence, what was posted for it, and who
// rejected it, when and why (a person's text: data).
func accrualNext(ap AccrualPage) []templ.Component {
	var out []templ.Component
	if ap.Next != "" {
		out = append(out, ds.Note{Body: ds.M(ap.Next)})
	}
	var facts []ds.Fact
	if ap.EntryNumber != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingAccrualEntry), Value: ds.Code(ap.EntryNumber)})
	}
	if ap.Posted != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingAccrualPosted), Value: money(*ap.Posted)})
	}
	if ap.ReversalNo != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingAccrualReversal), Value: ds.Code(ap.ReversalNo)})
	}
	if ap.DecidedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClosingAccrualDecidedBy), Value: party(ap.DecidedBy)},
			ds.Fact{Label: ds.M(i18n.ClosingAccrualDecidedAt), Value: ds.Date(ap.DecidedAt.UTC())},
			ds.Fact{Label: ds.M(i18n.ClosingAccrualDecisionReason), Value: ds.Data(ap.DecisionReason)})
	}
	return append(out, ds.Facts{Rows: true, Items: facts})
}

// rejectAccrualForm rejects the proposal with the reason it needs: a
// real form posting the CSRF token, the proposal's ETag as If-Match and
// the form's own idempotency key.
func rejectAccrualForm(f RejectForm) ds.ActionForm {
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.ClosingAccrualRejectHint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "accrual-reject-text", Name: FieldComment, Label: ds.M(i18n.ClosingAccrualRejectReason),
			Help: ds.M(i18n.ActionReasonHint), Value: f.Text, Required: true}, f.TextError)},
		Submit: ds.Button{Label: ds.M(i18n.ClosingAccrualRejectButton), Attrs: templ.Attributes{"id": "accrual-reject-button"}}}
}
