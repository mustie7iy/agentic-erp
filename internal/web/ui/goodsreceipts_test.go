package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// goodsReceiptComponents are the lane receipts's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func goodsReceiptComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"GoodsReceipts":            GoodsReceipts(signedIn(), grList(true)),
		"goods receipts plain":     goodsReceiptsPage(grList(false)),
		"goods receipts invalid":   goodsReceiptsPage(GRList{Invalid: true}),
		"goods receipts refused":   goodsReceiptsPage(GRList{Refusal: &r}),
		"GoodsReceipt":             GoodsReceipt(signedIn(), grPage(true)),
		"goods receipt plain":      grDocument(grPage(false)),
		"NewGoodsReceipt":          NewGoodsReceipt(signedIn(), grFormOf(false, true)),
		"goods receipt form fresh": grFormPage(grFormOf(false, false)),
		"goods return form":        grFormPage(grFormOf(true, true)),
		"goods return form fresh":  grFormPage(grFormOf(true, false)),
		"goods form barred":        grFormPage(GRForm{Barred: true}),
		"goods form no order":      grFormPage(GRForm{Return: true, NoOrder: true}),
	}
}

// grList is the list: a receipt and a reversal of a kind the catalog
// does not name, filtered by an order with a date that is none and a
// next page; or a page of one receipt without filters.
func grList(full bool) GRList {
	receipt := GRRow{Path: "/purchasing/receipts/1", Number: "5000000001", Movement: Label{Key: i18n.GRMovementReceipt}, Posting: day, Items: 2}
	if !full {
		return GRList{Rows: []GRRow{receipt}}
	}
	return GRList{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, More: "/purchasing/receipts?page=t2", AllOrders: GoodsReceiptsPath,
		Filters: GRFilters{Company: "c1", Order: "o1", Number: "5000000001", From: "2026-13-01", FromError: i18n.FilterDateInvalid},
		Rows: []GRRow{receipt, {Path: "/purchasing/receipts/2", Number: "5000000002", Movement: Label{Raw: "161"}, Reversal: true, Posting: day,
			Company: "Acme GmbH", Reference: "DN-7", Items: 1}}}
}

// grPage is a movement: a return just posted, of one order's stock item,
// with everything and a refused reversal; or a reversal of items of two
// orders, read by a person who may read neither orders nor entries.
func grPage(full bool) GRPage {
	gp := GRPage{Number: "5000000002", Movement: Label{Key: i18n.GRMovementReceiptReversal}, Reversal: true, DocDate: day, Posting: day, By: Name{Text: "Avery"},
		At: day, ReversalOf: "/purchasing/receipts/1",
		Items: []GRItem{{No: 1, OrderItem: 1, Quantity: GRQuantity{"-4", "EA"}}, {No: 2, OrderItem: 2, Quantity: GRQuantity{"-1.5", "KG"}}}}
	if full {
		r := refusal()
		gp = GRPage{Number: "5000000003", Movement: Label{Key: i18n.GRMovementReturn}, Company: "Acme GmbH", DocDate: day, Posting: day, Reference: "DN-7",
			Reason: "Damaged in transit", By: Name{Text: "Receiver", Agent: true}, At: day, Order: "/purchasing/orders/o1", Entry: "/journal/entries/9",
			MaterialDocument: "4900000001", Done: i18n.GRDoneReturned, Refusal: &r,
			Items: []GRItem{{No: 1, Order: "/purchasing/orders/o1", OrderNumber: "4500000001", OrderItem: 1, Quantity: GRQuantity{"-4", "EA"}, Batch: "L2612A",
				Serials: []string{"SN-1", "SN-2"}, StockType: &Label{Key: i18n.GRStockUnrestricted}},
				{No: 2, Order: "/purchasing/orders/o2", OrderItem: 3, Quantity: GRQuantity{"-1", "EA"}, StockType: &Label{Raw: "consignment"}}},
			Reverse: &GRReverseForm{Action: "/purchasing/receipts/3/reverse", CSRF: "c", ETag: `"g3"`, Key: "k", Date: "soon", DateError: i18n.GRDateInvalid}}
	}
	return gp
}

