package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Disputes is the dispute cases' list on the list template (ADR-0085):
// the cases by status as tabs, filtered by company in a plain GET form,
// the latest first, each linked to its page.
func Disputes(s Shell, l DisputeList) templ.Component {
	return Screen(s, disputesPage(l))
}

// disputesPage fills the list.
func disputesPage(l DisputeList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.CollectionDisputesTitle), Sub: ds.M(i18n.CollectionDisputesLead),
			Tabs: statusTabs(i18n.CollectionStatusNav, l.Tabs)},
		Filters: ds.FilterBar{Action: DisputesPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}, Clear: DisputesFor(statusOnly(l.Status))},
	}
	if l.Companies != nil {
		p.Filters.Fields = append(p.Filters.Fields, companyChoice("disputes-company", l.Companies))
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CollRecDisputesNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.CollectionDisputesRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = disputesTable(l)
	}
	return p
}

// disputesTable is a page of cases.
func disputesTable(l DisputeList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CollectionDisputesTitle),
		Columns: columns([]i18n.Key{i18n.CollectionDocument, i18n.CollectionCustomer, i18n.CollectionDisputedAmount, i18n.CollectionReason,
			i18n.CollectionAssignee, i18n.CollectionStatus, i18n.CollectionOpened}, i18n.CollectionDisputedAmount),
		Empty:      ds.Empty{Icon: "scales", Title: ds.M(i18n.CollectionDisputesEmpty), Body: ds.M(i18n.CollectionDisputesEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{dunningDocument(DunningItemRow{Document: r.Document, Reference: r.Reference}),
			partyCell(PartyName{Number: r.Customer, Name: r.CustomerName}), money(r.Disputed), ds.Excerpt(r.Reason), party(r.Assignee), labelTag(r.Status, disputeTone(r.Status)),
			ds.Date(r.Opened.UTC())}})
	}
	return t
}

// disputeTone is the tone of a case's status; the word says it.
func disputeTone(l Label) string {
	switch l.Key {
	case i18n.CollectionCaseOpen:
		return ds.Warning
	case i18n.CollectionCaseAccepted:
		return ds.Success
	default:
		return ds.Neutral
	}
}

// Dispute is one dispute case on the document template (ADR-0085): its
// customer, document and status in the header, what was done or refused,
// the person's decisions while it is open, its outcome once closed, and
// its items with what was accepted of each.
func Dispute(s Shell, dp DisputePage) templ.Component {
	return Screen(s, disputeDocument(dp))
}

// disputeDocument fills the document.
func disputeDocument(dp DisputePage) ds.DocumentPage {
	c := dp.Case
	var notices, body []templ.Component
	if dp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(dp.Done)})
	}
	if dp.Refusal != nil {
		notices = append(notices, RefusalMessage(*dp.Refusal))
	}
	if dp.Why != "" || dp.Resolve != nil || dp.Close != nil || dp.Update != nil {
		body = append(body, disputeActions(dp))
	}
	body = append(body, ds.Card{Title: ds.M(i18n.CollectionCaseTitle), Body: disputeFacts(c)})
	if c.ClosedAt != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.CollectionOutcomeTitle), Body: disputeOutcome(c)})
	}
	return ds.DocumentPage{Header: disputeHeader(c), Notice: ds.Group(notices...), Body: ds.Group(body...), Lines: disputeLines(c)}
}

// disputeHeader is the top of a case's page.
func disputeHeader(c DisputeCaseView) ds.PageHeader {
	return ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNavDisputes), Href: DisputesPath}, {Label: ds.Raw(c.Document)}},
		Title: ds.M(i18n.CollectionCaseTitle), Code: c.Document, Status: labelTag(c.Status, disputeTone(c.Status)),
		Facts: ds.Facts{Items: []ds.Fact{
			{Label: ds.M(i18n.CollectionCompany), Value: named(c.Company, c.CompanyName)},
			{Label: ds.M(i18n.CollectionCustomer), Value: ds.Party{Name: c.CustomerName, Number: c.Customer, Href: c.CustomerPath}},
			{Label: ds.M(i18n.CollectionDisputedAmount), Value: money(c.Disputed)},
			{Label: ds.M(i18n.CollectionLocalAmount), Value: money(c.LocalDisputed)},
			{Label: ds.M(i18n.CollectionOpened), Value: ds.Date(c.Opened.UTC())},
		}}}
}

