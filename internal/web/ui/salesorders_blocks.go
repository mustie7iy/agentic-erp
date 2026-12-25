package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SalesOrderChangesScreen is a page of an order's changes under the
// order's header, the latest first: each with who made it, when and why,
// and what it changed with its values before and after, as the API kept
// them.
func SalesOrderChangesScreen(s Shell, cp SalesOrderChangesPage) templ.Component {
	return Screen(s, salesOrderChangesDocument(cp))
}

// salesOrderChangesDocument fills the document.
func salesOrderChangesDocument(cp SalesOrderChangesPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: salesOrderHeader(cp.Header, "", "", "", "")}
	if cp.Refusal != nil {
		p.Notice = RefusalMessage(*cp.Refusal)
		return p
	}
	if len(cp.Changes) == 0 {
		p.Body = ds.Card{Body: ds.Empty{Icon: "history", Title: ds.M(i18n.SalesOrderChangesNone), Body: ds.M(i18n.SalesOrderChangesNoneBody)}}
		return p
	}
	body := make([]templ.Component, 0, len(cp.Changes)+1)
	for _, c := range cp.Changes {
		body = append(body, salesOrderChangeCard(c))
	}
	if cp.More != "" {
		body = append(body, ds.Pagination{Next: cp.More})
	}
	p.Body = ds.Group(body...)
	return p
}

// salesOrderChangeCard is one change: who, when and why (a person's
// text: data), the order's values it changed, and its items.
func salesOrderChangeCard(c SalesOrderChange) ds.Card {
	facts := []ds.Fact{
		{Label: ds.M(i18n.SalesOrderChangeBy), Value: principal(c.By)},
		{Label: ds.M(i18n.SalesOrderChangeAt), Value: ds.Date(c.At.UTC())},
		{Label: ds.M(i18n.SalesOrderChangeReason), Value: ds.Data(c.Reason)},
		{Label: ds.M(i18n.SalesOrderNet), Value: beforeAfter(money(c.NetBefore), money(c.NetAfter))},
	}
	if c.CreditBefore != c.CreditAfter {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderCredit), Value: beforeAfter(labelMsg(c.CreditBefore), labelMsg(c.CreditAfter))})
	}
	if c.DateBefore != nil || c.DateAfter != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderRequested), Value: beforeAfter(optionalDate(c.DateBefore), optionalDate(c.DateAfter))})
	}
	if c.TermBefore != c.TermAfter {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderTerm), Value: beforeAfter(code(c.TermBefore), code(c.TermAfter))})
	}
	body := []templ.Component{ds.Facts{Rows: true, Items: facts}}
	if len(c.Items) > 0 {
		body = append(body, salesOrderChangeItems(c))
	}
	return ds.Card{Title: ds.M(i18n.SalesOrderChangeTitle, c.No, c.Version), Body: ds.Group(body...)}
}

// beforeAfter is a value before a change and after it.
func beforeAfter(before, after templ.Component) templ.Component {
	return ds.Group(before, ds.Value(" "), ds.M(i18n.SalesOrderChangeTo), ds.Value(" "), after)
}

// salesOrderChangeItems are the items a change touched, each with its
// quantity and net value before and after it.
func salesOrderChangeItems(c SalesOrderChange) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SalesOrderChangeItems, c.No),
		Columns: columns([]i18n.Key{i18n.SalesOrderItem, i18n.SalesOrderChangeKind, i18n.SalesOrderChangeQuantityBefore, i18n.SalesOrderChangeQuantityAfter,
			i18n.SalesOrderChangeNetBefore, i18n.SalesOrderChangeNetAfter, i18n.SalesOrderChangeReason},
			i18n.SalesOrderChangeQuantityBefore, i18n.SalesOrderChangeQuantityAfter, i18n.SalesOrderChangeNetBefore, i18n.SalesOrderChangeNetAfter),
		Density: "compact",
	}
	for _, it := range c.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), labelMsg(it.Change), ds.Money(it.QuantityBefore, it.Unit),
			ds.Money(it.QuantityAfter, it.Unit), money(it.NetBefore), money(it.NetAfter), ds.Excerpt(it.Reason)}})
	}
	return t
}

