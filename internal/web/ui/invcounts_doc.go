package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// InvCount is one count document on the document template: the posting
// of its differences first for a person who may post them, its facts,
// the document it recounts and the approval its differences wait for,
// the counts to enter while it is counting, its items and their earlier
// counts, and the items to send for a recount.
func InvCount(s Shell, cp InvCountPage) templ.Component {
	return Screen(s, invCountDocument(cp))
}

// invCountDocument fills the document.
func invCountDocument(cp InvCountPage) ds.DocumentPage {
	var body []templ.Component
	if cp.Post != nil { // the decision first, as one row (polish 2)
		body = append(body, ds.Decisions{Label: ds.M(i18n.InvCountPostTitle), Forms: []ds.ActionForm{invCountPostForm(*cp.Post)}})
	}
	if cp.Pending {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "invcount-pending", Title: ds.M(i18n.InvCountPendingTitle), Body: ds.M(i18n.InvCountPendingBody)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.InvCountFactsTitle), Body: ds.Facts{Rows: true, Items: invCountFacts(cp)}})
	body = append(body, journalLinks(journalLink{cp.RecountOfPath, i18n.InvCountRecountOfLink}, journalLink{cp.Approval, i18n.InvCountApprovalLink})...)
	if cp.Enter != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.InvCountEnterTitle), Body: invCountEntryForm(*cp.Enter)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.InvCountItemsTitle), Body: invCountItems(cp.Items)})
	if len(cp.Earlier) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.InvCountEarlierTitle), Body: invCountEarlier(cp.Earlier)})
	}
	if cp.Recount != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.InvCountRecountTitle), Body: invCountRecountForm(*cp.Recount)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.InvCountTitle), Href: CountsPath}, {Label: ds.Raw(cp.Number)}},
			Title:      ds.M(i18n.InvCountDocTitle), Code: cp.Number, Status: invCountStatus(cp.Status, cp.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvCountPlant), Value: ds.Raw(cp.Plant)},
				{Label: ds.M(i18n.InvCountLocation), Value: ds.Raw(cp.Location)}}},
		},
		Notice: journalNotice("invcount-done", cp.Done, cp.Refusal),
		Body:   ds.Group(body...),
	}
}

// invCountFacts are the document's facts: its company, date and the
// document it recounts, and the value its differences wait for approval
// at.
func invCountFacts(cp InvCountPage) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.InvCountCompany), Value: ds.Code(cp.Company)}, {Label: ds.M(i18n.InvCountDate), Value: ds.Date(cp.Date)}}
	if cp.RecountOf != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.InvCountRecountOf), Value: ds.Code(cp.RecountOf)})
	}
	if cp.ApprovalValue != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.InvCountApprovalValue), Value: money(*cp.ApprovalValue)})
	}
	return facts
}

// invCountItems are the document's items: the book quantity, what was
// counted, and once posted the difference, its value and the material
// document. An item handed to a recount document names it instead. A
// material's description is data.
func invCountItems(items []InvCountItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.InvCountItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.InvCountItemNo, i18n.InvCountMaterial, i18n.InvCountDescription, i18n.InvCountBatch, i18n.InvCountStockType,
			i18n.InvCountBook, i18n.InvCountCounted, i18n.InvCountCountNo, i18n.InvCountCountedBy, i18n.InvCountReason, i18n.InvCountDifference, i18n.InvCountValue,
			i18n.InvCountDocument, i18n.InvCountRecountDoc},
			i18n.InvCountBook, i18n.InvCountCounted, i18n.InvCountCountNo, i18n.InvCountDifference, i18n.InvCountValue)}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), codeLink(it.Material, it.MaterialPath), ds.Data(it.Description),
			code(it.Batch), invCountStock(it.StockType), invCountQty(&it.Book), invCountQty(it.Counted), invCountCountNo(it), ds.Data(it.CountedBy), code(it.Reason),
			invCountQty(it.Difference), optionalMoney(it.Value), invCountLink(it.Document, it.DocumentPath), invCountRecount(it)}})
	}
	return t
}

// invCountStock is the stock type an item counts other than
// unrestricted, as a tag; an empty cell for unrestricted, so a document
// of unrestricted stock alone shows no such column.
func invCountStock(l *Label) templ.Component {
	if l == nil {
		return none
	}
	return labelTag(*l, ds.Warning)
}

// invCountQty is a quantity with its unit, or the dash where there is
// none.
func invCountQty(q *InvCountQty) templ.Component {
	if q == nil {
		return none
	}
	return ds.Money(q.Value, q.Unit)
}

// invCountCountNo is the number of an item's latest count, the dash
// before its first.
func invCountCountNo(it InvCountItem) templ.Component {
	if it.Counted == nil {
		return none
	}
	return number(it.CountNo)
}

// invCountLink is a document's number linked to its page, or the dash
// where there is none.
func invCountLink(number, path string) templ.Component {
	if number == "" {
		return none
	}
	return codeLink(number, path)
}

