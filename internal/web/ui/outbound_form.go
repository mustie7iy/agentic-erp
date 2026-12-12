package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewOutboundDelivery is the form that delivers a sales order from stock
// (ADR-0085): the order, the storage location it ships from (with its
// plant), and its items of a material with what is ordered, delivered and
// held by other deliveries, the stock at the location once one is chosen,
// and the quantity to deliver; none typed delivers all that is open.
// Without an order it asks for the order's number; for a person who may
// not create deliveries it says so and offers no form.
func NewOutboundDelivery(s Shell, f OutboundForm) templ.Component {
	return Screen(s, outboundFormPage(f))
}

// outboundFormHeader is the form's header.
func outboundFormHeader() ds.PageHeader {
	return ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OutboundNav), Href: OutboundDeliveriesPath}, {Label: ds.M(i18n.OutboundNewTitle)}},
		Title:      ds.M(i18n.OutboundNewTitle), Sub: ds.M(i18n.OutboundNewLead),
	}
}

// outboundFormPage fills the page: the form template, the order's number
// asked for first, or a message alone where there is no form to fill.
func outboundFormPage(f OutboundForm) templ.Component {
	header := outboundFormHeader()
	switch {
	case f.Barred:
		return barredPage(header, i18n.OutboundBarredTitle, i18n.OutboundBarred)
	case f.Invalid:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.OutboundNoOrderTitle), Body: ds.M(i18n.FilterInvalid),
			Actions: ds.Link{Label: ds.M(i18n.OutboundOrdersLink), Href: SalesOrdersPath, Inline: true}}}
	case f.NoOrder:
		return outboundOrderAsk(header, f)
	case f.OrderRefusal != nil:
		return ds.DocumentPage{Header: header, Notice: RefusalMessage(*f.OrderRefusal)}
	case f.Order == nil:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.OutboundOrderHiddenTitle), Body: ds.M(i18n.OutboundOrderHidden)}}
	}
	var notices []templ.Component
	if f.Refusal != nil {
		notices = append(notices, RefusalMessage(*f.Refusal))
	}
	return ds.FormPage{Header: header, Notice: noticeGroup(notices), Form: ds.Form{
		ID: "outbound-form", Action: NewOutboundDeliveryPath, CSRF: f.CSRF,
		Hidden:   append([]ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: OutboundOrder, Value: f.OrderID}}, outboundLinesHidden(f.Lines)...),
		Sections: []ds.Section{{Title: ds.M(i18n.OutboundNewSection), Fields: []ds.Field{outboundLocationField(f)}}},
		Body:     ds.Group(outboundOrderFacts(*f.Order), outboundNewLines(f)),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.OutboundStockButton), Submit: true, Name: FieldOp, Value: OutboundOpStock,
			Attrs: templ.Attributes{"id": "outbound-stock"}},
			ds.Button{Label: ds.M(i18n.OutboundCreateButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "outbound-submit"}}),
	}}
}

// outboundOrderAsk asks for the number of the sales order to deliver: a
// GET form that opens the form for it.
func outboundOrderAsk(header ds.PageHeader, f OutboundForm) ds.FormPage {
	return ds.FormPage{Header: header, Form: ds.Form{ID: "outbound-order-form", Action: NewOutboundDeliveryPath, Get: true,
		Sections: []ds.Section{{Title: ds.M(i18n.OutboundNoOrderTitle), Help: ds.M(i18n.OutboundNoOrder), Fields: []ds.Field{msgError(ds.Field{
			ID: "outbound-order-number", Name: FieldOutboundOrderNumber, Label: ds.M(i18n.OutboundOrderLabel), Help: ds.M(i18n.OutboundOrderNumberHint),
			Value: f.OrderNumber, Code: true, Required: true}, f.OrderError)}}},
		Actions: ds.Button{Label: ds.M(i18n.OutboundOrderFind), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "outbound-order-find"}}}}
}

// outboundLocationField is the storage location the delivery ships from,
// each named with its plant; why there is none to choose from is its
// help.
func outboundLocationField(f OutboundForm) ds.Field {
	field := ds.Field{Kind: ds.SelectField, ID: "outbound-location", Name: FieldOutboundLocation, Label: ds.M(i18n.OutboundShipsFrom),
		Help: ds.M(i18n.OutboundLocationHint), Required: true, Error: keyMsg(f.LocationError),
		Options: []ds.Option{{Value: "", Label: ds.M(i18n.OutboundLocationChoose), Selected: f.Location == ""}}}
	if f.LocationsUnread != "" {
		field.Help = ds.M(f.LocationsUnread)
	}
	for _, o := range f.Locations {
		field.Options = append(field.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Selected})
	}
	return field
}

// outboundOrderFacts are the order the form delivers.
func outboundOrderFacts(o OutboundOrderView) ds.Facts {
	plant := ds.M(i18n.OutboundPlantAny)
	if o.Plant != "" {
		plant = ds.Raw(o.Plant)
	}
	return ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.OutboundOrderLabel), Value: codeLink(o.Number, o.Path)},
		{Label: ds.M(i18n.OutboundCustomer), Value: ds.Data(o.Customer)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(o.Company)},
		{Label: ds.M(i18n.OutboundPlant), Value: plant},
	}}
}

