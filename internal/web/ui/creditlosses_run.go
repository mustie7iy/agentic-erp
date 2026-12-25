package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CreditLossDocument is a credit loss run on the document template
// (getCreditLossRun): its company, key date, status and allowance; its
// posting while computed and its reversal while in force; the movement of
// the allowance and its rows by bucket and group (getCreditLossRunReport);
// and its customers a page at a time (listCreditLossRunCustomers). The
// page computes nothing.
func CreditLossDocument(s Shell, p CreditLossPage) templ.Component {
	return Screen(s, creditLossDocumentPage(p))
}

// creditLossDocumentPage fills the document.
func creditLossDocumentPage(p CreditLossPage) ds.DocumentPage {
	d := ds.DocumentPage{
		Header: runHeader(runHead{list: i18n.ECLTitle, href: ECLRunsPath, one: i18n.ECLOne, code: p.Company,
			status: creditLossStatus(p.Status), keyDate: i18n.ECLKeyDate, day: p.KeyDate, figure: i18n.ECLBase, value: p.Base,
			total: i18n.ECLAllowance, sum: p.Allowance}),
		Notice: doneOrRefused("credit-loss-done", p.Done, p.Refusal),
		Body: ds.Group(creditLossDecisions(p), ds.Card{Title: ds.M(i18n.ECLFactsTitle), Body: creditLossFacts(p)},
			ds.Card{Title: ds.M(i18n.ECLMovementTitle), Body: creditLossMovement(p)},
			ds.Card{Title: ds.M(i18n.ECLReportTitle), Body: creditLossReport(p)},
			ds.Card{Title: ds.M(i18n.ECLCustomersTitle), Body: creditLossCustomers(p)}),
	}
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.ECLMatrixTitle), Href: p.Matrix}}
	if p.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: p.Audit, Icon: "history"})
	}
	d.Header.Actions = ds.Group(actions...)
	return d
}

// creditLossDecisions are the run's posting or its reversal with a
// reason, or why there is neither.
func creditLossDecisions(p CreditLossPage) ds.Decisions {
	var forms []ds.ActionForm
	if p.Post != nil {
		forms = append(forms, runButton("credit-loss-post", *p.Post, i18n.ECLPostHelp, i18n.ECLPostButton))
	}
	if f := p.Reverse; f != nil {
		reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "credit-loss-reason", Name: FieldLossReason, Label: ds.M(i18n.ECLReason),
			Value: f.Reason, Required: true}, f.ReasonError)
		form := dangerFieldForm("credit-loss-reverse", f.Action, f.CSRF, sentHidden(f.ETag, f.Key), i18n.ECLReverseHelp,
			i18n.ECLReverseButton, reason)
		form.Title = ds.M(i18n.ECLReverseTitle)
		forms = append(forms, form)
	}
	return runDecisions(i18n.ECLActions, p.Why, forms)
}

// creditLossFacts are the run's counts and totals, the matrix version it
// used, who computed, posted and reversed it, and its entries.
func creditLossFacts(p CreditLossPage) ds.Facts {
	f := ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.ECLMatrixVersion), Value: number(p.MatrixVersion)},
		{Label: ds.M(i18n.ECLCustomers), Value: number(p.Customers)},
		{Label: ds.M(i18n.ECLItems), Value: number(p.Items)},
		{Label: ds.M(i18n.ECLOpen), Value: money(p.Open)},
		{Label: ds.M(i18n.ECLCredit), Value: money(p.Credit)},
		{Label: ds.M(i18n.ECLComputedBy), Value: principal(p.CreatedBy)},
		{Label: ds.M(i18n.ECLComputedAt), Value: ds.DateTime(p.CreatedAt)},
	}}
	if p.PostedAt != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ECLPostedBy), Value: principal(p.PostedBy)},
			ds.Fact{Label: ds.M(i18n.ECLPostedAt), Value: ds.DateTime(*p.PostedAt)},
			ds.Fact{Label: ds.M(i18n.ECLEntry), Value: creditLossEntry(p.Entry)})
	}
	if p.ReversedAt != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ECLReversedBy), Value: principal(p.ReversedBy)},
			ds.Fact{Label: ds.M(i18n.ECLReversedAt), Value: ds.DateTime(*p.ReversedAt)},
			ds.Fact{Label: ds.M(i18n.ECLReason), Value: ds.Excerpt(p.Reason)},
			ds.Fact{Label: ds.M(i18n.ECLReversalEntry), Value: creditLossEntry(p.ReversalEntry)})
	}
	return f
}