// invCountRecount is the recount document an item was handed to, with
// its status, or the dash where there is none.
func invCountRecount(it InvCountItem) templ.Component {
	if it.Recount == "" {
		return none
	}
	link := codeLink(it.Recount, it.RecountPath)
	if it.RecountStatus == nil {
		return link
	}
	return ds.Group(link, ds.Value(" "), labelTag(*it.RecountStatus, ds.Neutral))
}

// invCountEarlier are the items' earlier counts, each set aside by a
// recount: what it counted, why, who counted it and who sent it for the
// recount.
func invCountEarlier(earlier []InvCountEarlier) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.InvCountEarlierTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.InvCountItemNo, i18n.InvCountMaterial, i18n.InvCountCountNo, i18n.InvCountCounted, i18n.InvCountReason,
			i18n.InvCountCountedBy, i18n.InvCountCountedAt, i18n.InvCountRecountedBy, i18n.InvCountRecountedAt},
			i18n.InvCountCountNo, i18n.InvCountCounted)}
	for _, e := range earlier {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(e.Item), ds.Code(e.Material), number(e.CountNo), invCountQty(&e.Quantity),
			code(e.Reason), ds.Data(e.CountedBy), ds.DateTime(e.CountedAt), ds.Data(e.RecountedBy), ds.DateTime(e.RecountedAt)}})
	}
	return t
}

// invCountEntryForm enters counted quantities: a real form posting the
// CSRF token, the document's ETag as If-Match and the form's own
// idempotency key, a line for each item open to be counted with its
// quantity in the material's base unit and the reason of its difference.
// A line left empty is not counted now.
func invCountEntryForm(f InvCountEntry) ds.Form {
	lines := ds.EditLines{ID: "invcount-lines", Title: ds.M(i18n.InvCountEnterTitle), Help: ds.M(i18n.InvCountEnterHint),
		Columns: []ds.Column{{Label: ds.M(i18n.InvCountItemNo)}, {Label: ds.M(i18n.InvCountCounted), Numeric: true}, {Label: ds.M(i18n.InvCountReason)}}}
	for _, l := range f.Lines {
		no := strconv.FormatInt(int64(l.No), 10)
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.InvCountLineHead, no, l.Material, l.Description, l.Unit), Cells: []ds.EditCell{
			{ID: "invcount-quantity-" + no, Name: InvCountField(FieldInvCountQuantity, l.No), Value: l.Quantity, Error: keyMsg(l.QuantityError),
				Numeric: true, Attrs: templ.Attributes{"inputmode": "decimal"}},
			{ID: "invcount-reason-" + no, Name: InvCountField(FieldInvCountItemWhy, l.No), Value: l.Reason, Error: keyMsg(l.ReasonError), Code: true,
				Attrs: templ.Attributes{"translate": "no"}, Pick: f.Reasons.Choose(l.Reason, true, "")}}})
	}
	form := ds.Form{ID: "invcount-enter", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Body: lines,
		Actions: ds.Button{Label: ds.M(i18n.InvCountEnterButton), Kind: ds.Primary, Submit: true}}
	if f.Error != "" {
		form.Errors = &ds.Message{ID: "invcount-enter-error", Title: ds.M(f.Error)}
	}
	return form
}

// invCountRecountForm sends counted items for a recount: a box for each,
// and a button for each way, on this document or by a new one that
// recounts them from the same book quantities.
func invCountRecountForm(f InvCountRecountForm) ds.Form {
	t := ds.Table{Caption: ds.M(i18n.InvCountRecountTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.InvCountItemNo, i18n.InvCountDescription, i18n.InvCountCounted}, i18n.InvCountCounted)}
	for _, c := range f.Items {
		no := strconv.FormatInt(int64(c.No), 10)
		box := ds.Check{ID: "invcount-recount-" + no, Name: FieldInvCountItem, Value: no, Label: ds.M(i18n.InvCountItemLabel, no, c.Material),
			Checked: c.Chosen}
		if f.Error != "" {
			box.DescribedBy = "invcount-recount-error"
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{box, ds.Data(c.Description), invCountQty(&c.Counted)}})
	}
	form := ds.Form{ID: "invcount-recount", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Body: ds.Group(ds.Note{Body: ds.M(i18n.InvCountRecountHint)}, t),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.InvCountRecountHere), Submit: true, Name: FieldOp, Value: InvCountRecountHere,
			Attrs: templ.Attributes{"id": "invcount-recount-here"}},
			ds.Button{Label: ds.M(i18n.InvCountRecountNew), Submit: true, Name: FieldOp, Value: InvCountRecountDocument,
				Attrs: templ.Attributes{"id": "invcount-recount-new"}})}
	if f.Error != "" {
		form.Errors = &ds.Message{ID: "invcount-recount-error", Title: ds.M(f.Error)}
	}
	return form
}

// invCountPostForm posts the differences: what it posts is said before
// the button, which is the dangerous kind, as a posting is not reversed
// (a new count corrects the stock).
func invCountPostForm(a InvCountAction) ds.ActionForm {
	return ds.ActionForm{ID: "invcount-post", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.InvCountPostHint),
		Submit: ds.Button{Label: ds.M(i18n.InvCountPostButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "invcount-post-button"}}}
}
