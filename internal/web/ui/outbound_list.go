package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OutboundDeliveries is the outbound deliveries' list (ADR-0085): their
// statuses as tabs, filtered by company, delivery number and sales order
// (typed by its number, or the order an address names), each linked to
// its page.
func OutboundDeliveries(s Shell, l OutboundList) templ.Component {
	return Screen(s, outboundListPage(l))
}

// outboundListPage fills the list.
func outboundListPage(l OutboundList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.OutboundTitle), Sub: ds.M(i18n.OutboundLead), Tabs: statusTabs(i18n.OutboundStatusNav, l.Tabs)},
		Filters: outboundFilters(l.Filters),
	}
	var actions []templ.Component
	if l.Order != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OutboundOrderOpen), Href: l.Order})
	}
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OutboundNew), Href: l.New, Kind: ds.Primary, Icon: "arrow-export"})
	}
	if len(actions) > 0 {
		p.Header.Actions = ds.Group(actions...)
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.OutboundRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.OrderUnknown:
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.OutboundOrderUnknownTitle), Body: ds.M(i18n.OutboundOrderUnknown)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = outboundTable(l)
	}
	return p
}

// outboundFilters are the list's filters, a plain GET form keeping the
// status and the order the list is of.
func outboundFilters(f OutboundFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: OutboundDeliveriesPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}, {Name: OutboundOrder, Value: f.Order}},
		Clear: OutboundFor(url.Values{FieldStatus: {f.Status}})}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("outbound-company", f.Companies))
	}
	bar.Fields = append(bar.Fields,
		ds.Field{ID: "outbound-number", Name: FieldNumber, Label: ds.M(i18n.OutboundNumberFilter), Value: f.Number, Code: true},
		ds.Field{ID: "outbound-order", Name: FieldOutboundOrderNumber, Label: ds.M(i18n.OutboundOrderFilter), Value: f.OrderNumber, Code: true})
	return bar
}

// outboundTable is a page of deliveries, the latest first. The customer's
// name is data.
func outboundTable(l OutboundList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.OutboundTitle),
		Columns: columns([]i18n.Key{i18n.OutboundNumber, i18n.OutboundCustomer, i18n.OutboundOrderLabel, i18n.OutboundShipsFrom, i18n.PeriodStatus,
			i18n.OutboundPicking, i18n.OutboundIssueDate}),
		Empty:      ds.Empty{Icon: "arrow-export", Title: ds.M(i18n.OutboundEmpty), Body: ds.M(i18n.OutboundEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		issued := none
		if r.Issued != nil {
			issued = ds.Date(*r.Issued)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), partyCell(r.Customer), code(r.Order),
			outboundShipsFrom(r.Plant, r.Location), labelTag(r.Status, outboundTone(r.Status)), labelTag(r.Picking, outboundPickingTone(r.Picking)), issued}})
	}
	return t
}

// outboundShipsFrom is a plant's and its storage location's codes.
func outboundShipsFrom(plant, location string) templ.Component {
	return ds.Group(ds.Code(plant), ds.Value(" / "), ds.Code(location))
}

// outboundTone is the tone of a delivery's status; the word says it.
func outboundTone(l Label) string {
	switch l.Key {
	case i18n.OutboundStatusCreated:
		return ds.Info
	case i18n.OutboundStatusIssued:
		return ds.Success
	case i18n.OutboundStatusClosedShort:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// outboundPickingTone is the tone of a delivery's picking status.
func outboundPickingTone(l Label) string {
	switch l.Key {
	case i18n.OutboundPickingDone:
		return ds.Success
	case i18n.OutboundPickingPartly:
		return ds.Warning
	default:
		return ds.Neutral
	}
}
