package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A draft return and a prepared return (ADR-0049 §11) on the document
// template (ADR-0085). Both show the return's boxes as the API gives
// them: the country pack's codes and labels, which are data and never
// translated, and the API's amounts, none computed here.

// TaxDraft is a registration's draft return of a period: its boxes, the
// items a box sums when one is asked for, and the form that prepares the
// return for a person who may.
func TaxDraft(s Shell, dp TaxDraftPage) templ.Component {
	return Screen(s, taxDraftDocument(dp))
}

// taxDraftDocument fills the document: the refusals as its notices, then
// the draft's sections.
func taxDraftDocument(dp TaxDraftPage) ds.DocumentPage {
	title := ds.M(i18n.TaxDraftTitle)
	var notices []templ.Component
	if dp.PrepareRefusal != nil {
		notices = append(notices, RefusalMessage(*dp.PrepareRefusal))
	}
	switch {
	case dp.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.TaxDraftRefusedTitle), Body: ds.M(i18n.TaxPeriodInvalid)})
	case dp.NotEnded:
		notices = append(notices, ds.Message{ID: "tax-draft-not-ended", Title: ds.M(i18n.TaxDraftNotEndedTitle), Body: ds.M(i18n.TaxDraftNotEnded)})
	case dp.Refusal != nil:
		notices = append(notices, RefusalMessage(*dp.Refusal))
	}
	if dp.Draft == nil {
		return ds.DocumentPage{
			Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.TaxNav), Href: TaxPath},
				{Label: ds.M(i18n.TaxRegistrationTitle), Href: dp.Registration}, {Label: title}}, Title: title},
			Notice: ds.Group(notices...),
		}
	}
	d := *dp.Draft
	body := []templ.Component{ds.Note{Body: ds.M(i18n.TaxDraftLead), Muted: true}, taxPriorCard(d.Prior)}
	if dp.Prepare != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.TaxPrepareTitle), Body: taxPrepareForm(*dp.Prepare)})
	}
	if dp.Items != nil {
		body = append(body, taxItemsCard(*dp.Items))
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: taxCrumbs(d.Registration, d.Code, title), Title: title, Code: d.Code, Facts: ds.Facts{Items: taxFacts(d)}},
		Notice: ds.Group(notices...),
		Lines:  new(taxBoxes(d.Boxes, false)),
		Body:   ds.Group(body...),
	}
}

// taxFacts are a return's key facts, as the API gives them: the return's
// name is the country pack's, shown as data.
func taxFacts(d TaxSummary) []ds.Fact {
	return []ds.Fact{
		{Label: ds.M(i18n.TaxReturnType), Value: code(d.ReturnType)},
		{Label: ds.M(i18n.TaxReturnName), Value: ds.Data(d.ReturnName)},
		{Label: ds.M(i18n.TaxPeriodStart), Value: ds.Date(d.Start)},
		{Label: ds.M(i18n.TaxPeriodEnd), Value: ds.Date(d.End)},
		{Label: ds.M(i18n.TaxPack), Value: ds.Group(code(d.PackCountry), ds.Value(" "), code(d.PackVersion))},
		{Label: ds.M(i18n.TaxCurrency), Value: code(d.Currency)},
		{Label: ds.M(i18n.TaxItemCount), Value: ds.Count(d.Items)},
	}
}

// taxPriorCard are the items dated before the period: how many, their
// tax, the country pack's threshold when it sets one, and whether the
// API says they are above it.
func taxPriorCard(p TaxPrior) ds.Card {
	above := ds.Tag{Label: ds.M(i18n.TaxNo)}
	if p.Above {
		above = ds.Tag{Label: ds.M(i18n.TaxYes), Tone: ds.Warning}
	}
	facts := []ds.Fact{{Label: ds.M(i18n.TaxPriorItems), Value: ds.Count(p.Items)}, {Label: ds.M(i18n.TaxPriorTax), Value: money(p.Tax)}}
	if p.Threshold != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxPriorThreshold), Value: money(*p.Threshold)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxPriorAbove), Value: above})
	return ds.Card{Title: ds.M(i18n.TaxPriorTitle), Body: ds.Facts{Items: facts}}
}

// taxBoxes are a return's boxes in the definition's order, each as the
// API gives it; no total is drawn under them, since a return's totals are
// boxes of their own. A prepared return's boxes (snapshot) have the
// period's figure after the return; a draft's selection box links its
// item count to the items.
func taxBoxes(boxes []TaxBox, snapshot bool) ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.TaxBoxesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.TaxBox)}, {Label: ds.M(i18n.TaxBoxLabel)}, {Label: ds.M(i18n.TaxBoxKind)},
			{Label: ds.M(i18n.TaxBoxAmount), Numeric: true}, {Label: ds.M(i18n.TaxBoxPrior), Numeric: true}},
		Empty: ds.Empty{Title: ds.M(i18n.TaxBoxesEmpty)},
	}
	if snapshot {
		t.Columns = append(t.Columns, ds.Column{Label: ds.M(i18n.TaxBoxCorrected), Numeric: true})
	}
	t.Columns = append(t.Columns, ds.Column{Label: ds.M(i18n.TaxBoxItems), Numeric: true})
	for _, b := range boxes {
		cells := []templ.Component{ds.Code(b.Code), ds.Data(b.Label), labelMsg(b.Kind), money(b.Amount), money(b.Prior)}
		if snapshot {
			cells = append(cells, optionalMoney(b.Corrected))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: append(cells, taxBoxItems(b))})
	}
	return ds.LineItems{Table: t}
}

