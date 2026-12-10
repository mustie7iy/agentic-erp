package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// grStockTypes are the stock types a receipt may name (the API's open
// enumeration), by their words.
var grStockTypes = []struct {
	value string
	label i18n.Key
}{{"unrestricted", i18n.GRStockUnrestricted}, {"quality_inspection", i18n.GRStockQuality}, {"blocked", i18n.GRStockBlocked}}

// NewGoodsReceipt is the form that posts a goods receipt against a
// purchase order, or a return to its supplier (postGoodsReceipt): the
// order's items with what the order says is ordered, received and open,
// a quantity for each, and the document's dates and reference. Every
// rule is the API's (tolerances, batches, serial numbers, what may go
// back): the form compares and adds no quantities.
func NewGoodsReceipt(s Shell, f GRForm) templ.Component {
	return Screen(s, grFormPage(f))
}

// grTexts are the texts that differ between the receipt and the return.
type grTexts struct{ title, lead, quantity, submit i18n.Key }

func (f GRForm) texts() grTexts {
	if f.Return {
		return grTexts{i18n.GRReturnTitle, i18n.GRReturnLead, i18n.GRQuantityReturn, i18n.GRSubmitReturn}
	}
	return grTexts{i18n.GRNewTitle, i18n.GRNewLead, i18n.GRQuantityReceive, i18n.GRSubmitReceipt}
}

// action is the address the form posts to.
func (f GRForm) action() string {
	if f.Return {
		return ReturnGoodsReceiptFor(f.OrderID)
	}
	return NewGoodsReceiptFor(f.OrderID)
}

// grFormPage fills the page for the state the form is in: no form for a
// person who may not post, nor without an order.
func grFormPage(f GRForm) templ.Component {
	tx := f.texts()
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.GRTitle), Href: GoodsReceiptsPath}, {Label: ds.M(tx.title)}},
		Title:      ds.M(tx.title), Sub: ds.M(tx.lead),
	}
	switch {
	case f.Barred:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.GRBarredTitle), Body: ds.M(i18n.GRBarred)}}
	case f.NoOrder:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Danger, Title: ds.M(i18n.GRNoOrderTitle), Body: ds.M(i18n.GRNoOrder),
			Actions: ds.Button{Label: ds.M(i18n.GROrders), Href: PurchaseOrdersPath}}}
	}
	header.Facts = ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.GRItemOrder), Value: ds.Link{Label: ds.Raw(f.OrderNumber), Href: f.Order, Code: true}},
		{Label: ds.M(i18n.InvoiceSupplier), Value: party(f.Supplier)}}}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: grForm(f, tx)}
}

// grForm is the form: a real form posting the CSRF token and its own
// idempotency key, the document's fields, then each order item as a
// group of its own.
func grForm(f GRForm, tx grTexts) ds.Form {
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.DateField, ID: "gr-posting", Name: FieldPostingDate, Label: ds.M(i18n.GRPosting), Help: ds.M(i18n.GRPostingHint),
			Value: f.Posting, Required: true}, f.PostingError),
		msgError(ds.Field{Kind: ds.DateField, ID: "gr-doc-date", Name: FieldDocDate, Label: ds.M(i18n.GRDocDate), Value: f.DocDate, Required: true},
			f.DocDateError),
		msgError(ds.Field{ID: "gr-reference", Name: FieldReference, Label: ds.M(i18n.GRReference), Help: ds.M(i18n.GRReferenceHint), Value: f.Reference,
			Optional: true, Attrs: templ.Attributes{"translate": "no"}}, f.ReferenceError),
	}
	if f.Return {
		fields = append(fields, msgError(ds.Field{Kind: ds.TextAreaField, ID: "gr-reason", Name: FieldGRReason, Label: ds.M(i18n.GRReasonLabel),
			Help: ds.M(i18n.GRReasonHint), Value: f.Reason, Required: true, Wide: true, Attrs: templ.Attributes{"translate": "no"}}, f.ReasonError))
	}
	groups := make([]templ.Component, 0, len(f.Items))
	for _, it := range f.Items {
		groups = append(groups, grItemFields(it, f.Return, tx))
	}
	form := ds.Form{Action: f.action(), CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.GRSectionDocument), Fields: fields}},
		Body:     ds.Card{Title: ds.M(i18n.GRSectionItems), Body: ds.Group(groups...)},
		Actions:  ds.Group(ds.Button{Label: ds.M(tx.submit), Kind: ds.Primary, Submit: true}, ds.Button{Label: ds.M(i18n.GRBackToOrder), Href: f.Order})}
	if f.ItemsError != "" {
		form.Errors = &ds.Message{ID: "gr-items-error", Title: ds.M(f.ItemsError)}
	}
	return form
}

