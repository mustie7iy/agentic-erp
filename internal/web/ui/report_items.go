package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OpenItems is the supplier open items with their due dates and aging
// (ADR-0052 §2 and G4, T73j).
func OpenItems(s Shell, op OpenItemsPage) templ.Component {
	return Screen(s, openItemsPage(op))
}

// openItemsPage fills the list: the supplier the filter names in the
// header, the aging of every item the filters select above the filters,
// and a page of the items.
func openItemsPage(op OpenItemsPage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.OpenItemsTitle, i18n.OpenItemsLead), Filters: itemFilters(op.Filters)}
	if op.Clear != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ClearingNew), Icon: "add", Href: op.Clear}
	}
	if op.Supplier != "" {
		p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.OpenItemsOf), Value: ds.Data(op.Supplier)}}}
	}
	switch {
	case op.Invalid:
		p.Notice = reportInvalid()
	case op.Refusal != nil:
		p.Notice = RefusalMessage(*op.Refusal)
	default:
		p.Table = openItemsTable(op)
		if len(op.Rows) > 0 {
			p.Toolbar = reportDownload(op.CSV)
		}
		if len(op.Rows) > 0 && len(op.Aging) > 0 {
			p.Notice = ds.Card{Title: ds.M(i18n.AgingTitle, op.Filters.KeyDate), Body: agingTable(op.Aging)}
		}
	}
	return p
}

// itemFilters are the open items' filters; the reconciliation accounts
// are offered when the chart could be read, the supplier when the person
// may pick one from the suppliers' list or look suppliers up by number
// (or the address named one they may not).
func itemFilters(f ItemFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: OpenItemsPath}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, reportSelect("items-company", FieldCompany, i18n.FilterCompany, f.Companies, ""))
	}
	if f.Accounts != nil {
		bar.Fields = append(bar.Fields, reportSelect("items-account", FieldAccount, i18n.OpenItemsAccount, f.Accounts, ""))
	}
	if lists := f.SupplierList.Listed && !f.SupplierList.Unread; lists || f.Suppliers || f.SupplierError != "" {
		supplier := reportField("items-supplier", FieldSupplier, i18n.OpenItemsSupplier, i18n.OpenItemsSupplierHint, f.Supplier, f.SupplierError)
		supplier.Code, supplier.Attrs = true, typed("")
		bar.Fields = append(bar.Fields, filtered(supplier, f.SupplierList.Search("")))
	}
	bar.Fields = append(bar.Fields,
		reportDate("items-posting-to", FieldPostingDateTo, i18n.OpenItemsPostingTo, "", f.PostingTo, f.PostingError),
		reportDate("items-due-to", FieldDueDateTo, i18n.OpenItemsDueTo, i18n.OpenItemsDueToHint, f.DueTo, f.DueError),
		reportDate("items-key-date", FieldKeyDate, i18n.OpenItemsKeyDate, i18n.OpenItemsKeyDateHint, f.KeyDate, f.KeyDateError),
		reportField("items-aging-days", FieldAgingDays, i18n.AgingDaysField, i18n.AgingDaysHint, f.AgingDays, f.AgingError))
	return bar
}

// agingTable is the open items' aging on the key date: every item the
// filters select, per currency and bucket.
func agingTable(rows []AgingRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AgingCaption), Columns: []ds.Column{reportCol(i18n.AgingBucket), reportCol(i18n.AgingDays),
		reportCol(i18n.BalanceCurrency), reportNum(i18n.AgingItems), reportNum(i18n.AgingAmount)}}
	for _, a := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			ds.Tag{Label: labelMsg(a.Bucket), Tone: agingTone(a.Bucket)}, agingDays(a), ds.Code(a.Currency), number(a.Items), money(a.Amount),
		}})
	}
	return t
}

