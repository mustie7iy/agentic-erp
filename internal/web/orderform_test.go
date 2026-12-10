package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderFormData is what orderFormStack adds to the tenant.
type orderFormData struct {
	f               fixture.Env
	buyer, viewer   pgtest.Actor
	centers         fixture.JournalCenters
	plant, location uuid.UUID
	bolt            string // the number of a stock material kept at the plant: "Bolt M8", in EA
}

// orderFormStack is the workspace in front of a configured tenant whose
// buyer orders for company 2000 (EUR): supplier BP90000001, cost center
// CC100, plant P100 with its storage location P100S and the material
// "Bolt M8" kept there; a viewer may read orders but not create them.
func orderFormStack(t *testing.T) (*stack, *orderFormData) {
	t.Helper()
	d := &orderFormData{}
	permissions := append([]string{permCreateOrdersForm, permReadOrders, "procurement.contract.read"}, fixture.JournalPermissions...)
	s := newStack(t, stackOptions{permissions: append(permissions, fixture.InventoryPermissions...), extend: fixture.Inventory, seed: func(f fixture.Env) {
		d.f = f
		d.centers = f.Centers(t)
		d.plant, d.location = f.Plant(t, f.DE, "P100")
		_, d.bolt = f.Stock(t, f.DE, d.plant, d.location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "100"})
		d.buyer = f.Person(t, "buyer")
		d.viewer = roleHolder(t, f, "viewer", permReadOrders, permReadCompanies)
	}})
	return s, d
}

// orderLineTyped is a line as a test types it, by the form's field names.
type orderLineTyped map[string]string

// orderForm is the form at path as a browser holds it, with the header's
// fields set and the lines typed in place of its own.
func orderForm(t *testing.T, b *browser, path string, header url.Values, lines ...orderLineTyped) url.Values {
	t.Helper()
	action, _, _ := strings.Cut(path, "?")
	v := formValues(b.get(path).page(t).form(action))
	out := url.Values{}
	for k, vs := range v {
		if !strings.HasPrefix(k, "item_") {
			out[k] = vs
		}
	}
	for k, vs := range header {
		out[k] = vs
	}
	for _, l := range lines {
		for _, fd := range ui.POFormLineFields {
			out.Add(fd.Name, l[fd.Name])
		}
		out.Add(ui.FieldPOLineKept, l[ui.FieldPOLineKept])
	}
	return out
}

// newOrderPath is the new order's form for the company.
func newOrderPath(company uuid.UUID) string {
	return ui.NewPurchaseOrderPath + "?" + ui.FieldCompany + "=" + company.String()
}