// creditLossEntry is an entry's number, linked where the person may open
// it; none for a change of zero.
func creditLossEntry(e *CreditLossEntry) templ.Component {
	if e == nil {
		return ds.M(i18n.ECLNoEntry)
	}
	return codeLink(e.Number, e.Path)
}

// creditLossMovement is the allowance before, the run's and the change,
// posted or what posting would post; the report's refusal in its place.
func creditLossMovement(p CreditLossPage) templ.Component {
	if p.ReportError != nil {
		return RefusalMessage(*p.ReportError)
	}
	previous := templ.Component(ds.M(i18n.ECLNoPrevious))
	if p.Previous != nil {
		previous = money(*p.Previous)
	}
	f := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.ECLPrevious), Value: previous}}}
	if p.PreviousKeyDate != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ECLPreviousKeyDate), Value: ds.Date(*p.PreviousKeyDate)})
	}
	f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ECLAllowance), Value: money(p.Allowance)})
	if p.Change != nil {
		state := i18n.ECLChangePending
		if p.Posted {
			state = i18n.ECLChangePosted
		}
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.ECLChange), Value: ds.Group(money(*p.Change), ds.Value(" "), ds.M(state))})
	}
	return f
}

// creditLossReport is a row per bucket and group, adding up to the run's
// totals.
func creditLossReport(p CreditLossPage) templ.Component {
	if p.ReportError != nil {
		return RefusalMessage(*p.ReportError)
	}
	t := ds.Table{Caption: ds.M(i18n.ECLReportTitle),
		Columns: columns([]i18n.Key{i18n.ECLBucket, i18n.ECLGroup, i18n.ECLCustomers, i18n.ECLItems, i18n.ECLOpen,
			i18n.ECLCredit, i18n.ECLBase, i18n.ECLRate, i18n.ECLAllowance}, i18n.ECLCustomers, i18n.ECLItems,
			i18n.ECLOpen, i18n.ECLCredit, i18n.ECLBase, i18n.ECLRate, i18n.ECLAllowance),
		Empty: ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.ECLCustomersNone)}, Density: "compact"}
	for _, r := range p.Report {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{receivableBucketLabel(r.Bucket), lossGroupName(LossRateRow{Code: r.Group}),
			number(r.Customers), number(r.Items), money(r.Open), money(r.Credit), money(r.Base), ds.Number(r.Rate), money(r.Allowance)}})
	}
	return t
}

// creditLossCustomers are the run's customers a page at a time; the API's
// refusal in their place.
func creditLossCustomers(p CreditLossPage) templ.Component {
	if p.CustomersError != nil {
		return RefusalMessage(*p.CustomersError)
	}
	t := ds.Table{Caption: ds.M(i18n.ECLCustomersTitle),
		Columns: columns([]i18n.Key{i18n.ReceivableCustomer, i18n.ECLGroup, i18n.ECLItems, i18n.ECLOpen, i18n.ECLCredit,
			i18n.ECLBase, i18n.ECLAllowance}, i18n.ECLItems, i18n.ECLOpen, i18n.ECLCredit, i18n.ECLBase,
			i18n.ECLAllowance),
		Empty:      ds.Empty{Icon: "people", Title: ds.M(i18n.ECLCustomersNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: p.More}}
	for _, c := range p.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{partyCell(c.Customer), lossGroupName(LossRateRow{Code: c.Group}), number(c.Items),
			money(c.Open), money(c.Credit), money(c.Base), money(c.Allowance)}})
	}
	return t
}
