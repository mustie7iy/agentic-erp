package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SalesOrders is the sales orders' list (ADR-0067, ADR-0085): the
// statuses as tabs, filtered by company, credit block, number and the
// customer a link chose, each order linked to its page; the new order's
// form for a person who may create one.
func SalesOrders(s Shell, l SalesOrderList) templ.Component {
	return Screen(s, salesOrdersPage(l))
}

// salesOrdersPage fills the list.
func salesOrdersPage(l SalesOrderList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.SalesOrderListTitle), Sub: ds.M(i18n.SalesOrderListLead),
			Tabs: statusTabs(i18n.SalesOrderStatusNav, l.Tabs)},
		Filters: salesOrderFilters(l.Filters),
	}
	var actions []templ.Component
	if l.Capture {
		actions = append(actions, ds.Button{Label: ds.M(i18n.SalesCaptureLink), Href: SalesCapturePath, Icon: "arrow-upload"})
	}
	if l.New {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OrderEntryNew), Kind: ds.Primary, Href: NewSalesOrderPath, Icon: "add"})
	}
	p.Header.Actions = ds.Group(actions...)
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.SalesOrderListRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = salesOrdersTable(l)
	}
	return p
}

// salesOrderFilters are the list's filters, a plain GET form keeping the
// status and the customer, which a chip shows and removes, keeping the
// other filters.
func salesOrderFilters(f SalesOrderFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: SalesOrdersPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}, {Name: FieldSalesCustomer, Value: f.Customer}},
		Clear: SalesOrdersFor(statusOnly(f.Status))}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("orders-company", f.Companies))
	}
	bar.Fields = append(bar.Fields,
		ds.Field{Kind: ds.SelectField, ID: "orders-credit", Name: FieldCreditBlock, Label: ds.M(i18n.SalesOrderCredit),
			Options: labelOptions(i18n.SalesOrderCreditAll, f.Credit)},
		ds.Field{Kind: ds.SelectField, ID: "orders-blocked", Name: FieldDeliveryBlocked, Label: ds.M(i18n.SalesOrderDeliveryBlock),
			Options: labelOptions(i18n.SalesOrderBlockedAll, f.Blocked)},
		ds.Field{ID: "orders-number", Name: FieldDocumentNumber, Label: ds.M(i18n.SalesOrderNumberFilter), Value: f.Number, Code: true})
	if f.Customer != "" {
		label := ds.M(i18n.SalesOrderCustomerChosen)
		if f.CustomerName != "" {
			label = ds.M(i18n.SalesOrderCustomerChip, f.CustomerName)
		}
		bar.Chips = []ds.Chip{{Label: label, Remove: SalesOrdersFor(salesOrderKept(f))}}
	}
	return bar
}

// salesOrderKept are the list's filters but its customer.
func salesOrderKept(f SalesOrderFilters) url.Values {
	keep := url.Values{FieldStatus: {f.Status}, FieldDocumentNumber: {f.Number}}
	for _, c := range f.Companies {
		if c.Selected {
			keep.Set(FieldCompany, c.Value)
		}
	}
	for _, c := range f.Credit {
		if c.Selected {
			keep.Set(FieldCreditBlock, c.Value)
		}
	}
	for _, c := range f.Blocked {
		if c.Selected {
			keep.Set(FieldDeliveryBlocked, c.Value)
		}
	}
	return keep
}

// salesOrdersTable is a page of orders. A customer's name is data.
func salesOrdersTable(l SalesOrderList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SalesOrderListTitle),
		Columns: columns([]i18n.Key{i18n.SalesOrderNumber, i18n.SalesOrderDate, i18n.SalesOrderCustomer, i18n.InvoiceCompany, i18n.SalesOrderNet,
			i18n.SalesOrderStatus, i18n.SalesOrderRequested}, i18n.SalesOrderNet),
		Empty:      ds.Empty{Icon: "handshake", Title: ds.M(i18n.SalesOrderListEmpty), Body: ds.M(i18n.SalesOrderListEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), partyCell(r.Customer), party(r.Company),
			money(r.Net), salesOrderState(r.Status, r.Credit), optionalDate(r.Requested)}})
	}
	return t
}

// salesOrderState is an order's status in words and, while it has one,
// its credit block beside it.
func salesOrderState(status, credit Label) templ.Component {
	state := []templ.Component{labelTag(status, salesOrderTone(status))}
	if credit.Raw != "" && credit.Raw != "none" {
		state = append(state, ds.Value(" "), ds.Tag{Label: labelMsg(credit), Tone: creditTone(credit), Small: true})
	}
	return ds.Group(state...)
}

// salesOrderTone is the tone of an order's status; the word says it.
func salesOrderTone(l Label) string {
	switch l.Key {
	case i18n.SalesOrderStatusConfirmed:
		return ds.Success
	case i18n.SalesOrderStatusDraft:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// creditTone is the tone of an order's credit block.
func creditTone(l Label) string {
	switch l.Key {
	case i18n.SalesOrderCreditBlocked:
		return ds.Warning
	case i18n.SalesOrderCreditRejected:
		return ds.Danger
	case i18n.SalesOrderCreditReleased:
		return ds.Success
	default:
		return ds.Neutral
	}
}
