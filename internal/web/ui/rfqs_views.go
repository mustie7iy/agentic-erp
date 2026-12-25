package ui

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Rfqs is the requests for quotation's list (ADR-0069, batch 118) on the
// list template (ADR-0085): the requests by status as tabs, of a company
// or of every one, each linked to its page, with the way to a new one.
func Rfqs(s Shell, l RfqList) templ.Component {
	return Screen(s, rfqsPage(l))
}

// rfqsPage fills the list. A new request is the page's primary action,
// for a person who may manage requests.
func rfqsPage(l RfqList) ds.ListPage {
	return statusList{Title: i18n.RfqTitle, Lead: i18n.RfqLead, TabsLabel: i18n.RfqStatusNav, NewLabel: i18n.RfqNew, RefusedTitle: i18n.RfqRefusedTitle,
		Path: RfqsPath, FilterID: "rfqs-company", New: l.New, Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(func() ds.Table { return rfqsTable(l) })
}

// rfqsTable is a page of requests.
func rfqsTable(l RfqList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RfqTitle),
		Columns: columns([]i18n.Key{i18n.RfqNumber, i18n.InvoiceCompany, i18n.RfqDue, i18n.EntryCurrency, i18n.RfqItemsCount, i18n.RfqSuppliersCount,
			i18n.RfqStatus}, i18n.RfqItemsCount, i18n.RfqSuppliersCount),
		Empty:      ds.Empty{Title: ds.M(i18n.RfqEmpty), Body: ds.M(i18n.RfqEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), party(r.Company), ds.Date(r.Due), ds.Code(r.Currency), number(r.Items), number(r.Suppliers), rfqStatus(r.Status),
		}})
	}
	return t
}

// rfqStatus is a request's status in words: one taking quotations, one
// awarded, one whose award's order was cancelled, or any other, a status
// the workspace does not know as it is.
func rfqStatus(l Label) ds.Tag {
	return labelTag(l, rfqTones[l.Key])
}

// rfqTones are the tones of the statuses, a request's and a quotation's,
// that are not neutral.
var rfqTones = map[i18n.Key]string{i18n.RfqStatusPublished: ds.Info, i18n.RfqStatusAwarded: ds.Success, i18n.RfqStatusOrderCancelled: ds.Warning,
	i18n.RfqQuoteAwarded: ds.Success}

// Rfq is one request on the document template: what it asks for and of
// whom, the quotations recorded against it, what its award created, and
// the person's decisions on it.
func Rfq(s Shell, rp RfqPage) templ.Component {
	return Screen(s, rfqDocument(rp))
}

// rfqDocument fills the document. Recording a quotation is the page's
// primary action while the request takes them; a draft's is its
// publication.
func rfqDocument(rp RfqPage) ds.DocumentPage {
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.RfqCompare), Href: rp.Comparison}}
	if rp.NewQuotation != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.RfqQuoteNew), Kind: ds.Primary, Icon: "add", Href: rp.NewQuotation})
	}
	var notices []templ.Component
	if n := journalNotice("rfq-done", rp.Done, rp.Refusal); n != nil {
		notices = append(notices, n)
	}
	if rp.ClosingReason != "" {
		notices = append(notices, ds.Message{ID: "rfq-closing", Title: ds.M(i18n.RfqClosingReason), Body: ds.Data(rp.ClosingReason)})
	}
	body := rfqOutcome(rp)
	body = append(body, ds.Card{Title: ds.M(i18n.RfqItemsTitle), Body: rfqItemsTable(rp.Items)},
		ds.Card{Title: ds.M(i18n.RfqSuppliersTitle), Body: rfqSuppliersTable(rp.Suppliers)},
		ds.Card{Title: ds.M(i18n.RfqQuotationsTitle), Body: rfqQuotations(rp)})
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RfqTitle), Href: RfqsPath}, {Label: ds.M(i18n.RfqDocTitle)}},
			Title:      ds.M(i18n.RfqDocTitle), Code: rp.Number, Status: rfqStatus(rp.Status), Actions: ds.Group(actions...),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(rp.Company)},
				{Label: ds.M(i18n.EntryCurrency), Value: ds.Code(rp.Currency)}, {Label: ds.M(i18n.RfqDue), Value: ds.Date(rp.Due)}}},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(append(body, rfqActions(rp)...)...),
	}
}

// rfqOutcome is what the request came from and what its award created,
// each linked, in a card; nothing for a request with neither.
func rfqOutcome(rp RfqPage) []templ.Component {
	var facts []ds.Fact
	for _, l := range []struct {
		label i18n.Key
		link  *RfqLink
	}{{i18n.RfqContract, rp.Contract}, {i18n.RfqOrder, rp.Order}, {i18n.RfqRequisition, rp.Requisition}} {
		if l.link != nil {
			facts = append(facts, ds.Fact{Label: ds.M(l.label), Value: rfqLinked(*l.link)})
		}
	}
	if rp.AwardReason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RfqAwardReason), Value: ds.Data(rp.AwardReason)})
	}
	if facts == nil {
		return nil
	}
	return []templ.Component{ds.Card{Title: ds.M(i18n.RfqOutcomeTitle), Body: ds.Region{ID: "rfq-outcome", Body: ds.Facts{Rows: true, Items: facts}}}}
}

// rfqLinked is a document's or a supplier's number, linked to its page
// for a person who may read it.
func rfqLinked(l RfqLink) templ.Component { return codeLink(l.Number, l.Path) }