// disputeFacts are what the customer disputes and who works the case.
func disputeFacts(c DisputeCaseView) ds.Facts {
	reference, note := templ.Component(none), templ.Component(none)
	if c.Reference != "" {
		reference = ds.Data(c.Reference)
	}
	if c.Note != "" {
		note = ds.Data(c.Note)
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.CollectionDocument), Value: code(c.Document)},
		{Label: ds.M(i18n.CollectionReference), Value: reference},
		{Label: ds.M(i18n.ShortDisputePayment), Value: optionalCodeLink(c.Payment, c.PaymentPath)},
		{Label: ds.M(i18n.CollectionReason), Value: ds.Data(c.Reason)},
		{Label: ds.M(i18n.CollectionAssignee), Value: party(c.Assignee)},
		{Label: ds.M(i18n.CollectionNote), Value: note},
	}}
}

// disputeOutcome is how the case was closed: by whom and when, the reason,
// and, resolved, what was accepted and the documents that credited it.
func disputeOutcome(c DisputeCaseView) ds.Facts {
	facts := []ds.Fact{
		{Label: ds.M(i18n.CollectionClosedBy), Value: party(c.ClosedBy)},
		{Label: ds.M(i18n.CollectionClosedAt), Value: ds.Date(c.ClosedAt.UTC())},
		{Label: ds.M(i18n.CollectionReason), Value: ds.Data(c.CloseReason)},
	}
	if c.Resolution.Raw != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CollectionResolution), Value: labelMsg(c.Resolution)},
			ds.Fact{Label: ds.M(i18n.CollectionAcceptedAmount), Value: optionalMoney(c.Accepted)},
			ds.Fact{Label: ds.M(i18n.CollectionLocalAccepted), Value: optionalMoney(c.LocalAccepted)},
			ds.Fact{Label: ds.M(i18n.CollectionPostingDate), Value: optionalDate(c.PostingDate)})
	}
	if c.WriteOff != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.CollectionWriteOffEntry), Value: ds.Code(c.WriteOff)})
	}
	return ds.Facts{Rows: true, Items: facts}
}

// disputeLines are the case's items: the journal line each disputes, the
// amounts disputed and accepted, and the credit memo that resolved it.
func disputeLines(c DisputeCaseView) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.CollectionCaseItems),
		Columns: columns([]i18n.Key{i18n.CollectionItemNo, i18n.CollectionDocument, i18n.CollectionDisputedAmount, i18n.CollectionLocalAmount,
			i18n.CollectionAcceptedAmount, i18n.CollectionCreditMemo},
			i18n.CollectionItemNo, i18n.CollectionDisputedAmount, i18n.CollectionLocalAmount, i18n.CollectionAcceptedAmount),
		Density: "compact",
	}
	for _, it := range c.Items {
		memo := templ.Component(none)
		if it.MemoNumber != "" {
			memo = codeLink(it.MemoNumber, it.Memo)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), dunningDocument(DunningItemRow{Document: it.Document, Reference: it.Reference}),
			money(it.Disputed), money(it.LocalDisputed), optionalMoney(it.Accepted), memo}})
	}
	return &ds.LineItems{Table: t}
}

// disputeActions are the person's decisions on the open case, or why
// there are none: resolving it by credit memo or write-off is the page's
// primary action; closing it without posting asks for its outcome and a
// reason, in a danger form that says what follows.
func disputeActions(dp DisputePage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.CollectionActionsTitle)}
	if dp.Why != "" {
		d.Note = ds.Note{Body: ds.M(dp.Why)}
	}
	if dp.Resolve != nil {
		d.Forms = append(d.Forms, disputeResolveForm(*dp.Resolve))
	}
	if dp.Update != nil {
		d.Forms = append(d.Forms, disputeUpdateForm(*dp.Update))
	}
	if dp.Close != nil {
		d.Forms = append(d.Forms, disputeCloseForm(*dp.Close))
	}
	return d
}

