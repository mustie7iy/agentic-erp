package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// IntOrders is the internal orders' list on the list template (ADR-0085):
// the orders of the companies the person may act in, the released ones
// first, by status in tabs, filtered by company, responsible cost
// center, code and type, each linked to its page.
func IntOrders(s Shell, l IntOrderList) templ.Component {
	return Screen(s, intOrdersPage(l))
}

// intOrdersPage fills the list: the new order is the page's primary
// action for a person who may create one; a filter that is not valid or
// the API's refusal takes the table's place.
func intOrdersPage(l IntOrderList) ds.ListPage {
	p := ds.ListPage{Filters: intOrderFilters(l),
		Header: ds.PageHeader{Title: ds.M(i18n.IntOrderTitle), Sub: ds.M(i18n.IntOrderLead), Tabs: statusTabs(i18n.IntOrderTabs, l.Tabs)}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.IntOrderNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	if l.Invalid {
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.IntOrderRefused), Body: ds.M(i18n.FilterInvalid)}
		return p
	}
	if l.Refusal != nil {
		p.Notice = RefusalMessage(*l.Refusal)
		return p
	}
	p.Table = intOrdersTable(l)
	return p
}

// intOrderFilters are the list's filters, a plain GET form keeping the
// status: the company (not offered when the companies could not be
// listed), the chosen company's cost centers, a code and a type.
func intOrderFilters(l IntOrderList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: InternalOrdersPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}}
	if f.Company != "" || f.Center != "" || f.Code != "" || f.Type != "" {
		bar.Clear = IntOrdersFor(map[string][]string{FieldStatus: {f.Status}})
	}
	if len(l.Companies) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "intorder-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}, options(l.Companies)...)})
	}
	if len(l.Centers) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "intorder-center", Name: FieldCostCenter, Label: ds.M(i18n.IntOrderCenter),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.IntOrderCenterAll)}}, options(l.Centers)...)})
	}
	bar.Fields = append(bar.Fields, ds.Field{ID: "intorder-code", Name: FieldIntOrderCode, Label: ds.M(i18n.IntOrderCode), Value: f.Code, Code: true},
		filtered(ds.Field{ID: "intorder-type", Name: FieldIntOrderType, Label: ds.M(i18n.IntOrderType), Value: f.Type, Code: true},
			l.Types.Filter(f.Type, i18n.InvoicesStatusAll)))
	return bar
}

// intOrdersTable is a page of internal orders.
func intOrdersTable(l IntOrderList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.IntOrderListLabel),
		Columns: columns([]i18n.Key{i18n.IntOrderCode, i18n.IntOrderName, i18n.FilterCompany, i18n.IntOrderType, i18n.IntOrderCenter,
			i18n.IntOrderStatus}),
		Empty:      ds.Empty{Icon: "briefcase", Title: ds.M(i18n.IntOrderEmpty), Body: ds.M(i18n.IntOrderEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Code), ds.Data(r.Name), party(r.Company), code(r.Type),
			ds.Code(r.Center), intOrderStatus(r.Status, r.State)}})
	}
	return t
}

// intOrderStatus is an order's status in words, toned by the API's value:
// created waits to be released, released takes postings, closed takes
// none.
func intOrderStatus(l Label, state string) ds.Tag {
	tone := map[string]string{"created": ds.Info, "released": ds.Success}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}
