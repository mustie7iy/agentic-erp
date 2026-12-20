package web

import (
	"fmt"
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
	requisition     string // an approved requisition of company 2000: 2 EA of "Laptop stand" at EUR 10.00 on CC100, of the supplier
	released        uuid.UUID
}

// orderFormStack is the workspace in front of a configured tenant whose
// buyer orders for company 2000 (EUR): supplier BP90000001, cost center
// CC100, plant P100 with its storage location P100S and the material
// "Bolt M8" kept there; a viewer may read orders but not create them.
func orderFormStack(t *testing.T) (*stack, *orderFormData) {
	t.Helper()
	d := &orderFormData{}
	permissions := append([]string{permCreateOrders, permReadOrders, "procurement.contract.read"}, fixture.JournalPermissions...)
	s := newStack(t, stackOptions{permissions: append(permissions, fixture.InventoryPermissions...), extend: fixture.Inventory, seed: func(f fixture.Env) {
		d.f = f
		d.centers = f.Centers(t)
		d.plant, d.location = f.Plant(t, f.DE, "P100")
		_, d.bolt = f.Stock(t, f.DE, d.plant, d.location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "100"})
		req, _ := f.Must(201, "POST", "/v1/requisitions", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "supplier_id": %q, "items": [
			{"description": "Laptop stand", "quantity": {"value": "2", "unit": "EA"}, "unit_price": {"amount": "10.00", "currency": "EUR"},
			"account_id": %q, "cost_center_id": %q}]}`, f.DE, f.Supplier, f.Account(t, "2000", "520000"), d.centers.Cost), "")
		d.requisition = req["id"].(string)
		_, tag := f.Must(200, "GET", "/v1/requisitions/"+d.requisition, "", "")
		if got, _ := f.Must(200, "POST", "/v1/requisitions/"+d.requisition+":submit", "", tag); got["status"] != "approved" {
			f.Approve(t, d.requisition)
		}
		d.released = f.Order(t, f.Supplier, "4500000099")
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
	t.Parallel()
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
	id := wentTo(t, r, ui.PurchaseOrdersPath+"/", "?done=saved")
	holds(t, "the order saved", b.get(r.location()).page(t).mainText(), "The draft is saved.")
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

// TestOrderFormFromARequisition: the form opened from an approved
// requisition holds its company, currency, supplier and items by their
// codes; saved, the order is the requisition's, which is then ordered. A
// requisition that is none is said above a form that orders none.
func TestOrderFormFromARequisition(t *testing.T) {
	t.Parallel()
	s, d := orderFormStack(t)
	b := s.as(d.buyer)
	path := ui.NewPurchaseOrderFor(d.requisition)
	p := b.get(path).page(t)
	holds(t, "the form from a requisition", p.mainText(), "This order is created from a requisition")
	v := formValues(p.form(ui.NewPurchaseOrderPath))
	for name, want := range map[string]string{ui.FieldCompany: d.f.DE.String(), ui.FieldSupplier: "BP90000001", ui.FieldCurrency: "EUR",
		ui.FieldPODescription: "Laptop stand", ui.FieldPOQuantity: "2", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "10.00", ui.FieldPOAccount: "520000",
		ui.FieldPOCostCenter: "CC100", ui.FieldPORequisition: d.requisition} {
		if got := v.Get(name); got != want {
			t.Errorf("the form from a requisition, %s: got %q, want %q", name, got, want)
		}
	}
	id := wentTo(t, b.do(http.MethodPost, ui.NewPurchaseOrderPath, v), ui.PurchaseOrdersPath+"/", "?done=saved")
	var of, status string
	pgtest.Scan(t, `SELECT o.requisition_id::text, r.status FROM procurement.purchase_order o JOIN procurement.requisition r ON r.id = o.requisition_id WHERE o.id = $1`,
		[]any{id}, &of, &status)
	if of != d.requisition || status != "ordered" {
		t.Errorf("the order from the requisition: got requisition %s, now %s, want %s, ordered", of, status, d.requisition)
	}
	r := b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderForm(t, b, path, nil, orderLineTyped{ui.FieldPODescription: "Again", ui.FieldPOQuantity: "1",
		ui.FieldPOUnit: "EA", ui.FieldPOPrice: "1.00", ui.FieldPOAccount: "520000"}))
	status2 := r.page(t).mainText()
	holds(t, "a requisition ordered already", status2, "The order was not saved", "no longer in the status")
	gone := b.get(ui.NewPurchaseOrderFor(uuid.NewString()))
	if gone.status != http.StatusOK {
		t.Errorf("a requisition that is none: got status %d, want the form, 200", gone.status)
	}
	gp := gone.page(t)
	holds(t, "a requisition that is none", gp.mainText(), "The requisition could not be read")
	if got := formValues(gp.form(ui.NewPurchaseOrderPath)).Get(ui.FieldPORequisition); got != "" {
		t.Errorf("a requisition that is none: the form still orders %q", got)
	}
}

// TestOrderFormRefusals: a person who may not create orders gets no form
// and no suggestions, on GET or POST, with 403; what is wrong is said
// before the API is called and what the API refuses beside the field it
// names, with what was typed kept; an order that is no draft leads to its
// page; each route calls only what its inventory lists.
func TestOrderFormRefusals(t *testing.T) {
	s, d := orderFormStack(t)
	b := s.as(d.buyer)
	line := orderLineTyped{ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "520000"}
	header := url.Values{ui.FieldSupplier: {"BP90000001"}, ui.FieldPOOrderDate: {"2026-03-10"}}
	draft := wentTo(t, b.do(http.MethodPost, ui.NewPurchaseOrderPath, orderForm(t, b, newOrderPath(d.f.DE), header, line)), ui.PurchaseOrdersPath+"/", "?done=saved")
	edit := ui.PurchaseOrderEditPath(draft.String())
	rec := recordCalls(t, s)
	with := func(k, v string) orderLineTyped {
		out := orderLineTyped{k: v}
		for name, value := range line {
			if name != k {
				out[name] = value
			}
		}
		return out
	}
	for name, tc := range map[string]struct {
		header url.Values
		line   orderLineTyped
		status int
		wants  []string
	}{
		"nothing typed":                       {url.Values{ui.FieldSupplier: {""}, ui.FieldCurrency: {"eu"}, ui.FieldPOOrderDate: {"soon"}, ui.FieldPOPaymentTerm: {"net 30"}}, orderLineTyped{}, 422, []string{"Enter the supplier's number", "Enter the currency as three capital letters", "Enter a date as year-month-day", "Payment terms are a code", "An order has at least one line."}},
		"a line of nothing right":             {header, orderLineTyped{ui.FieldPOQuantity: "ten", ui.FieldPOUnit: "each!", ui.FieldPOPriceUnit: "0", ui.FieldPOTaxCode: "V1234", ui.FieldPODelivery: "soon", ui.FieldPOContractItem: "x", ui.FieldPODescription: strings.Repeat("x", 201)}, 422, []string{"Enter the quantity as digits", "A unit has 1 to 6 capital letters", "Enter the price.", "Enter a whole number of at least 1.", "A tax code has 1 to 4 letters or digits.", "Enter the account's number.", "A text has at most 200 characters."}},
		"a line that names nothing":           {header, orderLineTyped{ui.FieldPOAccount: "520000"}, 422, []string{"Enter a description or a material.", "Enter the unit, for example EA.", "Enter the quantity."}},
		"codes no list holds":                 {url.Values{ui.FieldSupplier: {"NOBODY"}, ui.FieldPOOrderDate: {"2026-03-10"}, ui.FieldPOPurchasingOrg: {"NOPE"}}, orderLineTyped{ui.FieldPOMaterial: "NO-SUCH", ui.FieldPOQuantity: "1", ui.FieldPOPrice: "1.00", ui.FieldPOAccount: "999999", ui.FieldPOCostCenter: "CC999", ui.FieldPOPlant: "P999", ui.FieldPOLocation: "S1"}, 422, []string{"No supplier has this number or a name that begins so.", "The company has no purchasing organization with this code.", "No material has this number.", "No account of the company's chart has this number.", "The company has no cost center with this code.", "The company has no plant with this code.", "Enter a description or a material."}},
		"several suppliers":                   {url.Values{ui.FieldSupplier: {"BP9000000"}, ui.FieldPOOrderDate: {"2026-03-10"}, ui.FieldPOContract: {"C-1"}}, with(ui.FieldPOLocation, "P100S"), 422, []string{"Several suppliers' names begin so.", "A storage location needs its plant."}},
		"a location and a contract unknown":   {url.Values{ui.FieldSupplier: {"BP90000001"}, ui.FieldPOOrderDate: {"2026-03-10"}, ui.FieldPOContract: {"C-1"}}, orderLineTyped{ui.FieldPODescription: "Paper", ui.FieldPOQuantity: "10", ui.FieldPOUnit: "EA", ui.FieldPOPrice: "12.00", ui.FieldPOAccount: "520000", ui.FieldPOPlant: "P100", ui.FieldPOLocation: "S9"}, 422, []string{"The plant has no storage location with this code.", "The company has no contract with this supplier under this number."}},
		"a tax code the API does not know":    {header, with(ui.FieldPOTaxCode, "ZZ"), 422, []string{"The order was not saved", "procurement.unknown_tax_code", "Tax code: The company has no input tax code"}},
		"payment terms the API does not know": {url.Values{ui.FieldSupplier: {"BP90000001"}, ui.FieldPOOrderDate: {"2026-03-10"}, ui.FieldPOPaymentTerm: {"XX99"}}, line, 422, []string{"The configuration holds no payment terms with this code."}},
		"a currency the API does not know":    {url.Values{ui.FieldSupplier: {"BP90000001"}, ui.FieldPOOrderDate: {"2026-03-10"}, ui.FieldCurrency: {"XXQ"}}, line, 422, []string{"The ERP does not know this currency."}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, path := range []string{ui.NewPurchaseOrderPath, edit} {
				from := path
				if path == ui.NewPurchaseOrderPath {
					from = newOrderPath(d.f.DE)
				}
				form := orderForm(t, b, from, tc.header, tc.line)
				rec.take()
				r := b.do(http.MethodPost, path, form)
				status(t, path, r, tc.status)
				inventoried(t, "POST "+strings.Replace(path, draft.String(), "{id}", 1), rec.take())
				rp := r.page(t)
				holds(t, path, rp.mainText(), tc.wants...)
				got := formValues(rp.form(path))
				for field, want := range tc.line {
					if g := got.Get(field); !strings.EqualFold(g, want) {
						t.Errorf("%s, %s kept: got %q, want %q", path, field, g, want)
					}
				}
			}
		})
	}
	for route, path := range map[string]string{"GET " + ui.NewPurchaseOrderPath: newOrderPath(d.f.DE), "GET " + ui.PurchaseOrdersPath + "/{id}/edit": edit,
		"GET " + ui.POFormSuggestionsPath: ui.POFormSuggestionsFor(d.f.DE.String())} {
		rec.take()
		status(t, route, b.get(path), http.StatusOK)
		inventoried(t, route, rec.take())
	}
	holds(t, "the suggestions", b.get(ui.POFormSuggestionsFor(d.f.DE.String())).body, "BP90000001", d.bolt+" Bolt M8", "CC100 Cost center hundred", "P100 Unit P100",
		"P100S Unit P100S", `value="EA"`)
	if r := b.get(ui.PurchaseOrderEditPath(d.released.String())); r.status != http.StatusSeeOther || r.location() != ui.PurchaseOrderPath(d.released.String()) {
		t.Errorf("a released order's form: got %d to %q, want the way to the order", r.status, r.location())
	}
	status(t, "an order that is none", b.get(ui.PurchaseOrderEditPath(uuid.NewString())), http.StatusNotFound)
	status(t, "an id that is none", b.get(ui.PurchaseOrderEditPath("x")), http.StatusNotFound)
	v := s.as(d.viewer)
	sent := url.Values{"csrf_token": {v.csrf()}, ui.FieldIdempotency: {uuid.NewString()}}
	for name, r := range map[string]response{"the new form": v.get(ui.NewPurchaseOrderPath), "the draft's form": v.get(edit),
		"a new order sent": v.do(http.MethodPost, ui.NewPurchaseOrderPath, sent), "a change sent": v.do(http.MethodPost, edit, sent)} {
		status(t, "a viewer, "+name, r, http.StatusForbidden)
		rp := r.page(t)
		holds(t, "a viewer, "+name, rp.mainText(), "You cannot create or change purchase orders")
		if byID(rp, "poform") != nil {
			t.Errorf("a viewer, %s: the page holds the form", name)
		}
	}
	if got := v.get(ui.POFormSuggestionsFor(d.f.DE.String())).body; strings.Contains(got, "<option") {
		t.Errorf("a viewer's suggestions: got %q, want none", got)
	}
}
