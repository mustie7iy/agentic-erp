package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Lease is a lease contract on the document template: its activation
// first for a person who may post it, its terms, what its activation
// posted once active, the ways to its correction, the runs and the split,
// and its payments or its schedule by the tab, every figure the API's.
func Lease(s Shell, lp LeasePage) templ.Component {
	return Screen(s, leaseDocument(lp))
}

// leaseDocument fills the document.
func leaseDocument(lp LeasePage) ds.DocumentPage {
	var decisions []ds.ActionForm
	if lp.Activate != nil {
		decisions = append(decisions, leaseActivateForm(*lp.Activate, lp))
	}
	body := []templ.Component{ds.Decisions{Label: ds.M(i18n.LeaseDecisions), Forms: decisions},
		ds.Card{Title: ds.M(i18n.LeaseTermsSection), Body: ds.Facts{Rows: true, Items: leaseFacts(lp)}}}
	if lp.Entry != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.LeasePostedTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
			{Label: ds.M(i18n.LeaseLiability), Value: optionalMoney(lp.Liability)}, {Label: ds.M(i18n.LeaseRightOfUse), Value: optionalMoney(lp.RightOfUse)},
			{Label: ds.M(i18n.LeaseEntry), Value: codeLink(lp.Entry.Number, lp.Entry.Path)}, {Label: ds.M(i18n.LeaseEntryYear), Value: number(lp.Entry.Year)}}}})
	}
	body = append(body, journalLinks(journalLink{lp.Edit, i18n.LeaseEditTitle}, journalLink{lp.Split, i18n.LeaseSplitTitle},
		journalLink{lp.Runs, i18n.LeaseNavRuns}, journalLink{lp.Modify, i18n.LeaseModTitle}, journalLink{lp.Modifications, i18n.LeaseModsTitle})...)
	if lp.Tab == LeaseTabSchedule {
		body = append(body, leaseScheduleCard(lp))
	} else {
		body = append(body, ds.Card{Title: ds.M(i18n.LeasePaymentsTitle), Body: leasePayments(lp)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.LeaseNav), Href: LeasesPath}, {Label: ds.Raw(lp.Number)}},
			Title:      ds.M(i18n.LeaseDocTitle), Code: lp.Number, Status: leaseStatus(lp.Status, lp.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.LeaseLessor), Value: partyCell(lp.Lessor)}}},
			Tabs:  statusTabs(i18n.LeaseDocTabs, lp.Tabs),
		},
		Notice: journalNotice("lease-done", lp.Done, lp.Refusal),
		Body:   ds.Group(body...),
	}
}

// leaseFacts are the contract's terms as the API gave them.
func leaseFacts(lp LeasePage) []ds.Fact {
	return []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: code(lp.Company)}, {Label: ds.M(i18n.LeaseCenter), Value: codeLink(lp.Center, lp.CenterPath)},
		{Label: ds.M(i18n.LeaseStart), Value: ds.Date(lp.Start)}, {Label: ds.M(i18n.LeaseEnd), Value: ds.Date(lp.End)},
		{Label: ds.M(i18n.LeaseTerm), Value: number(lp.Term)}, {Label: ds.M(i18n.LeasePayment), Value: money(lp.Payment)},
		{Label: ds.M(i18n.LeaseFrequency), Value: labelMsg(lp.Frequency)}, {Label: ds.M(i18n.LeaseTiming), Value: labelMsg(lp.Timing)},
		{Label: ds.M(i18n.LeaseRate), Value: leaseRate(lp.Rate)}, {Label: ds.M(i18n.LeaseCount), Value: number(lp.Count)},
		{Label: ds.M(i18n.LeaseTotal), Value: money(lp.Total)}}
}

// leaseRate is a discount rate as the API wrote it, in the locale's
// digits, with the percent sign.
func leaseRate(rate string) templ.Component {
	if rate == "" {
		return none
	}
	return ds.Amount{Value: rate, Currency: "%"}
}

