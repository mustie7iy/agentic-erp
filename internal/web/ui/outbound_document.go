package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OutboundDelivery is one outbound delivery on the document template
// (ADR-0085): its number, status and key facts in the header, what was
// done or refused, its actions in its status, where it stands (its goods
// issue, reversal, short closure or cancellation, trade compliance, the
// customer's receipt), its partial goods issues, the pages it leads to,
// its items beside the stock at its location, and its history.
func OutboundDelivery(s Shell, op OutboundPage) templ.Component {
	return Screen(s, outboundDocumentPage(op))
}

// outboundDocumentPage fills the document.
func outboundDocumentPage(op OutboundPage) ds.DocumentPage {
	facts := []ds.Fact{
		{Label: ds.M(i18n.OutboundCustomer), Value: ds.Data(op.Customer)},
		{Label: ds.M(i18n.OutboundOrderLabel), Value: code(op.Order)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(op.Company)},
		{Label: ds.M(i18n.OutboundShipsFrom), Value: ds.Group(ds.Data(op.Plant), ds.Value(" / "), ds.Data(op.Location))},
		{Label: ds.M(i18n.OutboundPicking), Value: labelTag(op.Picking, outboundPickingTone(op.Picking))},
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OutboundNav), Href: OutboundDeliveriesPath}, {Label: ds.Raw(op.Number)}},
			Title:      ds.M(i18n.OutboundDocTitle), Code: op.Number, Status: labelTag(op.Status, outboundTone(op.Status)),
			Facts: ds.Facts{Items: facts},
		},
		Notice:   doneOrRefused("outbound-done", op.Done, op.Refusal),
		Body:     ds.Group(outboundCards(op)...),
		Lines:    outboundLines(op),
		Timeline: outboundTimeline(op),
	}
	if op.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: op.Links.Audit, Icon: "history"}
	}
	return p
}

// outboundCards are the document's sections: its decisions or why there
// are none as the row first, where it stands, its partial goods issues,
// the customer's receipt and its links.
func outboundCards(op OutboundPage) []templ.Component {
	cards := []templ.Component{outboundDecisions(op), ds.Card{Title: ds.M(i18n.OutboundNextTitle), Body: ds.Group(outboundStanding(op)...)}}
	if len(op.Partials) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OutboundPartialsTitle), Body: outboundPartials(op.Partials)})
	}
	if op.Proof != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.OutboundProofTitle), Body: outboundProof(*op.Proof)})
	}
	l := op.Links
	return append(cards, journalLinks(journalLink{l.Order, i18n.OutboundOrderLink}, journalLink{l.Customer, i18n.OutboundCustomerLink},
		journalLink{l.Bill, i18n.OutboundBillLink})...)
}

// outboundStanding is where the delivery stands, in its status' sentence
// (none for a status the workspace does not know), and what it posted or
// why it closed.
func outboundStanding(op OutboundPage) []templ.Component {
	var out []templ.Component
	if op.Next != "" {
		out = append(out, ds.Note{Body: ds.M(op.Next)})
	}
	var facts []ds.Fact
	if op.Issue != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundIssueDate), Value: ds.Date(op.Issue.Date)},
			ds.Fact{Label: ds.M(i18n.OutboundIssueDocument), Value: codeLink(op.Issue.Document, op.Issue.Path)})
	}
	if op.Cost != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundCost), Value: money(*op.Cost)})
	}
	if op.Reversal != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundReversalDate), Value: ds.Date(op.Reversal.Date)},
			ds.Fact{Label: ds.M(i18n.OutboundReversalDocument), Value: codeLink(op.Reversal.Document, op.Reversal.Path)})
	}
	facts = append(facts, outboundClosedFacts(op)...)
	if c := op.Compliance; c != nil {
		facts = append(facts, outboundComplianceFacts(*c)...)
	}
	return append(out, ds.Facts{Rows: true, Items: facts})
}