// disputeResolveForm resolves the case: the resolution, the reason, an
// optional posting date and the amount accepted of each item, none typed
// accepting every item in full.
func disputeResolveForm(f DisputeResolveForm) ds.ActionForm {
	resolutions := []ds.Option{{Value: "", Label: ds.M(i18n.CollectionChoose)}}
	for _, r := range []struct {
		value string
		label i18n.Key
	}{{"credit_memo", i18n.CollectionCreditMemoResolution}, {"write_off", i18n.CollectionWriteOff}} {
		resolutions = append(resolutions, ds.Option{Value: r.value, Label: ds.M(r.label), Selected: f.Resolution == r.value})
	}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "case-resolution", Name: FieldResolution, Label: ds.M(i18n.CollectionResolution), Options: resolutions,
			Required: true}, f.ResolutionError),
		msgError(ds.Field{Kind: ds.TextAreaField, ID: "case-resolve-text", Name: FieldComment, Label: ds.M(i18n.CollectionReason),
			Help: ds.M(i18n.ActionReasonHint), Value: f.Reason, Required: true}, f.ReasonError),
		msgError(ds.Field{Kind: ds.DateField, ID: "case-posting-date", Name: FieldPostingDate, Label: ds.M(i18n.CollectionPostingDate),
			Help: ds.M(i18n.CollectionPostingDateHint), Value: f.PostingDate, Optional: true}, f.DateError),
	}
	for _, it := range f.Items {
		no := strconv.Itoa(int(it.No))
		fields = append(fields, msgError(ds.Field{Kind: ds.AmountField, ID: "case-accepted-" + no, Name: FieldAccepted + no,
			Label: ds.M(i18n.CollectionAcceptedOf, it.No, it.Document), Help: ds.M(i18n.CollectionAcceptedHint), Value: it.Value, Unit: it.Currency,
			Optional: true}, it.Error))
	}
	return ds.ActionForm{ID: "case-resolve", Action: f.Action, CSRF: f.CSRF, Title: ds.M(i18n.CollectionResolveTitle), Help: ds.M(i18n.CollectionResolveHint),
		Hidden: append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldCurrency, Value: f.Currency}), Fields: fields,
		Submit: ds.Button{Label: ds.M(i18n.CollectionResolveButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "case-resolve-button"}}}
}

// disputeCloseForm closes the case as accepted or rejected with a reason,
// posting nothing.
func disputeCloseForm(f DisputeCloseForm) ds.ActionForm {
	outcomes := []ds.Option{{Value: "", Label: ds.M(i18n.CollectionChoose)}}
	for _, o := range []struct {
		value string
		label i18n.Key
	}{{"rejected", i18n.CollectionCaseRejected}, {"accepted", i18n.CollectionCaseAccepted}} {
		outcomes = append(outcomes, ds.Option{Value: o.value, Label: ds.M(o.label), Selected: f.Outcome == o.value})
	}
	return ds.ActionForm{ID: "case-close", Action: f.Action, CSRF: f.CSRF, Title: ds.M(i18n.CollectionCloseTitle), Help: ds.M(i18n.CollectionCloseHint),
		Hidden: sentHidden(f.ETag, f.Key),
		Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.SelectField, ID: "case-outcome", Name: FieldOutcome, Label: ds.M(i18n.CollectionOutcome), Options: outcomes,
				Required: true}, f.OutcomeError),
			msgError(ds.Field{Kind: ds.TextAreaField, ID: "case-close-text", Name: FieldComment, Label: ds.M(i18n.CollectionReason),
				Help: ds.M(i18n.ActionReasonHint), Value: f.Reason, Required: true}, f.ReasonError)},
		Submit: ds.Button{Label: ds.M(i18n.CollectionCloseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "case-close-button"}}}
}