// TestOrderFormCreatesAndChanges: the buyer enters an order of an
// account-assigned line and a stock line by codes alone, the header's
// defaults filling what the lines leave empty and the material its
// description and unit; saved, the person goes to the order, which the
// API holds as typed. The draft's form shows it by its codes again with
// the API's total; a change saved to keep editing leads back to the form,
// which says so; a line ticked is left out.
func TestOrderFormCreatesAndChanges(t *testing.T) {
	s, d := orderFormStack(t)
	b := s.as(d.buyer)
	p := b.get(newOrderPath(d.f.DE)).page(t)
	v := formValues(p.form(ui.NewPurchaseOrderPath))
	for name, want := range map[string]string{ui.FieldCurrency: "EUR", ui.FieldFilledFor: d.f.DE.String()} {
		if got := v.Get(name); got != want {
			t.Errorf("the new form, %s: got %q, want %q", name, got, want)
		}
	}
	if v.Get(ui.FieldPOOrderDate) == "" || len(v[ui.FieldPOMaterial]) != blankOrderLines {
		t.Errorf("the new form: order date %q and %d lines, want the company's day and %d lines", v.Get(ui.FieldPOOrderDate), len(v[ui.FieldPOMaterial]), blankOrderLines)
	}
	holds(t, "the new form", p.mainText(), "New purchase order", "The company's currency is EUR.", "520000 ")
	form := orderForm(t, b, newOrderPath(d.f.DE), url.Values{ui.FieldSupplier: {"BP90000001"}, ui.FieldPOOrderDate: {"2026-03-10"},
		ui.FieldPODefault + ui.FieldPOAccount: {"520000"}, ui.FieldPODefault + ui.FieldPODelivery: {"2026-04-01"}},
		orderLineTyped{ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "ea", ui.FieldPOPrice: "12.00", ui.FieldPOCostCenter: "cc100",
			ui.FieldPOTaxCode: "v1"},
		orderLineTyped{},
		orderLineTyped{ui.FieldPOMaterial: d.bolt, ui.FieldPOQuantity: "5", ui.FieldPOPrice: "250.00", ui.FieldPOPriceUnit: "100", ui.FieldPOPlant: "P100",
			ui.FieldPOLocation: "P100S", ui.FieldPODelivery: "2026-04-15"})
	r := b.do(http.MethodPost, ui.NewPurchaseOrderPath, form)
	id := wentTo(t, r, ui.PurchaseOrdersPath+"/", "")
	var number, status, supplier string
	pgtest.Scan(t, `SELECT document_number, status, supplier_id::text FROM procurement.purchase_order WHERE id = $1`, []any{id}, &number, &status, &supplier)
	if status != "draft" || supplier != d.f.Supplier.String() {
		t.Fatalf("the order created: got %s of supplier %s, want a draft of %s", status, supplier, d.f.Supplier)
	}
	item := func(no int) string {
		var got string
		pgtest.Scan(t, `SELECT concat_ws('|', description, uom_code, price_unit, tax_code, delivery_date, cost_center_id, plant_id, storage_location_id)
			FROM procurement.purchase_order_item WHERE purchase_order_id = $1 AND item_no = $2 AND NOT is_removed`, []any{id, no}, &got)
		return got
	}
	if got, want := item(1), "Paper|EA|1|V1|2026-04-01|"+d.centers.Cost.String(); got != want {
		t.Errorf("the paper: got %s, want %s", got, want)
	}
	if got, want := item(2), "Bolt M8|EA|100|2026-04-15|"+d.plant.String()+"|"+d.location.String(); got != want {
		t.Errorf("the bolt: got %s, want %s", got, want)
	}
	edit := ui.PurchaseOrderEditPath(id.String())
	ep := b.get(edit).page(t)
	holds(t, "the draft's form", ep.mainText(), "Change the order", number, "Total as last saved", "132.50")
	ev := formValues(ep.form(edit))
	for name, want := range map[string][]string{ui.FieldSupplier: {"BP90000001"}, ui.FieldPOMaterial: {"", d.bolt}, ui.FieldPOAccount: {"520000", "520000"},
		ui.FieldPOCostCenter: {"CC100", ""}, ui.FieldPOPlant: {"", "P100"}, ui.FieldPOLocation: {"", "P100S"}, ui.FieldPOPriceUnit: {"", "100"},
		ui.FieldPOPrice: {"12.00", "250.00"}, ui.FieldPOPaymentTerm: {"NT30"}} {
		if got := ev[name]; strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("the draft's form, %s: got %q, want %q", name, got, want)
		}
	}
	ev.Set(ui.FieldOp, ui.OpStay)
	ev[ui.FieldPOQuantity] = []string{"20", "5"}
	ev.Add(ui.FieldLineRemove, "2")
	r = b.do(http.MethodPost, edit, ev)
	if r.status != http.StatusSeeOther || r.location() != edit+"?done=saved" {
		t.Fatalf("saved to keep editing: got %d to %q, want the form again: %s", r.status, r.location(), r.body)
	}
	holds(t, "the form after the save", b.get(r.location()).page(t).mainText(), "The draft is saved.", "240.00")
	var left string
	pgtest.Scan(t, `SELECT string_agg(description || ' ' || quantity::text, ',') FROM procurement.purchase_order_item WHERE purchase_order_id = $1 AND NOT is_removed`,
		[]any{id}, &left)
	if !strings.HasPrefix(left, "Paper 20") || strings.Contains(left, ",") {
		t.Errorf("the order changed: got items %q, want 20 of the paper alone", left)
	}
}