// rfqItemsTable are the items a request asks for. Their keys,
// descriptions and accounts' names are what people typed: data.
func rfqItemsTable(items []RfqItem) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RfqItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RfqItemNo, i18n.RfqItemKey, i18n.RfqItemDescription, i18n.RfqItemQuantity, i18n.RfqItemUnit, i18n.RfqItemAccount,
			i18n.RfqItemDelivery}, i18n.RfqItemQuantity)}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Data(it.Key), ds.Data(it.Description), ds.Number(it.Quantity),
			ds.Code(it.Unit), ds.Data(it.Account), optionalDate(it.Delivery)}})
	}
	return t
}

// rfqSuppliersTable are the suppliers invited, in the order they were
// named.
func rfqSuppliersTable(suppliers []RfqLink) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RfqSuppliersTitle), Density: "compact", Columns: columns([]i18n.Key{i18n.RfqSupplierNumber, i18n.RfqSupplierName})}
	for _, s := range suppliers {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{rfqLinked(s), party(s.Name)}})
	}
	return t
}

// rfqQuotations are the quotations recorded, the oldest first, each total
// in its own currency: totals in different currencies are never added.
// Where they could not be listed, the refusal stands in their place.
func rfqQuotations(rp RfqPage) templ.Component {
	if rp.Unread != nil {
		return RefusalMessage(*rp.Unread)
	}
	t := ds.Table{Caption: ds.M(i18n.RfqQuotationsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RfqSupplier, i18n.RfqQuoteReference, i18n.RfqQuoteUntil, i18n.RfqStatus, i18n.RfqQuoteItems, i18n.RfqQuoteTotal},
			i18n.RfqQuoteTotal),
		Empty: ds.Empty{Title: ds.M(i18n.RfqQuotationsEmpty)}}
	for _, q := range rp.Quotations {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(q.Supplier), ds.Data(q.Reference), ds.Date(q.Until), labelTag(q.Status, rfqTones[q.Status.Key]),
			rfqUnquoted(q.Unquoted), money(q.Total)}})
	}
	return t
}

// rfqUnquoted says whether a quotation prices every item, or which it
// leaves out, by their numbers as the API lists them.
func rfqUnquoted(nos []int32) ds.Msg {
	if len(nos) == 0 {
		return ds.M(i18n.RfqQuoteComplete)
	}
	list := make([]string, len(nos))
	for i, n := range nos {
		list[i] = strconv.FormatInt(int64(n), 10)
	}
	return ds.M(i18n.RfqQuoteMissing, strings.Join(list, ", "))
}

// rfqActions are the person's decisions on a request, each a form in its
// card: a draft's publication, a published one's closing without an
// award, and the cancellation of either, which nothing undoes.
func rfqActions(rp RfqPage) []templ.Component {
	var out []templ.Component
	if a := rp.Publish; a != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "rfq-publish", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(i18n.RfqPublishTitle), Help: ds.M(i18n.RfqPublishHint), Submit: ds.Button{Label: ds.M(i18n.RfqPublishSubmit), Kind: ds.Primary}}})
	}
	if rp.Close != nil {
		out = append(out, ds.Card{Body: rfqReasonForm("rfq-close", *rp.Close, i18n.RfqCloseTitle, i18n.RfqCloseHint, i18n.RfqCloseSubmit, "")})
	}
	if rp.Cancel != nil {
		out = append(out, ds.Card{Body: rfqReasonForm("rfq-cancel", *rp.Cancel, i18n.RfqCancelTitle, i18n.RfqCancelHint, i18n.RfqCancelSubmit, ds.DangerKind)})
	}
	return append(out, rfqWithdrawals(rp)...)
}

// rfqWithdrawals are an awarded request's withdrawal of its award, which
// cancels what the award created (the danger kind, confirmed by its
// reason), and the awards withdrawn before with their reasons, which are
// what a person typed: data.
func rfqWithdrawals(rp RfqPage) []templ.Component {
	var out []templ.Component
	if rp.Withdraw != nil {
		out = append(out, ds.Card{Body: rfqReasonForm("rfq-withdraw", *rp.Withdraw, i18n.RfqWithdrawTitle, i18n.RfqWithdrawHint, i18n.RfqWithdrawSubmit,
			ds.DangerKind)})
	}
	if len(rp.Withdrawn) == 0 {
		return out
	}
	t := ds.Table{Caption: ds.M(i18n.RfqWithdrawnTitle), Density: "compact", Columns: columns([]i18n.Key{i18n.RfqWithdrawnAt, i18n.RfqWithdrawnSupplier,
		i18n.RfqAwardTo, i18n.RfqWithdrawnDocument, i18n.RfqWithdrawnAwardReason, i18n.RfqWithdrawnReason})}
	for _, w := range rp.Withdrawn {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(w.At.UTC()), party(w.Supplier), labelMsg(w.To), codeOrNone(w.Document),
			ds.Excerpt(w.AwardReason), ds.Excerpt(w.Reason)}})
	}
	return append(out, ds.Card{Title: ds.M(i18n.RfqWithdrawnTitle), Body: t})
}

// rfqReasonForm is a decision that needs its reason: a real form posting
// the CSRF token, the request's ETag as If-Match and its own idempotency
// key.
func rfqReasonForm(id string, a RfqAction, title, hint, submit i18n.Key, kind string) ds.ActionForm {
	return ds.ActionForm{ID: id, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Title: ds.M(title), Help: ds.M(hint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: id + "-reason", Name: FieldComment, Label: ds.M(i18n.RfqReason),
			Help: ds.M(i18n.RfqReasonHint), Value: a.Reason, Required: true, Attrs: templ.Attributes{"maxlength": "500", "translate": "no"}}, a.ReasonError)},
		Submit: ds.Button{Label: ds.M(submit), Kind: kind}}
}