// taxBoxItems is how many items a box sums, the link to them where the
// draft lists them, or the dash for a box computed from others.
func taxBoxItems(b TaxBox) templ.Component {
	switch {
	case b.Items == nil:
		return none
	case b.Drill != "":
		return ds.Link{Label: number(*b.Items), Href: b.Drill}
	}
	return ds.Count(*b.Items)
}

// taxPrepareForm prepares the draft's return: the period and a fresh
// idempotency key, hidden, and the kind. Its button is the page's primary
// action.
func taxPrepareForm(f TaxPrepareForm) ds.ActionForm {
	kinds := []ds.Option{{Value: "original", Label: ds.M(i18n.TaxKindOriginal), Selected: f.Kind != "amendment"},
		{Value: "amendment", Label: ds.M(i18n.TaxKindAmendment), Selected: f.Kind == "amendment"}}
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Help: ds.M(i18n.TaxPrepareHint),
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldPeriodStart, Value: f.Period}},
		Fields: []ds.Field{{Kind: ds.SelectField, ID: "tax-prepare-kind", Name: FieldReturnKind, Label: ds.M(i18n.TaxReturnKind),
			Help: ds.M(i18n.TaxPrepareKindHint), Options: kinds}},
		Submit: ds.Button{Label: ds.M(i18n.TaxPrepareButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "tax-prepare-button"}}}
}

// taxItemsCard is a page of the tax items a box sums, in the API's order,
// each with what it adds to the box; the API's refusal to list them in
// their place.
func taxItemsCard(it TaxItems) ds.Region {
	c := ds.Card{Title: ds.M(i18n.TaxItemsTitle, it.Box)}
	if it.Refusal != nil {
		c.Body = RefusalMessage(*it.Refusal)
		return ds.Region{ID: "tax-items", Body: c}
	}
	t := ds.Table{
		Caption: ds.M(i18n.TaxItemsTitle, it.Box),
		Columns: []ds.Column{{Label: ds.M(i18n.TaxItemDocument)}, {Label: ds.M(i18n.TaxItemNo), Numeric: true}, {Label: ds.M(i18n.TaxItemTaxDate)},
			{Label: ds.M(i18n.TaxItemPosting)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.TaxItemCode)}, {Label: ds.M(i18n.TaxItemComponent)},
			{Label: ds.M(i18n.TaxItemDirection)}, {Label: ds.M(i18n.TaxItemBase), Numeric: true}, {Label: ds.M(i18n.TaxItemTax), Numeric: true},
			{Label: ds.M(i18n.TaxItemRecoverable), Numeric: true}, {Label: ds.M(i18n.TaxItemBoxAmount), Numeric: true}, {Label: ds.M(i18n.TaxItemPrior)}},
		Empty:      ds.Empty{Title: ds.M(i18n.TaxItemsEmpty)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: it.More},
	}
	for _, r := range it.Rows {
		prior := ds.M(i18n.TaxNo)
		if r.Prior {
			prior = ds.M(i18n.TaxYes)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Entry, Cells: []templ.Component{ds.Code(r.Document), number(r.ItemNo), ds.Date(r.TaxDate),
			ds.Date(r.Posting), code(r.CompanyCode), code(r.TaxCode), code(r.Component), labelMsg(r.Direction), money(r.Base), money(r.Tax),
			money(r.Recoverable), money(r.BoxAmount), prior}})
	}
	c.Body = t
	return ds.Region{ID: "tax-items", Body: c}
}

// TaxReturn is one prepared return: its status and facts in the header,
// its boxes as they were when it was prepared, its approval, its filing
// or the decision that ended it, and the person's decisions on it.
func TaxReturn(s Shell, rp TaxReturnPage) templ.Component {
	return Screen(s, taxReturnDocument(rp))
}

