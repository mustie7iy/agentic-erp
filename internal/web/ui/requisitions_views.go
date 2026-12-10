package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Requisitions is the requisitions' list (ADR-0052 §2, batch 118) on the
// list template (ADR-0085): a company's or every company's, the latest
// first, by status, each linked to its page, with the way to a new one.
func Requisitions(s Shell, l RequisitionList) templ.Component {
	return Screen(s, requisitionsPage(l))
}

// requisitionsPage fills the list. The new requisition is the page's
// primary action, for a person who may request.
func requisitionsPage(l RequisitionList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.RequisitionTitle), Sub: ds.M(i18n.RequisitionLead), Tabs: statusTabs(i18n.RequisitionTabsLabel, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.RequisitionNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header,
		Filters: companyFilter(RequisitionsPath, "requisitions-company", l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RequisitionRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = requisitionsTable(l)
	}
	return p
}

// requisitionsTable is a page of requisitions. A supplier's name is
// another party's: data.
func requisitionsTable(l RequisitionList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RequisitionTitle),
		Columns: columns([]i18n.Key{i18n.RequisitionNumber, i18n.RequisitionStatus, i18n.InvoiceCompany, i18n.RequisitionRequester,
			i18n.RequisitionSupplier, i18n.RequisitionDate, i18n.RequisitionNeededBy, i18n.RequisitionTotal}, i18n.RequisitionTotal),
		Empty:      ds.Empty{Icon: "clipboard-text-ltr", Title: ds.M(i18n.RequisitionEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), requisitionStatus(r.Status), party(r.Company), principal(r.Requester), party(r.Supplier), ds.Date(r.Date),
			optionalDate(r.NeededBy), money(r.Total),
		}})
	}
	return t
}

// requisitionTones are the tones of the statuses the catalog names; a
// status it does not name is neutral.
var requisitionTones = map[string]string{"pending_approval": ds.Warning, "approved": ds.Success, "rejected": ds.Danger, "ordered": ds.Info,
	"in_sourcing": ds.Info}

// requisitionStatus is a requisition's status in its words.
func requisitionStatus(l Label) ds.Tag { return labelTag(l, requisitionTones[l.Raw]) }

// Requisition is one requisition on the document template: its summary,
// the ways on from it, its items with the API's total, and its
// requester's decisions on it.
func Requisition(s Shell, d RequisitionDoc) templ.Component {
	return Screen(s, requisitionDocument(d))
}

// requisitionDocument fills the document. The purchase order is the
// page's primary action once the requisition is approved; while it is a
// draft, its submission is.
func requisitionDocument(d RequisitionDoc) ds.DocumentPage {
	var notices, actions []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "requisition-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	if d.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.RequisitionEditButton), Icon: "edit", Href: d.Edit})
	}
	if d.Order != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.RequisitionOrderButton), Kind: ds.Primary, Href: d.Order,
			Attrs: templ.Attributes{"id": "requisition-order"}})
	}
	if d.Source != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.RequisitionSourceButton), Href: d.Source, Attrs: templ.Attributes{"id": "requisition-source"}})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.RequisitionFactsTitle), Body: requisitionFacts(d)}}
	body = append(body, journalLinks(journalLink{d.Approval, i18n.RequisitionApprovalLink}, journalLink{d.Rfq, i18n.RequisitionRfqLink})...)
	body = append(body, ds.Card{Title: ds.M(i18n.RequisitionItemsTitle), Body: requisitionItems(d)})
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RequisitionTitle), Href: RequisitionsPath}, {Label: ds.M(i18n.RequisitionDocTitle)}},
			Title:      ds.M(i18n.RequisitionDocTitle), Code: d.Number, Status: requisitionStatus(d.Status), Facts: requisitionKeyFacts(d),
			Actions: ds.Group(actions...),
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(append(body, requisitionActions(d)...)...),
	}
}

