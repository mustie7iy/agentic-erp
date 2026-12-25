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
		Header: runHeader(runHead{list: i18n.CreditLossTitle, href: CreditLossesPath, one: i18n.CreditLossOne, code: p.Company,
			status: creditLossStatus(p.Status), keyDate: i18n.CreditLossKeyDate, day: p.KeyDate, figure: i18n.CreditLossBase, value: p.Base,
			total: i18n.CreditLossAllowance, sum: p.Allowance}),
		Notice: doneOrRefused("credit-loss-done", p.Done, p.Refusal),
		Body: ds.Group(creditLossDecisions(p), ds.Card{Title: ds.M(i18n.CreditLossFactsTitle), Body: creditLossFacts(p)},
			ds.Card{Title: ds.M(i18n.CreditLossMovementTitle), Body: creditLossMovement(p)},
			ds.Card{Title: ds.M(i18n.CreditLossReportTitle), Body: creditLossReport(p)},
			ds.Card{Title: ds.M(i18n.CreditLossCustomersTitle), Body: creditLossCustomers(p)}),
	}
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.CreditLossMatrixTitle), Href: p.Matrix}}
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
		forms = append(forms, runButton("credit-loss-post", *p.Post, i18n.CreditLossPostHelp, i18n.CreditLossPostButton))
	}
	if f := p.Reverse; f != nil {
		reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "credit-loss-reason", Name: FieldLossReason, Label: ds.M(i18n.CreditLossReason),
			Value: f.Reason, Required: true}, f.ReasonError)
		form := dangerFieldForm("credit-loss-reverse", f.Action, f.CSRF, sentHidden(f.ETag, f.Key), i18n.CreditLossReverseHelp,
			i18n.CreditLossReverseButton, reason)
		form.Title = ds.M(i18n.CreditLossReverseTitle)
		forms = append(forms, form)
	}
	return runDecisions(i18n.CreditLossActions, p.Why, forms)
}

// creditLossFacts are the run's counts and totals, the matrix version it
// used, who computed, posted and reversed it, and its entries.
func creditLossFacts(p CreditLossPage) ds.Facts {
	f := ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.CreditLossMatrixVersion), Value: number(p.MatrixVersion)},
		{Label: ds.M(i18n.CreditLossCustomers), Value: number(p.Customers)},
		{Label: ds.M(i18n.CreditLossItems), Value: number(p.Items)},
		{Label: ds.M(i18n.CreditLossOpen), Value: money(p.Open)},
		{Label: ds.M(i18n.CreditLossCredit), Value: money(p.Credit)},
		{Label: ds.M(i18n.CreditLossComputedBy), Value: principal(p.CreatedBy)},
		{Label: ds.M(i18n.CreditLossComputedAt), Value: ds.DateTime(p.CreatedAt)},
	}}
	if p.PostedAt != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.CreditLossPostedBy), Value: principal(p.PostedBy)},
			ds.Fact{Label: ds.M(i18n.CreditLossPostedAt), Value: ds.DateTime(*p.PostedAt)},
			ds.Fact{Label: ds.M(i18n.CreditLossEntry), Value: creditLossEntry(p.Entry)})
	}
	if p.ReversedAt != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.CreditLossReversedBy), Value: principal(p.ReversedBy)},
			ds.Fact{Label: ds.M(i18n.CreditLossReversedAt), Value: ds.DateTime(*p.ReversedAt)},
			ds.Fact{Label: ds.M(i18n.CreditLossReason), Value: ds.Excerpt(p.Reason)},
			ds.Fact{Label: ds.M(i18n.CreditLossReversalEntry), Value: creditLossEntry(p.ReversalEntry)})
	}
	return f
}

// creditLossEntry is an entry's number, linked where the person may open
// it; none for a change of zero.
func creditLossEntry(e *CreditLossEntry) templ.Component {
	if e == nil {
		return ds.M(i18n.CreditLossNoEntry)
	}
	return codeLink(e.Number, e.Path)
}

// creditLossMovement is the allowance before, the run's and the change,
// posted or what posting would post; the report's refusal in its place.
func creditLossMovement(p CreditLossPage) templ.Component {
	if p.ReportError != nil {
		return RefusalMessage(*p.ReportError)
	}
	previous := templ.Component(ds.M(i18n.CreditLossNoPrevious))
	if p.Previous != nil {
		previous = money(*p.Previous)
	}
	f := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.CreditLossPrevious), Value: previous}}}
	if p.PreviousKeyDate != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.CreditLossPreviousKeyDate), Value: ds.Date(*p.PreviousKeyDate)})
	}
	f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.CreditLossAllowance), Value: money(p.Allowance)})
	if p.Change != nil {
		state := i18n.CreditLossChangePending
		if p.Posted {
			state = i18n.CreditLossChangePosted
		}
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.CreditLossChange), Value: ds.Group(money(*p.Change), ds.Value(" "), ds.M(state))})
	}
	return f
}

// creditLossReport is a row per bucket and group, adding up to the run's
// totals.
func creditLossReport(p CreditLossPage) templ.Component {
	if p.ReportError != nil {
		return RefusalMessage(*p.ReportError)
	}
	t := ds.Table{Caption: ds.M(i18n.CreditLossReportTitle),
		Columns: columns([]i18n.Key{i18n.CreditLossBucket, i18n.CreditLossGroup, i18n.CreditLossCustomers, i18n.CreditLossItems, i18n.CreditLossOpen,
			i18n.CreditLossCredit, i18n.CreditLossBase, i18n.CreditLossRate, i18n.CreditLossAllowance}, i18n.CreditLossCustomers, i18n.CreditLossItems,
			i18n.CreditLossOpen, i18n.CreditLossCredit, i18n.CreditLossBase, i18n.CreditLossRate, i18n.CreditLossAllowance),
		Empty: ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.CreditLossCustomersNone)}, Density: "compact"}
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
	t := ds.Table{Caption: ds.M(i18n.CreditLossCustomersTitle),
		Columns: columns([]i18n.Key{i18n.ReceivableCustomer, i18n.CreditLossGroup, i18n.CreditLossItems, i18n.CreditLossOpen, i18n.CreditLossCredit,
			i18n.CreditLossBase, i18n.CreditLossAllowance}, i18n.CreditLossItems, i18n.CreditLossOpen, i18n.CreditLossCredit, i18n.CreditLossBase,
			i18n.CreditLossAllowance),
		Empty:      ds.Empty{Icon: "people", Title: ds.M(i18n.CreditLossCustomersNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: p.More}}
	for _, c := range p.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{partyCell(c.Customer), lossGroupName(LossRateRow{Code: c.Group}), number(c.Items),
			money(c.Open), money(c.Credit), money(c.Base), money(c.Allowance)}})
	}
	return t
}