// outboundNewLines are the order's items of a material: what is
// ordered, delivered, held by deliveries not yet issued and, once a
// location is chosen, in stock there, then the quantity to deliver of
// each.
func outboundNewLines(f OutboundForm) templ.Component {
	if len(f.Lines) == 0 {
		return ds.Message{Tone: ds.Warning, ID: "outbound-no-items", Title: ds.M(i18n.OutboundNoItemsTitle), Body: ds.M(i18n.OutboundNoItems)}
	}
	labels := []i18n.Key{i18n.LineNo, i18n.LineDescription, i18n.OutboundOrdered, i18n.OutboundDelivered, i18n.OutboundInDelivery}
	if f.Stock {
		labels = append(labels, i18n.OutboundAtLocation)
	}
	var out []templ.Component
	if f.StockUnread != "" {
		out = append(out, ds.Note{Body: ds.M(f.StockUnread), Muted: true})
	}
	return ds.Group(append(out, outboundShownTable(labels, f.Lines), outboundQuantityLines("outbound-lines", i18n.OutboundToDeliver,
		i18n.OutboundLinesHint, f.LinesError, f.Lines))...)
}

// outboundShownTable is a form's items with the quantities the API gives
// of each, in the columns labels name after the item and its description.
func outboundShownTable(labels []i18n.Key, lines []OutboundLine) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.OutboundItemsTitle), Columns: columns(labels, labels[2:]...), Density: "compact"}
	for _, l := range lines {
		cells := []templ.Component{number(l.No), ds.Data(l.Description)}
		for _, v := range l.Shown {
			cells = append(cells, outboundQty(v))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// outboundQty is a quantity in its unit, or the dash where there is none.
func outboundQty(q OutboundQty) templ.Component {
	if q == (OutboundQty{}) {
		return none
	}
	return ds.Money(q.Value, q.Unit)
}

// outboundQuantityLines are a form's quantity inputs, a line per item;
// outboundLinesHidden the item's number and unit each line sends beside
// its quantity, in the lines' order.
func outboundQuantityLines(id string, column, help, err i18n.Key, lines []OutboundLine) ds.EditLines {
	el := ds.EditLines{ID: id, Title: ds.M(column), Help: ds.M(help), Error: keyMsg(err), Columns: columns([]i18n.Key{i18n.LineNo, column}, column)}
	for i, l := range lines {
		el.Lines = append(el.Lines, ds.EditLine{Head: outboundLineHead(l), Cells: []ds.EditCell{outboundQuantityCell(id+"-", i, l)}})
	}
	return el
}

// outboundLinesHidden are the lines' items' numbers and units.
func outboundLinesHidden(lines []OutboundLine) []ds.Hidden {
	var out []ds.Hidden
	for _, l := range lines {
		out = append(out, outboundLineHidden(l)...)
	}
	return out
}

// OutboundPartialIssueForm is the page of a delivery's partial goods
// issue (ADR-0085): a line per item with what is delivered, picked and
// still held of it, and the quantity to issue now; the goods issue
// issues the rest.
func OutboundPartialIssueForm(s Shell, pf OutboundPartialForm) templ.Component {
	return Screen(s, outboundPartialPage(pf))
}

// outboundPartialPage fills the page: the form, or a message alone where
// there is none to fill.
func outboundPartialPage(pf OutboundPartialForm) templ.Component {
	back := OutboundDeliveryPath(pf.ID)
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OutboundNav), Href: OutboundDeliveriesPath}, {Label: ds.Raw(pf.Number), Href: back},
			{Label: ds.M(i18n.OutboundPartialTitle)}},
		Title: ds.M(i18n.OutboundPartialTitle), Code: pf.Number, Sub: ds.M(i18n.OutboundPartialLead),
	}
	switch {
	case pf.Barred:
		return barredPage(header, i18n.OutboundPartialBarredTitle, i18n.OutboundPartialBarred)
	case pf.Form == nil:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Info, Title: ds.M(i18n.OutboundPartialNoneTitle), Body: ds.M(i18n.OutboundPartialNone),
			Actions: ds.Link{Label: ds.M(i18n.OutboundDocBack), Href: back, Inline: true}}}
	}
	f := *pf.Form
	var notices []templ.Component
	if pf.Refusal != nil {
		notices = append(notices, RefusalMessage(*pf.Refusal))
	}
	labels := []i18n.Key{i18n.LineNo, i18n.LineDescription, i18n.LineQuantity, i18n.OutboundPicked, i18n.OutboundOpen}
	body := ds.Group(outboundShownTable(labels, f.Lines), outboundQuantityLines("outbound-partial-lines", i18n.OutboundToIssue,
		i18n.OutboundPartialLinesHint, f.LinesError, f.Lines))
	hidden := append(sentHidden(f.ETag, f.Key), outboundLinesHidden(f.Lines)...)
	return ds.FormPage{Header: header, Notice: noticeGroup(notices), Form: ds.Form{ID: "outbound-partial-form", Action: f.Action, CSRF: f.CSRF,
		Hidden: hidden, Body: body,
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.OutboundPartialButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "outbound-partial-submit"}},
			ds.Link{Label: ds.M(i18n.OutboundDocBack), Href: back})}}
}