// grFormOf is the receipt's form, or the return's, for an order of a
// stock item partly received, an expense item delivered completely and
// one the order says nothing of: sent, with everything wrong and the
// API's refusal, or fresh.
func grFormOf(returning, sent bool) GRForm {
	f := GRForm{Return: returning, OrderID: "o1", OrderNumber: "4500000001", Order: "/purchasing/orders/o1", CSRF: "c", Key: "k",
		DocDate: "2026-03-20", Posting: "2026-03-20",
		Items: []GRFormItem{
			{No: 1, Description: "Paper", Unit: "EA", Ordered: GRQuantity{"10", "EA"}, Received: &GRQuantity{"4", "EA"}, Open: &GRQuantity{"6", "EA"}, Stock: true,
				Location: "0001S Main store", Quantity: "6"},
			{No: 2, Description: "Toner", Unit: "KG", Ordered: GRQuantity{"5", "KG"}, Received: &GRQuantity{"5", "KG"}, Open: &GRQuantity{"0", "KG"}, Completed: true},
			{No: 3, Description: "Freight", Unit: "EA", Ordered: GRQuantity{"1", "EA"}}}}
	if sent {
		r := refusal()
		f.Supplier, f.Reference, f.Reason, f.Refusal = "Supplier GmbH (BP1)", "DN-7", "Damaged", &r
		f.DocDateError, f.PostingError, f.ReferenceError, f.ReasonError, f.ItemsError = i18n.GRDateInvalid, i18n.GRDateInvalid, i18n.GRReferenceLong,
			i18n.GRReasonLong, i18n.GRItemsNeeded
		it := &f.Items[0]
		it.Quantity, it.QuantityError, it.StockType, it.Batch, it.Made, it.Expires, it.Serials = "six", i18n.GRQuantityInvalid, "consignment", "L2612A", "x", "y", "SN-1 SN-2"
		it.MadeError, it.ExpiresError = i18n.GRDateInvalid, i18n.GRDateInvalid
		f.Items[1].Stock, f.Items[1].StockType = true, "blocked"
	}
	return f
}

// TestGoodsReceiptForms: the lane's writes are real forms that post the
// CSRF token and an idempotency key, the reversal the movement's ETag as
// If-Match besides; a receipt's form names each item's fields by the
// order item's number, a stock item's batch, dates, serial numbers and
// stock type with them; a return's names no stock type and no dates.
func TestGoodsReceiptForms(t *testing.T) {
	full := grPage(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"receive": {grForm(grFormOf(false, true), grFormOf(false, true).texts()), "/purchasing/receipts/new?order=o1",
			"csrf_token idempotency_key posting_date document_date reference quantity_1 stock_type_1 batch_1 batch_made_1 batch_expires_1 serials_1 " +
				"quantity_2 stock_type_2 batch_2 batch_made_2 batch_expires_2 serials_2 quantity_3"},
		"return": {grForm(grFormOf(true, false), grFormOf(true, false).texts()), "/purchasing/receipts/return?order=o1",
			"csrf_token idempotency_key posting_date document_date reference reason quantity_1 batch_1 serials_1 quantity_2 quantity_3"},
		"reverse": {grReverseForm(*full.Reverse), "/purchasing/receipts/3/reverse", "csrf_token if_match idempotency_key posting_date"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"g3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestGoodsReceiptFormShowsTheOrdersFigures: the form shows what the
// order says of each item as it is given, an item delivered completely
// in words, and nothing where the order says nothing; a barred person
// and an address without an order get no form.
func TestGoodsReceiptFormShowsTheOrdersFigures(t *testing.T) {
	got := plain(t, grFormPage(grFormOf(false, false)))
	for _, want := range []string{"Item 1: Paper", "Ordered 10 EA", "Received so far 4 EA", "Still to receive 6 EA", "Storage location 0001S Main store",
		"Item 2: Toner", "Still to receive Delivered completely", "Item 3: Freight", "Ordered 1 EA", "Post the goods receipt"} {
		if !strings.Contains(got, want) {
			t.Errorf("the receipt's form: got %q, want it to hold %q", got, want)
		}
	}
	for name, f := range map[string]GRForm{"barred": {Barred: true}, "no order": {NoOrder: true}} {
		if form := find(parse(t, locale(t), grFormPage(f)), "form"); form != nil {
			t.Errorf("%s: got a form, want none", name)
		}
	}
}
