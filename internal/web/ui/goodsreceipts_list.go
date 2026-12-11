package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// GoodsReceipts is the goods receipts' list (batch 118) on the list
// template (ADR-0085): receipts, returns and their reversals of a
// company or of every one, the latest first, each linked to its page. A
// receipt is posted from its purchase order's page, so the list leads to
// the orders.
func GoodsReceipts(s Shell, l GRList) templ.Component {
	return Screen(s, goodsReceiptsPage(l))
}

// goodsReceiptsPage fills the list.
func goodsReceiptsPage(l GRList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.GRTitle), Sub: ds.M(i18n.GRLead),
			Actions: ds.Button{Label: ds.M(i18n.GROrders), Href: PurchaseOrdersPath}},
		Filters: grFilters(l),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.GRRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = grTable(l)
	}
	return p
}

// grFilters are the list's filters, a plain GET form: the company, a
// document's number and the posting dates. An order's filter comes from
// the order's page: the form keeps it, and a chip removes it.
func grFilters(l GRList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: GoodsReceiptsPath, Clear: GoodsReceiptsFor(url.Values{GoodsReceiptOrder: {f.Order}}),
		Hidden: []ds.Hidden{{Name: GoodsReceiptOrder, Value: f.Order}}}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("gr-company", l.Companies))
	}
	bar.Fields = append(bar.Fields,
		ds.Field{ID: "gr-number", Name: FieldNumber, Label: ds.M(i18n.GRFilterNumber), Value: f.Number, Code: true},
		msgError(ds.Field{Kind: ds.DateField, ID: "gr-from", Name: FieldFrom, Label: ds.M(i18n.GRFilterFrom), Value: f.From}, f.FromError),
		msgError(ds.Field{Kind: ds.DateField, ID: "gr-to", Name: FieldTo, Label: ds.M(i18n.GRFilterTo), Value: f.To}, f.ToError))
	if f.Order != "" {
		bar.Chips = []ds.Chip{{Label: ds.M(i18n.GRForOrder), Remove: l.AllOrders}}
	}
	return bar
}

// grTable is a page of movements. The reference is the supplier's
// delivery note: data.
func grTable(l GRList) ds.Table {
	t := ds.Table{
		Caption:    ds.M(i18n.GRListLabel),
		Columns:    columns([]i18n.Key{i18n.GRNumber, i18n.GRMovement, i18n.GRPosting, i18n.InvoiceCompany, i18n.GRReference, i18n.GRItems}, i18n.GRItems),
		Empty:      ds.Empty{Icon: "vehicle-truck-profile", Title: ds.M(i18n.GREmpty), Body: ds.M(i18n.GREmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), grMovement(r.Movement, r.Reversal), ds.Date(r.Posting), party(r.Company), ds.Data(r.Reference), number(r.Items),
		}})
	}
	return t
}

// grMovement is a movement's type in words: a reversal stands out from
// the receipt or the return it undoes.
func grMovement(l Label, reversal bool) ds.Tag {
	if reversal {
		return labelTag(l, ds.Warning)
	}
	return labelTag(l, ds.Info)
}