// grItemFields is an order item's group: its quantity, and for a stock
// item its batch and serial numbers (a receipt's stock type and a new
// batch's dates besides: a return names neither), then what the order
// says of the item.
func grItemFields(it GRFormItem, returning bool, tx grTexts) ds.Fieldset {
	id := func(part string) string { return "gr-" + part + "-" + strconv.FormatInt(int64(it.No), 10) }
	raw := templ.Attributes{"translate": "no"}
	fields := []ds.Field{msgError(ds.Field{Kind: ds.AmountField, ID: id("quantity"), Name: GRField(FieldGRQuantity, it.No), Label: ds.M(tx.quantity),
		Value: it.Quantity, Unit: it.Unit}, it.QuantityError)}
	if it.Stock {
		if !returning {
			fields = append(fields, ds.Field{Kind: ds.SelectField, ID: id("stock-type"), Name: GRField(FieldGRStockType, it.No),
				Label: ds.M(i18n.GRItemStockType), Options: grStockOptions(it.StockType)})
		}
		fields = append(fields, ds.Field{ID: id("batch"), Name: GRField(FieldGRBatch, it.No), Label: ds.M(i18n.GRItemBatch), Help: ds.M(i18n.GRBatchHint),
			Value: it.Batch, Code: true, Optional: true, Attrs: raw})
		if !returning {
			fields = append(fields,
				msgError(ds.Field{Kind: ds.DateField, ID: id("made"), Name: GRField(FieldGRMade, it.No), Label: ds.M(i18n.GRMade), Help: ds.M(i18n.GRMadeHint),
					Value: it.Made, Optional: true}, it.MadeError),
				msgError(ds.Field{Kind: ds.DateField, ID: id("expires"), Name: GRField(FieldGRExpires, it.No), Label: ds.M(i18n.GRExpires),
					Value: it.Expires, Optional: true}, it.ExpiresError))
		}
		fields = append(fields, ds.Field{Kind: ds.TextAreaField, ID: id("serials"), Name: GRField(FieldGRSerials, it.No), Label: ds.M(i18n.GRItemSerials),
			Help: ds.M(i18n.GRSerialsHint), Value: it.Serials, Code: true, Optional: true, Wide: true, Attrs: raw})
	}
	return ds.Fieldset{Legend: ds.M(i18n.GRItemLegend, strconv.FormatInt(int64(it.No), 10), it.Description), Fields: fields, Below: grItemFacts(it)}
}

// grStockOptions are the stock types to choose from, first the API's
// default (none named); a value typed that is none of them is kept.
func grStockOptions(chosen string) []ds.Option {
	out := []ds.Option{{Value: "", Label: ds.M(i18n.GRStockDefault)}}
	known := chosen == ""
	for _, st := range grStockTypes {
		out = append(out, ds.Option{Value: st.value, Label: ds.M(st.label), Selected: st.value == chosen})
		known = known || st.value == chosen
	}
	if !known {
		out = append(out, ds.Option{Value: chosen, Label: ds.Raw(chosen), Selected: true})
	}
	return out
}

// grItemFacts are what the order says of the item, as the API computed
// it: the workspace subtracts nothing.
func grItemFacts(it GRFormItem) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.GROrdered), Value: ds.Money(it.Ordered.Value, it.Ordered.Unit)}}
	if it.Received != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GRReceived), Value: ds.Money(it.Received.Value, it.Received.Unit)})
	}
	switch {
	case it.Completed:
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GROpen), Value: ds.Tag{Label: ds.M(i18n.GRCompleted), Tone: ds.Success}})
	case it.Open != nil:
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GROpen), Value: ds.Money(it.Open.Value, it.Open.Unit)})
	}
	if it.Location != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.GRLocation), Value: ds.Raw(it.Location)})
	}
	return ds.Facts{Items: facts}
}