// agingTone is the tone of an aging bucket; the word says it.
func agingTone(l Label) string {
	switch l.Key {
	case i18n.AgingNotDue:
		return ds.Success
	case i18n.AgingOverdue:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// agingDays are a bucket's days past the due date: none for the items
// not due or without a due date, a range, or more than the last one.
func agingDays(a AgingRow) ds.Msg {
	switch {
	case a.From == 0:
		return ds.M(i18n.LineNone)
	case a.To == 0:
		return ds.M(i18n.AgingDaysMore, a.From-1)
	}
	return ds.M(i18n.AgingDaysRange, a.From, a.To)
}

// openItemsTable is a page of open items, each linked to its entry; its
// reference is data.
func openItemsTable(op OpenItemsPage) ds.Table {
	t := reportTable(i18n.OpenItemsListTitle, i18n.OpenItemsEmpty, op.More,
		reportCol(i18n.OpenItemDocument), reportCol(i18n.EntryLinePartner), reportCol(i18n.EntryReference), reportCol(i18n.EntryPostingDate),
		reportCol(i18n.OpenItemDue), reportCol(i18n.OpenItemDiscount), reportNum(i18n.OpenItemOverdue), reportNum(i18n.EntryLineAmount),
		reportNum(i18n.EntryLineAmountLC))
	for _, r := range op.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: openItemCells(r)})
	}
	return t
}

// openItemCells are one open item's cells: a down payment says so beside
// its number; an item posted without payment terms has no due date, and
// one not overdue no days.
func openItemCells(r OpenItemRow) []templ.Component {
	var document templ.Component = reportEntry(r.Number, r.Entry)
	if r.DownPay {
		document = ds.Group(document, ds.Value(" "), ds.Tag{Label: ds.M(i18n.OpenItemDownPayment), Small: true})
	}
	var partner, due, discount, overdue templ.Component = ds.M(i18n.LineNone), ds.M(i18n.OpenItemNoDue), ds.M(i18n.LineNone), ds.M(i18n.LineNone)
	if r.Partner != "" {
		partner = ds.Code(r.Partner)
	}
	if r.Due != nil {
		due = ds.Date(*r.Due)
	}
	if r.Discount != nil {
		discount = ds.Date(*r.Discount)
	}
	if r.Overdue > 0 {
		overdue = number(int64(r.Overdue))
	}
	return []templ.Component{document, partner, ds.Data(r.Reference), ds.Date(r.Posting), due, discount, overdue, money(r.Amount), money(r.AmountLC)}
}

// GRIRReport is a company's GR/IR positions (ADR-0052 §2, T73j): those
// still open, or every one.
func GRIRReport(s Shell, gp GRIRPage) templ.Component {
	return Screen(s, grirPage(gp))
}

// grirPage fills the list: the company and whether the settled positions
// are shown too.
func grirPage(gp GRIRPage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.GRIRReportTitle, i18n.GRIRReportLead), Filters: ds.FilterBar{Action: GRIRPath}}
	if gp.Companies != nil {
		p.Filters.Fields = append(p.Filters.Fields, reportSelect("grir-company", FieldCompany, i18n.FilterCompany, gp.Companies, ""))
	}
	p.Filters.Fields = append(p.Filters.Fields, ds.Field{Kind: ds.CheckboxField, ID: "grir-all", Name: FieldAllGRIR, Label: ds.M(i18n.GRIRReportAll), Checked: gp.All})
	switch {
	case gp.Invalid:
		p.Notice = reportInvalid()
	case gp.Refusal != nil:
		p.Notice = RefusalMessage(*gp.Refusal)
	default:
		p.Table = grirReportTable(gp)
		if len(gp.Positions) > 0 {
			p.Toolbar = reportDownload(gp.CSV)
		}
	}
	return p
}

// grirReportTable is a page of the positions: each order item's received and
// invoiced quantities in its unit, and its balance.
func grirReportTable(gp GRIRPage) ds.Table {
	t := reportTable(i18n.GRIRReportTitle, i18n.CheckGRIRNone, gp.More,
		reportCol(i18n.GRIROrder), reportCol(i18n.GRIRItem), reportNum(i18n.GRIRReceived), reportNum(i18n.GRIRInvoiced), reportNum(i18n.GRIRBalance),
		reportCol(i18n.GRIRLast))
	t.Empty = ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.CheckGRIRNone)}
	for _, pos := range gp.Positions {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			ds.Code(pos.Order), number(int64(pos.Item)), ds.Money(pos.Received, pos.Unit), ds.Money(pos.Invoiced, pos.Unit),
			money(pos.Balance), ds.Date(pos.Last),
		}})
	}
	return t
}