// CreditBlocks is a company's credit block worklist (ADR-0066, ADR-0085):
// its orders blocked for credit, the longest blocked first, each linked
// to its page, where a credit manager releases or rejects it, and to its
// customer's credit limit.
func CreditBlocks(s Shell, l CreditBlockList) templ.Component {
	return Screen(s, creditBlocksPage(l))
}

// creditBlocksPage fills the list.
func creditBlocksPage(l CreditBlockList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.SalesOrderBlocksTitle), Sub: ds.M(i18n.SalesOrderBlocksLead)},
		Filters: creditBlockFilters(l),
	}
	if l.Today != nil {
		p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SalesOrderBlocksToday), Value: ds.Date(*l.Today)},
			{Label: ds.M(i18n.SalesOrderBlocksZone), Value: ds.Code(l.TimeZone)}}}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.SalesOrderBlocksRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.NoCompany:
		p.Notice = ds.Message{Title: ds.M(i18n.SalesOrderBlocksNoCompany), Body: ds.M(i18n.SalesOrderBlocksNoCompanyBody)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = creditBlocksTable(l)
	}
	return p
}

// creditBlockFilters choose the worklist's company, a plain GET form
// keeping the customer a link chose, which a chip shows and removes.
func creditBlockFilters(l CreditBlockList) ds.FilterBar {
	bar := ds.FilterBar{Action: CreditBlocksPath, Hidden: []ds.Hidden{{Name: FieldSalesCustomer, Value: l.Customer}}}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "blocks-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(l.Companies)})
	}
	if l.Customer != "" {
		label := ds.M(i18n.SalesOrderCustomerChosen)
		if l.CustomerName != "" {
			label = ds.M(i18n.SalesOrderCustomerChip, l.CustomerName)
		}
		keep := url.Values{}
		for _, c := range l.Companies {
			if c.Selected {
				keep.Set(FieldCompany, c.Value)
			}
		}
		bar.Chips = []ds.Chip{{Label: label, Remove: CreditBlocksFor(keep)}}
	}
	return bar
}

// creditBlocksTable is a page of the worklist: each order's customer and
// its payer, whose credit limit blocked it and is linked, its gross value
// as its block recorded it, in its own currency and in the company's,
// when it was blocked and for how many days, as the API counts them.
func creditBlocksTable(l CreditBlockList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SalesOrderBlocksTitle),
		Columns: columns([]i18n.Key{i18n.SalesOrderNumber, i18n.SalesOrderDate, i18n.SalesOrderCustomer, i18n.SalesOrderPayer, i18n.SalesOrderBlocksGross,
			i18n.SalesOrderBlocksCompanyGross, i18n.SalesOrderBlocksOn, i18n.SalesOrderBlocksAge, i18n.CustomerCreditLimit},
			i18n.SalesOrderBlocksGross, i18n.SalesOrderBlocksCompanyGross, i18n.SalesOrderBlocksAge),
		Empty:      ds.Empty{Icon: "prohibited", Title: ds.M(i18n.SalesOrderBlocksEmpty), Body: ds.M(i18n.SalesOrderBlocksEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		limit := templ.Component(none)
		if r.LimitPath != "" {
			limit = ds.Actions{{Label: ds.M(i18n.SalesOrderBlocksLimit), Href: r.LimitPath}}
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), partyCell(r.Customer), partyCell(r.Payer),
			optionalMoney(r.Gross), optionalMoney(r.CompanyGross), ds.Date(r.BlockedOn), ds.M(i18n.SalesOrderBlocksDays, r.Age), limit}})
	}
	return t
}