// leaseActivateForm activates the draft: the danger kind, what it posts
// said before the button with the amounts the schedule gives (none when
// the schedule could not be read; the API computes them again).
func leaseActivateForm(a LeaseAction, lp LeasePage) ds.ActionForm {
	f := ds.ActionForm{ID: "lease-activate", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Title: ds.M(i18n.LeaseActivateTitle),
		Help:   ds.M(i18n.LeaseActivateHint),
		Submit: ds.Button{Label: ds.M(i18n.LeaseActivateButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "lease-activate-button"}}}
	if sc := lp.Schedule; sc != nil {
		f.Body = ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.LeasePostingDate), Value: ds.Date(lp.Start)},
			{Label: ds.M(i18n.LeaseRightOfUse), Value: money(sc.RightOfUse)}, {Label: ds.M(i18n.LeaseLiability), Value: money(sc.Liability)},
			{Label: ds.M(i18n.LeaseStartPayment), Value: money(sc.StartPayment)}}}
	}
	return f
}

// leasePayments are a page of the contract's payments.
func leasePayments(lp LeasePage) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.LeasePaymentsTitle), Density: "compact",
		Columns:    columns([]i18n.Key{i18n.LeaseLineNo, i18n.LeaseDue, i18n.LeaseAmount}, i18n.LeaseLineNo, i18n.LeaseAmount),
		Empty:      ds.Empty{Icon: "calendar", Title: ds.M(i18n.LeasePaymentsNone)},
		Pagination: ds.Pagination{Prev: lp.PaymentsPrev, Next: lp.PaymentsMore}}
	for _, pm := range lp.Payments {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(pm.No), ds.Date(pm.Due), money(pm.Amount)}})
	}
	return t
}

// leaseScheduleCard is the schedule's card: its figures, a page of its
// lines with the totals the API added up; the API's refusal in their
// place.
func leaseScheduleCard(lp LeasePage) ds.Card {
	card := ds.Card{Title: ds.M(i18n.LeaseScheduleTitle)}
	switch {
	case lp.ScheduleError != nil:
		card.Body = RefusalMessage(*lp.ScheduleError)
		return card
	case lp.Schedule == nil:
		card.Body = none
		return card
	}
	sc := *lp.Schedule
	t := ds.Table{Caption: ds.M(i18n.LeaseScheduleTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.LeaseLineNo, i18n.LeaseFrom, i18n.LeaseTo, i18n.LeaseDue, i18n.LeaseOpening, i18n.LeaseAmount, i18n.LeaseInterest,
			i18n.LeaseClosing, i18n.LeaseDepreciation, i18n.LeaseCarrying}, i18n.LeaseLineNo, i18n.LeaseOpening, i18n.LeaseAmount, i18n.LeaseInterest,
			i18n.LeaseClosing, i18n.LeaseDepreciation, i18n.LeaseCarrying),
		Empty:      ds.Empty{Icon: "calendar", Title: ds.M(i18n.LeasePaymentsNone)},
		Pagination: ds.Pagination{Prev: sc.Prev, Next: sc.More},
		Foot: []templ.Component{ds.M(i18n.LeaseTotals), none, none, none, none, money(sc.Payments), money(sc.Interest), none,
			money(sc.Depreciation), none}}
	for _, l := range sc.Lines {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(l.No), ds.Date(l.Start), ds.Date(l.End), ds.Date(l.Paid), money(l.Opening),
			money(l.Payment), money(l.Interest), money(l.Closing), money(l.Depreciation), money(l.RightOfUse)}})
	}
	card.Body = ds.Group(ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.LeaseLiability), Value: money(sc.Liability)},
		{Label: ds.M(i18n.LeaseStartPayment), Value: money(sc.StartPayment)}, {Label: ds.M(i18n.LeaseRightOfUse), Value: money(sc.RightOfUse)},
		{Label: ds.M(i18n.LeasePerYear), Value: number(sc.PerYear)}}}, t)
	return card
}