// requisitionKeyFacts are a requisition's key facts, in the page's
// header: the total is the API's, never summed here.
func requisitionKeyFacts(d RequisitionDoc) ds.Facts {
	var facts []ds.Fact
	if d.Company != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(d.Company)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.RequisitionRequester), Value: principal(d.Requester)},
		ds.Fact{Label: ds.M(i18n.RequisitionTotal), Value: ds.Amount{Value: d.Total.Amount, Currency: d.Total.Currency, Large: true}})
	if d.NeededBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RequisitionNeededBy), Value: ds.Date(*d.NeededBy)})
	}
	return ds.Facts{Items: facts}
}

// requisitionFacts are the rest of a requisition's summary: the supplier
// it suggests, linked for a person who may read suppliers, and the RFQ
// sourcing it by its number where the person has no way to its page.
func requisitionFacts(d RequisitionDoc) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.RequisitionDate), Value: ds.Date(d.Date)}, {Label: ds.M(i18n.RequisitionCurrency), Value: ds.Code(d.Currency)}}
	var supplier templ.Component = ds.M(i18n.RequisitionNoSupplier)
	switch {
	case d.Supplier != "" && d.SupplierPath != "":
		supplier = ds.DataLink{Text: d.Supplier, Href: d.SupplierPath}
	case d.Supplier != "":
		supplier = ds.Data(d.Supplier)
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.RequisitionSupplier), Value: supplier})
	if d.RfqNumber != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RequisitionRfq), Value: ds.Code(d.RfqNumber)})
	}
	return ds.Facts{Rows: true, Items: append(facts, ds.Fact{Label: ds.M(i18n.RequisitionCreated), Value: ds.Date(d.Created.UTC())})}
}

// requisitionItems are a requisition's items in a table that scrolls
// sideways on its own, with the API's total under it. An item's text is
// its requester's or the catalog's: data.
func requisitionItems(d RequisitionDoc) ds.LineItems {
	t := ds.Table{Caption: ds.M(i18n.RequisitionItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.RequisitionItemKey, i18n.RequisitionItemText, i18n.RequisitionItemQuantity, i18n.RequisitionItemUnit,
			i18n.RequisitionItemPrice, i18n.RequisitionItemPriceUnit, i18n.RequisitionItemAccount, i18n.RequisitionItemCostCenter},
			i18n.RequisitionItemQuantity, i18n.RequisitionItemPrice, i18n.RequisitionItemPriceUnit)}
	for _, it := range d.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), code(it.Key), ds.Data(it.Text), ds.Number(it.Quantity), ds.Code(it.Unit),
			money(it.Price), number(it.PriceUnit), code(it.Account), codeOrNone(it.CostCenter)}})
	}
	return ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.RequisitionTotal), Value: money(d.Total), Grand: true}}}
}

// requisitionSpecs are what each decision on a requisition asks: its
// button and what follows from it. The cancellation, which nothing
// undoes, is the danger kind.
var requisitionSpecs = map[string]struct {
	Button, Hint i18n.Key
	Kind         string
}{
	RequisitionSubmit: {Button: i18n.RequisitionSubmitButton, Hint: i18n.RequisitionSubmitHint, Kind: ds.Primary},
	RequisitionCancel: {Button: i18n.RequisitionCancelButton, Hint: i18n.RequisitionCancelHint, Kind: ds.DangerKind},
}

// requisitionActions are the requester's decisions on the requisition,
// each a form in its card; or why this person has none.
func requisitionActions(d RequisitionDoc) []templ.Component {
	var out []templ.Component
	if d.Why != "" {
		out = append(out, ds.Message{ID: "requisition-why", Body: ds.M(d.Why)})
	}
	for _, a := range d.Actions {
		spec := requisitionSpecs[a.Verb]
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "requisition-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(spec.Button), Help: ds.M(spec.Hint),
			Submit: ds.Button{Label: ds.M(spec.Button), Kind: spec.Kind, Attrs: templ.Attributes{"id": "requisition-" + a.Verb + "-button"}}}})
	}
	return out
}