// outboundClosedFacts are a short closure's date, reason and note, and a
// cancellation's date and reason: a person's or the configuration's
// words, data.
func outboundClosedFacts(op OutboundPage) []ds.Fact {
	var facts []ds.Fact
	if c := op.ClosedShort; c != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundClosedShortDate), Value: ds.Date(c.Date)})
		if c.Code != "" {
			facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundShortfallReason), Value: ds.Group(ds.Code(c.Code), ds.Value(" "), ds.Data(c.Reason))})
		}
		if c.Note != "" {
			facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundShortfallNote), Value: ds.Data(c.Note)})
		}
	}
	if c := op.Cancelled; c != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundCancelledDate), Value: ds.Date(c.Date)},
			ds.Fact{Label: ds.M(i18n.OutboundCancelReason), Value: ds.Data(c.Reason)})
	}
	return facts
}

// outboundComplianceFacts are the delivery's trade compliance screening:
// its status, the service's reason and who released it by hand.
func outboundComplianceFacts(c OutboundCompliance) []ds.Fact {
	tone := ds.Warning
	if c.Status.Key == i18n.OutboundComplianceReleased {
		tone = ds.Success
	}
	facts := []ds.Fact{{Label: ds.M(i18n.OutboundCompliance), Value: labelTag(c.Status, tone)}}
	if c.Reason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundComplianceReason), Value: ds.Code(c.Reason)})
	}
	if c.By != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.OutboundReleasedBy), Value: ds.Data(c.By)})
	}
	return facts
}

// outboundPartials are the delivery's partial goods issues: each one's
// date, material document, what it issued of each item, cost and
// reversal.
func outboundPartials(partials []OutboundPartialIssue) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.OutboundPartialsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.OutboundIssueDate, i18n.OutboundIssueDocument, i18n.OutboundPartialIssued, i18n.OutboundCost,
			i18n.OutboundReversalDate, i18n.OutboundReversalDocument}, i18n.OutboundCost),
		Density: "compact",
	}
	for _, pi := range partials {
		date, doc := none, none
		if r := pi.Reversal; r != nil {
			date, doc = ds.Date(r.Date), codeLink(r.Document, r.Path)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(pi.No), ds.Date(pi.Issue.Date), codeLink(pi.Issue.Document, pi.Issue.Path),
			outboundIssued(pi.Items), money(pi.Cost), date, doc}})
	}
	return t
}

// outboundIssued is what a partial goods issue issued, item by item: the
// item's number and the quantity in its unit, one after the other.
func outboundIssued(items []OutboundIssued) templ.Component {
	if len(items) == 0 {
		return none
	}
	parts := make([]templ.Component, 0, 4*len(items))
	for i, it := range items {
		if i > 0 {
			parts = append(parts, ds.Data("; "))
		}
		parts = append(parts, ds.M(i18n.OutboundPartialIssuedItem, strconv.FormatInt(int64(it.No), 10)), ds.Data(" "), quantity(it.Quantity, it.Unit))
	}
	return ds.Group(parts...)
}

// outboundProof is the customer's receipt: the day, who signed and who
// recorded it, and each item issued, received and short, with why.
func outboundProof(pv OutboundProofView) templ.Component {
	facts := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.OutboundReceivedDate), Value: ds.Date(pv.Received)},
		{Label: ds.M(i18n.OutboundSignedBy), Value: outboundOrNone(pv.SignedBy)}, {Label: ds.M(i18n.OutboundRecordedBy), Value: ds.Data(pv.By)},
		{Label: ds.M(i18n.OutboundRecordedAt), Value: ds.DateTime(pv.At)}}}
	t := ds.Table{
		Caption: ds.M(i18n.OutboundProofTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.OutboundIssued, i18n.OutboundReceived, i18n.OutboundDifference, i18n.OutboundDifferenceReason},
			i18n.OutboundIssued, i18n.OutboundReceived, i18n.OutboundDifference),
		Density: "compact",
	}
	for _, it := range pv.Items {
		reason := none
		if it.Reason.Raw != "" {
			reason = labelTag(it.Reason, ds.Warning)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Money(it.Issued, it.Unit), ds.Money(it.Received, it.Unit),
			ds.Money(it.Difference, it.Unit), reason}})
	}
	return ds.Group(facts, t)
}

// outboundOrNone is a person's text, or the dash where there is none.
func outboundOrNone(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}

