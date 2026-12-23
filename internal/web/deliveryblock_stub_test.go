package web

import (
	"net/http"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestDeliveryBlocksStubbed: an order is created with a delivery block
// typed in small letters and sent in capitals; a block of no shape is
// said on its field before the API; a change sends the block only when
// it was changed, null when it was emptied; the orders' list asks for
// blocked orders, and a choice it does not know is a wrong query (V259,
// lane scrsales).
func TestDeliveryBlocksStubbed(t *testing.T) {
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldCurrency: "EUR", ui.FieldOrderEntryBlock: "cr_01"}
	line := map[string]string{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2",
		ui.FieldOrderEntryUnit: "H", ui.FieldOrderEntryPrice: "90.00", ui.FieldOrderEntryAccount: "400000"}
	r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, line))
	if got := o.sentJSON(t, "POST /v1/sales-orders")["delivery_block_code"]; r.status != http.StatusSeeOther || got != "CR_01" {
		t.Errorf("a blocked order: got %d with block %v, want 303 with CR_01", r.status, got)
	}
	header[ui.FieldOrderEntryBlock] = "not a code"
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, line))
	status(t, "a block of no shape", r, http.StatusUnprocessableEntity)
	holds(t, "a block of no shape", r.page(t).mainText(), "Type the block's code")

	so := o.stubSalesOrder("confirmed")
	so.DeliveryBlockCode, so.DeliveryBlock = gen.NewOptString("CR"), gen.NewOptString("Credit check")
	o.gives(t, so)
	edit := ui.SalesOrderEditPath(o.order.String())
	held := formValues(b.get(edit).page(t).form(edit))
	if got := held.Get(ui.FieldOrderEntryBlock); got != "CR" {
		t.Errorf("the change's form: got block %q, want CR", got)
	}
	for name, tc := range map[string]struct {
		block string
		want  any
		sent  bool
	}{
		"kept":    {"CR", nil, false},
		"removed": {"", nil, true},
		"another": {"QA", "QA", true},
	} {
		t.Run(name, func(t *testing.T) {
			held.Set(ui.FieldOrderEntryBlock, tc.block)
			held.Set(ui.FieldOrderEntryReason, "Released by credit")
			held.Set("csrf_token", token)
			b.do(http.MethodPost, edit, held)
			sent := o.sentJSON(t, "POST /v1/sales-orders/"+o.order.String()+":change")
			got, there := sent["delivery_block_code"]
			if there != tc.sent || got != tc.want {
				t.Errorf("the change: got block %v (sent %v), want %v (sent %v)", got, there, tc.want, tc.sent)
			}
		})
	}
}

// TestDeliveryBlockedListStubbed: the orders' list passes its delivery
// block filter on and refuses one it does not know.
func TestDeliveryBlockedListStubbed(t *testing.T) {
	_, b, _ := newSalesStub(t, salesEveryone...)
	p := b.get(ui.SalesOrdersPath + "?" + ui.FieldDeliveryBlocked + "=true").page(t)
	if v := formValues(p.form(ui.SalesOrdersPath)); v.Get(ui.FieldDeliveryBlocked) != "true" {
		t.Errorf("the list's filter: got %v, want delivery_blocked=true kept", v)
	}
	status(t, "a choice it does not know", b.get(ui.SalesOrdersPath+"?"+ui.FieldDeliveryBlocked+"=maybe"), http.StatusBadRequest)
}