// taxReturnDocument fills the document: a notice of what was just done
// and the API's refusal of what was asked, then the return's sections.
func taxReturnDocument(rp TaxReturnPage) ds.DocumentPage {
	var notices []templ.Component
	if rp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(rp.Done)})
	}
	if rp.Refusal != nil {
		notices = append(notices, RefusalMessage(*rp.Refusal))
	}
	body := []templ.Component{taxPriorCard(rp.Summary.Prior)}
	if rp.Request != "" {
		body = append(body, ds.Card{Title: ds.M(i18n.TaxApprovalTitle), Body: ds.Note{Body: ds.M(i18n.TaxApprovalLead)},
			Foot: ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: rp.Request, Standalone: true}})
	}
	if rp.Filing != nil {
		body = append(body, taxFilingCard(*rp.Filing))
	}
	if rp.Decision != nil {
		body = append(body, taxDecisionCard(*rp.Decision))
	}
	if len(rp.Actions) > 0 {
		d := ds.Decisions{Label: ds.M(i18n.TaxActionsTitle)}
		for _, f := range rp.Actions {
			d.Forms = append(d.Forms, taxReturnForm(f))
		}
		body = append([]templ.Component{d}, body...)
	}
	title := ds.M(i18n.TaxReturnTitle)
	return ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: taxCrumbs(rp.Summary.Registration, rp.Summary.Code, title), Title: title, Code: rp.Summary.Code,
			Status: labelTag(rp.Status, taxReturnTone(rp.Status)), Facts: ds.Facts{Items: taxReturnFacts(rp)}},
		Notice: ds.Group(notices...),
		Lines:  new(taxBoxes(rp.Summary.Boxes, true)),
		Body:   ds.Group(body...),
	}
}

// taxReturnFacts are a prepared return's facts: its kind and the return
// it amends, the draft's facts, who prepared and approved it and when
// (the day in UTC: no screen states a time's zone yet), and the hash of
// the items it claimed, its snapshot's evidence.
func taxReturnFacts(rp TaxReturnPage) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.TaxReturnKind), Value: labelMsg(rp.Kind)}}
	if rp.Amends != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxAmends), Value: ds.Link{Label: ds.M(i18n.TaxAmendsOpen), Href: rp.Amends}})
	}
	facts = append(facts, taxFacts(rp.Summary)...)
	facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxPreparedBy), Value: principal(rp.PreparedBy)},
		ds.Fact{Label: ds.M(i18n.TaxPreparedOn), Value: ds.Date(rp.PreparedAt.UTC())})
	if rp.ApprovedBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxApprovedBy), Value: principal(*rp.ApprovedBy)})
	}
	if rp.ApprovedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.TaxApprovedOn), Value: ds.Date(rp.ApprovedAt.UTC())})
	}
	return append(facts, ds.Fact{Label: ds.M(i18n.TaxItemsHash), Value: code(rp.Hash)})
}

// taxFilingCard is the filing a person recorded: the authority's
// confirmation number, which is the authority's text, and its date.
func taxFilingCard(f TaxFiling) ds.Card {
	return ds.Card{Title: ds.M(i18n.TaxFilingTitle), Body: ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.TaxFilingNumber), Value: ds.Data(f.Number)},
		{Label: ds.M(i18n.TaxFiledOn), Value: ds.Date(f.FiledOn)},
		{Label: ds.M(i18n.TaxRecordedBy), Value: principal(f.RecordedBy)},
		{Label: ds.M(i18n.TaxRecordedOn), Value: ds.Date(f.RecordedAt.UTC())},
	}}}
}

// taxDecisionCard is who withdrew or rejected the return, when, and the
// reason they wrote.
func taxDecisionCard(d TaxDecision) ds.Card {
	return ds.Card{Title: ds.M(i18n.TaxDecisionTitle), Body: ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.TaxDecidedBy), Value: principal(d.By)},
		{Label: ds.M(i18n.TaxDecidedOn), Value: ds.Date(d.At.UTC())},
		{Label: ds.M(i18n.TaxDecisionReason), Value: ds.Data(d.Comment)},
	}}}
}

// taxReturnForm is one decision on a return: a real form posting the CSRF
// token, the return's ETag as If-Match and the form's own idempotency
// key. Recording the filing, with the authority's confirmation, is the
// page's primary action; the withdrawal takes a reason.
func taxReturnForm(f TaxReturnForm) ds.ActionForm {
	form := ds.ActionForm{ID: "tax-" + f.Verb, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key)}
	if f.Verb == TaxFile {
		form.Help = ds.M(i18n.TaxFileHint)
		form.Fields = []ds.Field{
			msgError(ds.Field{ID: "tax-file-number", Name: FieldConfirmation, Label: ds.M(i18n.TaxFilingNumber), Help: ds.M(i18n.TaxFileNumberHint),
				Value: f.Number, Required: true}, f.NumberError),
			msgError(ds.Field{Kind: ds.DateField, ID: "tax-file-date", Name: FieldFiledOn, Label: ds.M(i18n.TaxFiledOn),
				Value: f.FiledOn, Required: true}, f.DateError),
		}
		form.Submit = ds.Button{Label: ds.M(i18n.TaxFileButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "tax-file-button"}}
		return form
	}
	form.Help = ds.M(i18n.TaxWithdrawHint)
	reason := commentField("tax-withdraw-text", i18n.TaxWithdrawReason, i18n.ActionReasonHint, f.Text, f.TextError)
	reason.Required = true
	form.Fields = []ds.Field{reason}
	form.Submit = ds.Button{Label: ds.M(i18n.TaxWithdrawButton), Attrs: templ.Attributes{"id": "tax-withdraw-button"}}
	return form
}