// outboundLines are the delivery's items: the order item each delivers,
// its material (linked where the person may open it), its quantities,
// the unrestricted stock at the location while it may still be picked,
// and its cost once issued, with the cost of goods sold under them.
func outboundLines(op OutboundPage) *ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.OutboundItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.OutboundOrderItem, i18n.OutboundMaterial, i18n.LineDescription, i18n.LineQuantity,
			i18n.OutboundPicked, i18n.OutboundOpen, i18n.OutboundAtLocation, i18n.OutboundCost},
			i18n.LineQuantity, i18n.OutboundPicked, i18n.OutboundOpen, i18n.OutboundAtLocation, i18n.OutboundCost),
	}
	for _, it := range op.Items {
		stock, cost := none, none
		if it.Stock != "" {
			stock = ds.Money(it.Stock, it.StockUnit)
		}
		if it.Cost != nil {
			cost = money(*it.Cost)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), number(it.OrderItem), codeLink(it.Material, it.MaterialPath),
			ds.Data(it.Description), ds.Money(it.Quantity, it.Unit), ds.Money(it.Picked, it.Unit), ds.Money(it.Open, it.Unit), stock, cost}})
	}
	l := &ds.LineItems{Table: t}
	if op.StockUnread {
		l.Below = ds.Note{Body: ds.M(i18n.OutboundStockUnread), Muted: true}
	}
	if op.Cost != nil {
		l.Totals = []ds.Total{{Label: ds.M(i18n.OutboundCost), Value: money(*op.Cost), Grand: true}}
	}
	return l
}

// outboundTimeline is the delivery's history, oldest first: created, its
// partial goods issues, its goods issue, short closure or cancellation,
// its release by hand, its reversal and the customer's receipt.
func outboundTimeline(op OutboundPage) ds.Timeline {
	dated := func(k i18n.Key, m OutboundMove, tone string) ds.Event {
		return ds.Event{Tone: tone, What: ds.Group(ds.M(k), ds.Value(" "), ds.Date(m.Date), ds.Value(" "), ds.Code(m.Document))}
	}
	t := ds.Timeline{{Icon: "add", What: ds.M(i18n.OutboundEventCreated), At: op.Created}}
	for _, pi := range op.Partials {
		t = append(t, dated(i18n.OutboundEventPartial, pi.Issue, ds.Info))
	}
	if op.Issue != nil {
		t = append(t, dated(i18n.OutboundEventIssued, *op.Issue, ds.Success))
	}
	for _, c := range []struct {
		closed *OutboundClosed
		k      i18n.Key
	}{{op.ClosedShort, i18n.OutboundEventClosedShort}, {op.Cancelled, i18n.OutboundEventCancelled}} {
		if c.closed != nil {
			t = append(t, ds.Event{What: ds.Group(ds.M(c.k), ds.Value(" "), ds.Date(c.closed.Date))})
		}
	}
	if c := op.Compliance; c != nil && c.At != nil {
		t = append(t, ds.Event{Tone: ds.Success, Who: ds.Raw(c.By), What: ds.M(i18n.OutboundEventReleased), At: *c.At})
	}
	if op.Reversal != nil {
		t = append(t, dated(i18n.OutboundEventReversed, *op.Reversal, ds.Neutral))
	}
	if pv := op.Proof; pv != nil {
		t = append(t, ds.Event{Tone: ds.Success, Who: ds.Raw(pv.By), What: ds.M(i18n.OutboundEventProof), At: pv.At})
	}
	return t
}

// outboundLineHead names a form's line: the item, what it is and its unit.
func outboundLineHead(l OutboundLine) ds.Msg {
	return ds.M(i18n.OutboundLine, l.No, l.Description, l.Unit)
}

// outboundLineHidden are the fields each line of a form sends beside its
// quantity: the item's number and unit, in the lines' order.
func outboundLineHidden(l OutboundLine) []ds.Hidden {
	return []ds.Hidden{{Name: FieldDeliveryItem, Value: strconv.Itoa(int(l.No))}, {Name: FieldDeliveryUnit, Value: l.Unit}}
}
