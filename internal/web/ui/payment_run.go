package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Run is one payment run (ADR-0052 §2, T73f) on the document template
// (ADR-0085): its number, status and summary in the header, then its
// operation's progress, its release's second approval, the person's
// decisions on it, its payments, what it left out and its bank files.
func Run(s Shell, rp RunPage) templ.Component {
	return Screen(s, runDocument(rp))
}

// runDocument fills the document: a notice of what was just done and the
// API's refusal of what was asked, then the run's sections in the order a
// run goes through them.
func runDocument(rp RunPage) ds.DocumentPage {
	var notices, body []templ.Component
	if rp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(rp.Done)})
	}
	if rp.Refusal != nil {
		notices = append(notices, RefusalMessage(*rp.Refusal))
	}
	if rp.Why != "" || len(rp.Actions) > 0 {
		body = append(body, runActions(rp))
	}
	if rp.Progress != "" {
		body = append(body, ProgressLink(rp.Progress))
	}
	if rp.Approval != nil {
		body = append(body, approvalCard(*rp.Approval))
	}
	body = append(body, paymentsCard(rp))
	if !rp.Building {
		body = append(body, exclusionsCard(rp))
	}
	if rp.Files != "" {
		body = append(body, FilesLink(rp.Files))
	}
	return ds.DocumentPage{Header: runPageHeader(rp), Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// runCrumbs is where a page of a run is: the runs' list, the run's page
// (by path, for the pages under it), and the page itself.
func runCrumbs(run string, page ds.Msg) ds.Breadcrumb {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.JobPayments), Href: PaymentsPath}}
	if run != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.M(i18n.RunTitle), Href: run})
	}
	return append(crumbs, ds.Crumb{Label: page})
}

// runPageHeader is the run's header: its number and status, and its
// summary as the key facts.
func runPageHeader(rp RunPage) ds.PageHeader {
	h := rp.Header
	var facts []ds.Fact
	if h.Company != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: party(h.Company)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.RunBank), Value: runBank(h.Bank)}, ds.Fact{Label: ds.M(i18n.RunDate), Value: ds.Date(h.RunDate)},
		ds.Fact{Label: ds.M(i18n.RunDueBy), Value: ds.Date(h.DueBy)}, ds.Fact{Label: ds.M(i18n.RunTotal), Value: money(h.Total)},
		ds.Fact{Label: ds.M(i18n.RunProposedBy), Value: principal(h.ProposedBy)})
	if h.DecidedBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RunDecidedBy), Value: principal(*h.DecidedBy)})
	}
	if h.DecidedAt != nil {
		// The day in UTC, as before the move: no screen states a time's zone yet.
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RunDecidedAt), Value: ds.Date(h.DecidedAt.UTC())})
	}
	return ds.PageHeader{Breadcrumb: runCrumbs("", ds.Raw(rp.Number)), Title: ds.M(i18n.RunTitle), Code: rp.Number,
		Status: labelTag(h.Status, runTone(h.Status)), Facts: ds.Facts{Items: facts}}
}

// runActions are the person's decisions on the run in its status, or why
// there are none.
func runActions(rp RunPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.RunActionsTitle)}
	if rp.Why != "" {
		d.Note = ds.Note{Body: ds.M(rp.Why)}
	}
	for _, f := range rp.Actions {
		d.Forms = append(d.Forms, runFormView(f))
	}
	return d
}

// runFormView is one decision on a run: a real form posting the CSRF
// token, the run's (or the bank file's) ETag as If-Match and the form's
// own idempotency key, with its reason or comment where it takes one. Its
// button is named by id, so focus stays on it across a swap.
func runFormView(f RunForm) ds.ActionForm {
	spec := runSpecs[f.Verb]
	form := ds.ActionForm{ID: f.ID, Action: f.Action, CSRF: f.CSRF, Help: ds.M(spec.Hint),
		Hidden: sentHidden(f.ETag, f.Key)}
	if f.File != "" {
		form.Hidden = append(form.Hidden, ds.Hidden{Name: FieldBankFile, Value: f.File})
	}
	if spec.Text != "" {
		form.Fields = []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: f.ID + "-text", Name: FieldComment, Label: ds.M(spec.Text),
			Help: ds.M(spec.TextHint), Value: f.Text, Required: spec.Required, Optional: !spec.Required}, f.TextError)}
	}
	button := ds.Button{Label: ds.M(spec.Button), Submit: true, Attrs: templ.Attributes{"id": f.ID + "-button"}}
	if spec.Primary {
		button.Kind = ds.Primary
	}
	form.Submit = button
	return form
}

// approvalCard is the run's request for a second person's approval of its
// release: its state, the total it was asked for, who approved it and
// when, and the request in the inbox, where it is decided.
func approvalCard(a ReleaseApproval) ds.Card {
	facts := []ds.Fact{{Label: ds.M(i18n.RunApprovalState), Value: labelTag(a.Status, releaseTone(a.Status))},
		{Label: ds.M(i18n.RunApprovalTotal), Value: money(a.Requested)}}
	if a.ApprovedBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RunApprovalBy), Value: principal(*a.ApprovedBy)})
	}
	if a.ApprovedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RunApprovalAt), Value: ds.Date(a.ApprovedAt.UTC())})
	}
	body := []templ.Component{ds.Note{Body: ds.M(i18n.RunApprovalLead)}, ds.Facts{Items: facts}}
	if a.Pending {
		body = append(body, ds.Note{Body: ds.M(i18n.RunApprovalWaits), Muted: true})
	}
	return ds.Card{Title: ds.M(i18n.RunApprovalTitle), Body: ds.Group(body...),
		Foot: ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: a.Request, Standalone: true}}
}

