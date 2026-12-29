package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AllocRuns is the allocation runs' list (listAllocationRuns), the latest
// first: each with its cycle, period, sender, the amount it moved as the
// API wrote it and its journal entry; its views every run, those in force
// and those reversed.
func AllocRuns(s Shell, l AllocRunList) templ.Component { return Screen(s, allocRunsPage(l)) }

// allocRunsPage fills the list.
func allocRunsPage(l AllocRunList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.AllocRunsTitle), Sub: ds.M(i18n.AllocRunsLead), Tabs: statusTabs(i18n.AllocRunsViews, l.Tabs)},
		Filters: allocRunFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AllocRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = allocRunTable(l.Rows, l.More, true)
	}
	return p
}

// allocRunFilters are the list's company, fiscal year and period, keeping
// the cycle and the view the address names.
func allocRunFilters(l AllocRunList) ds.FilterBar {
	bar := ds.FilterBar{Action: AllocationRunsPath, Clear: AllocationRunsPath,
		Hidden: []ds.Hidden{{Name: FieldAllocCycle, Value: l.Cycle}, {Name: FieldAllocReversed, Value: l.Reversed}}}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("alloc-runs-company", l.Companies))
	}
	return ds.FilterBar{Action: bar.Action, Clear: bar.Clear, Hidden: bar.Hidden, Fields: append(bar.Fields,
		l.Picks.yearFilter(ds.Field{ID: "alloc-runs-year", Name: FieldYear, Label: ds.M(i18n.AllocYear), Value: l.Year,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, l.Year),
		l.Picks.periodFilter(ds.Field{ID: "alloc-runs-period", Name: FieldPeriod, Label: ds.M(i18n.AllocPeriod), Value: l.Period,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, l.Period))}
}

// AllocRunDocument is a run's page (ADR-0064 §5, As built T60k): its cycle,
// period and posting date, the sender, the amount it moved as the API wrote
// it and how many of the sender's accounts, its journal entry, the cycle's
// receivers, and its reversal: the entry that undid it, or the danger form
// that reverses it. The page computes nothing.
func AllocRunDocument(s Shell, rp AllocRunPage) templ.Component {
	return Screen(s, allocRunDocumentPage(rp))
}

// allocRunDocumentPage fills the document.
func allocRunDocumentPage(rp AllocRunPage) ds.DocumentPage {
	status := ds.Tag{Label: ds.M(i18n.AllocInForce), Tone: ds.Success}
	if rp.Reversal != "" {
		status = ds.Tag{Label: ds.M(i18n.AllocReversed), Tone: ds.Warning}
	}
	period := ds.M(i18n.AllocYearPeriod, strconv.Itoa(int(rp.Year)), strconv.Itoa(int(rp.Period)))
	cards := []templ.Component{allocRunActions(rp), ds.Card{Title: ds.M(i18n.AllocRunFacts), Body: allocRunFacts(rp)}}
	if rp.Reversal != "" {
		cards = append(cards, ds.Card{Title: ds.M(i18n.AllocReversalTitle), Body: allocReversalFacts(rp)})
	}
	if rp.Receivers != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.AllocReceivers), Body: allocReceiverTable(rp.Receivers)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocRunsTitle), Href: AllocationRunsPath}, {Label: ds.Raw(rp.Cycle)}},
			Title: ds.M(i18n.AllocRunOne), Code: rp.Cycle, Sub: ds.Raw(rp.CycleName), Status: status,
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AllocPeriod), Value: period}, {Label: ds.M(i18n.AllocKind), Value: labelMsg(rp.Kind)},
				{Label: ds.M(i18n.AllocRunAmount), Value: ds.Amount{Value: rp.Amount.Amount, Currency: rp.Amount.Currency, Large: true}}}},
			Actions: ds.Button{Label: ds.M(i18n.AllocCycleOpen), Href: rp.CyclePath}},
		Notice: doneOrRefused("alloc-run-done", rp.Done, rp.Refusal),
		Body:   ds.Group(cards...),
	}
}

// allocRunActions are the run's decision, its reversal, or why there is
// none.
func allocRunActions(rp AllocRunPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.AllocRunActions)}
	if rp.Why != "" {
		d.Note = ds.Note{Body: ds.M(rp.Why)}
	}
	if a := rp.Reverse; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "alloc-reverse", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help:   ds.M(i18n.AllocReverseHelp),
			Submit: ds.Button{Label: ds.M(i18n.AllocReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "alloc-reverse-button"}}})
	}
	return d
}

// allocRunFacts are what the run posted: its date, sender, amount and
// accounts, its journal entry, and who ran it when.
func allocRunFacts(rp AllocRunPage) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.AllocPosting), Value: ds.Date(rp.Posting)},
		{Label: ds.M(i18n.AllocSender), Value: codeLink(rp.Sender, rp.SenderPath)},
		{Label: ds.M(i18n.AllocRunAmount), Value: money(rp.Amount)},
		{Label: ds.M(i18n.AllocAccounts), Value: number(rp.Accounts)},
		{Label: ds.M(i18n.AllocEntry), Value: codeLink(rp.Entry, rp.EntryPath)},
		{Label: ds.M(i18n.AllocBy), Value: principal(rp.By)},
		{Label: ds.M(i18n.AllocAt), Value: ds.DateTime(rp.At)},
	}}
}

// allocReversalFacts are the reversal: its entry, who reversed the run
// and when.
func allocReversalFacts(rp AllocRunPage) ds.Facts {
	items := []ds.Fact{{Label: ds.M(i18n.AllocReversalEntry), Value: codeLink(rp.Reversal, rp.ReversalPath)},
		{Label: ds.M(i18n.AllocBy), Value: principal(rp.ReversedBy)}}
	if rp.ReversedAt != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.AllocAt), Value: ds.DateTime(*rp.ReversedAt)})
	}
	return ds.Facts{Rows: true, Items: items}
}