// paymentsCard is the run's payments a page at a time, once its proposal
// is built; the API's refusal to list them in their place.
func paymentsCard(rp RunPage) ds.Card {
	c := ds.Card{Title: ds.M(i18n.RunPaymentsTitle)}
	switch {
	case rp.Building:
		c.Body = ds.Note{Body: ds.M(i18n.RunPaymentsBuilding)}
	case rp.PaymentsError != nil:
		c.Body = RefusalMessage(*rp.PaymentsError)
	default:
		c.Body = paymentsTable(rp.Payments, rp.PaymentsMore)
	}
	return c
}

// paymentsTable is a page of payments: to whom, from which house bank,
// what each pays and deducts, how, and whether it is posted.
func paymentsTable(payments []PaymentView, more string) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RunPaymentsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.PaySupplier)}, {Label: ds.M(i18n.RunBank)}, {Label: ds.M(i18n.PayAmount), Numeric: true},
			{Label: ds.M(i18n.PayDiscount), Numeric: true}, {Label: ds.M(i18n.PayWithholding), Numeric: true}, {Label: ds.M(i18n.PayMethod)},
			{Label: ds.M(i18n.PayItems), Numeric: true}, {Label: ds.M(i18n.PayEndToEnd)}, {Label: ds.M(i18n.PayPosted)}},
		Empty:      ds.Empty{Icon: "payment", Title: ds.M(i18n.RunPaymentsNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: more},
	}
	for _, pv := range payments {
		supplier, posted := party(pv.Supplier), ds.M(i18n.PayPostedNo)
		if pv.DownPayment {
			supplier = ds.Group(supplier, ds.Value(" "), ds.Tag{Label: ds.M(i18n.PayDownPayment), Small: true})
		}
		if pv.Posted {
			posted = ds.M(i18n.PayPostedYes)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{supplier, code(pv.Bank), money(pv.Amount), optionalMoney(pv.Discount),
			optionalMoney(pv.Withholding), code(pv.Method), number(pv.Items), ds.Code(pv.EndToEnd), posted}})
	}
	return t
}

// exclusionsCard is what the run left out and why, a page at a time; the
// API's refusal to list it in its place.
func exclusionsCard(rp RunPage) ds.Card {
	c := ds.Card{Title: ds.M(i18n.RunExclusionsTitle)}
	if rp.ExclusionsError != nil {
		c.Body = RefusalMessage(*rp.ExclusionsError)
		return c
	}
	t := ds.Table{
		Caption: ds.M(i18n.RunExclusionsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.PaySupplier)}, {Label: ds.M(i18n.ExclusionReason)}, {Label: ds.M(i18n.ExclusionAmount), Numeric: true},
			{Label: ds.M(i18n.ExclusionRequest)}},
		Empty:      ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.RunExclusionsNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: rp.ExclusionsMore},
	}
	for _, ex := range rp.Exclusions {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{party(ex.Supplier), labelMsg(ex.Reason), money(ex.Amount), code(ex.DownPayment)}})
	}
	c.Body = t
	return c
}

// FilesLink is where a released run's bank files are shown: a link, which
// htmx replaces with the files' section itself once the page loaded.
func FilesLink(path string) templ.Component {
	return ds.Live{Get: path, Body: ds.Link{Label: ds.M(i18n.RunFilesShow), Href: path, Standalone: true}}
}

// FilesSection is the run's bank files in the run's page, each with its
// transmission while it may be sent, or why there are none.
func FilesSection(v FilesView) templ.Component {
	return ds.Card{Title: ds.M(i18n.RunFilesTitle), Body: filesBody(v)}
}

// FilesPage is a run's bank files as a page of their own, for a browser
// without htmx.
func FilesPage(s Shell, v FilesView) templ.Component {
	title := ds.M(i18n.RunFilesTitle)
	return Screen(s, ds.DocumentPage{Header: ds.PageHeader{Breadcrumb: runCrumbs(v.Run, title), Title: title}, Body: ds.Card{Body: filesBody(v)}})
}

// filesBody are the files, the API's refusal to list them, or that the
// run has none yet.
func filesBody(v FilesView) templ.Component {
	switch {
	case v.Error != nil:
		return RefusalMessage(*v.Error)
	case len(v.Files) == 0:
		return ds.Note{Body: ds.M(i18n.RunFilesNone)}
	}
	t := ds.Table{
		Caption: ds.M(i18n.RunFilesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.FileFormat)}, {Label: ds.M(i18n.FileMethod)}, {Label: ds.M(i18n.FileStatus)}, {Label: ds.M(i18n.FileCreated)},
			{Label: ds.M(i18n.FileDownload), Hidden: true}, {Label: ds.M(i18n.FileTransmit), Hidden: true}},
	}
	var reports []templ.Component
	if v.Refusal != nil {
		reports = append(reports, RefusalMessage(*v.Refusal))
	}
	for _, f := range v.Files {
		var transmit, download templ.Component
		if f.Transmit != nil {
			transmit = runFormView(*f.Transmit)
		}
		if f.Download != "" {
			download = ds.Button{Label: ds.M(i18n.FileDownload), Kind: ds.Subtle, Size: "xs", Icon: "arrow-download", Href: f.Download,
				Attrs: templ.Attributes{"download": true}}
		}
		if f.Report != nil {
			reports = append(reports, fileReportForm(*f.Report))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(f.Format), code(f.Method), labelTag(f.Status, fileTone(f.Status)),
			ds.Date(f.Created.UTC()), download, transmit}})
	}
	return ds.Group(append([]templ.Component{t}, reports...)...)
}
