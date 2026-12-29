package e2e

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of lane scrpur's Purchasing forms (PO 2026-12-22: a
// screen for every operation): a draft contract changed and cancelled, an
// agreement's schedule line entered and the agreement renewed. Each form
// a person types into is sent wrong once and then right; a button has no
// wrong input, and its ledger row waives the refusal.

// contractTerms is the contract as the API holds what a change and a
// renewal write: its status and version, its target, its validity, the
// contract it renews and its items "key description price unit".
func contractTerms(t *testing.T, s contracts, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/contracts/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a contract without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		p, _ := m["unit_price"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v %v %v", m["material_key"], m["description"], p["amount"], m["uom_code"]))
	}
	target, _ := body["target_value"].(map[string]any) // a contract has its target
	return fmt.Sprintf("%v v%v %v %v %v..%v renews=%v: %s", body["status"], body["version"], target["amount"], target["currency"], body["valid_from"],
		body["valid_to"], body["renewal_of_id"], strings.Join(items, ", "))
}

// TestRoundTripsOfContractChanges: the draft changed (refused first for
// a target that is no amount) and cancelled (a button); a line entered
// in the agreement's schedule (refused first for a quantity that is no
// number); the agreement renewed (refused first for a target that is no
// amount), its renewal a draft of its own.
func TestRoundTripsOfContractChanges(t *testing.T) {
	endToEnd(t)
	s := newContracts(t)
	v := visiting(t, s.stack)
	draft, agreement := contractPage(s.draft), contractPage(s.agreement)
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/contracts/"+s.draft.String())
	held := func(t *testing.T) string { t.Helper(); return contractTerms(t, s, s.draft.String()) }
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/edit", page: draft + "/edit", form: "contract-form", press: "contract-send-button",
		wrong: map[string]string{"valid_to": "2030-06-30", "target_value": "plenty"}, field: "target_value",
		right: map[string]string{"target_value": "120000.00"},
		read:  held, want: "draft v2 120000.00 EUR 2026-01-01..2030-06-30 renews=<nil>: CHAIR-01 Office chairs 412.50 EA",
		done: "The draft is changed.", shown: []string{"120,000.00", "2030-06-30", "CHAIR-01"}, list: "/purchasing/contracts?status=draft",
		listed: []string{number, "120,000.00"}})
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/cancel", page: draft, form: "contract-cancel",
		read: held, want: "cancelled v3 120000.00 EUR 2026-01-01..2030-06-30 renews=<nil>: CHAIR-01 Office chairs 412.50 EA",
		done: "The draft is cancelled.", shown: []string{"Cancelled"}, list: "/purchasing/contracts?status=cancelled", listed: []string{number}})

	due := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, l := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts/"+s.agreement.String()+"/schedule-lines") {
			q, _ := l["quantity"].(map[string]any) // a line has its quantity
			value := fmt.Sprint(q["value"])
			if strings.Contains(value, ".") {
				value = strings.TrimSuffix(strings.TrimRight(value, "0"), ".")
			}
			out = append(out, fmt.Sprintf("%v %v %v %v on %v", l["line_no"], l["status"], value, q["unit"], l["delivery_date"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/new-line", page: agreement, form: "contract-new-line",
		wrong: map[string]string{"delivery_date": "2027-03-01", "quantity": "a few"}, field: "quantity", right: map[string]string{"quantity": "7"},
		read: due, want: "1 scheduled 40 EA on 2027-01-15,2 scheduled 10 EA on 2027-01-15,3 scheduled 7 EA on 2027-03-01",
		done: "The schedule line is entered.", shown: []string{"2027-03-01"}, list: agreement})

	renewals := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts?page_size=100") {
			if id := fmt.Sprint(c["id"]); id != s.agreement.String() && id != s.draft.String() {
				out = append(out, contractTerms(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/renew", page: agreement, form: "contract-renew",
		wrong: map[string]string{"valid_to": "2037-12-31", "target_value": "as before"}, field: "target_value",
		right: map[string]string{"target_value": "150000.00"},
		read:  renewals, want: "draft v1 150000.00 EUR 2036-01-01..2037-12-31 renews=" + s.agreement.String() + ": CHAIR-01 Office chairs 412.50 EA",
		done: "This draft renews the contract.", shown: []string{"150,000.00", "2037-12-31", "Renews"}, list: "/purchasing/contracts?status=draft",
		listed: []string{"2037-12-31"}})
	// The agreement names its renewal and offers no second one.
	if r := v.get(agreement); !strings.Contains(mainText(r), "Renewed by") || strings.Contains(mainText(r), "Renew the contract") {
		t.Errorf("the agreement once renewed: got %s, want its renewal named and no renewal offered", mainText(r))
	}
}

// TestRoundTripsOfAwardWithdrawals: a request awarded to a draft
// contract has its award withdrawn (refused first without its reason):
// the request is published again, the contract cancelled, and the award
// kept among those withdrawn with the reason.
func TestRoundTripsOfAwardWithdrawals(t *testing.T) {
	endToEnd(t)
	from, to := daysFromNow(1), daysFromNow(365)
	s := newRfqsWith(t, func(s *rfqs) {
		_, tag := s.f.Must(200, "GET", "/v1/rfqs/"+s.published, "", "")
		s.f.Must(200, "POST", "/v1/rfqs/"+s.published+":award", fmt.Sprintf(`{"quotation_id": %q, "award_to": "contract", "valid_from": %q, "valid_to": %q,
			"reason": "Delivers to Hamburg in two weeks"}`, s.dearer, from, to), tag)
	})
	v := visiting(t, s.stack)
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
	_, awarded := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
	contract, _ := awarded["contract_id"].(string) // the award made one
	held := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
		var reasons []string
		past, _ := body["withdrawn_awards"].([]any) // a request holds its withdrawn awards, none at first
		for _, w := range past {
			m, _ := w.(map[string]any) // a withdrawn award is an object
			reasons = append(reasons, fmt.Sprint(m["reason"]))
		}
		_, c := apiRead(t, s.stack, s.ten.Human, "/v1/contracts/"+contract)
		return fmt.Sprintf("%v contract=%v withdrawn=%s its contract %v", body["status"], body["contract_id"] != nil, strings.Join(reasons, ","), c["status"])
	}
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/withdraw-award", page: s.page(), form: "rfq-withdraw",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The supplier cannot deliver by the need date"},
		read: held, want: "published contract=false withdrawn=The supplier cannot deliver by the need date its contract cancelled",
		done: "The award is withdrawn.", shown: []string{"Awards withdrawn", "The supplier cannot deliver by the need date", "Delivers to Hamburg in two weeks"},
		list: "/purchasing/rfqs?status=published", listed: []string{number}})
}

// TestRoundTripsOfOrderItemsAndClearings: a released order's item set
// delivery completed by hand (a button: nothing a person can type
// wrong), read back from the order; and, the order closed with 4 EA
// received and none invoiced, its GR/IR clearing proposed (refused first
// for a posting date that is no date), read back as the API lists it,
// pending its approval, every amount the API's.
func TestRoundTripsOfOrderItemsAndClearings(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, fixture.GRIRAccounts, "tenancy.org.read", "partner.supplier.read", "procurement.order.create", "procurement.order.release",
		"procurement.order.read", "procurement.receipt.post", "procurement.receipt.read", "procurement.gr_ir.clear")
	f.Controller(t)
	order := func() string {
		o, tag := f.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR",
			"order_date": "2026-03-01", "items": [{"description": "Paper", "quantity": {"value": "10", "unit": "EA"},
			"unit_price": {"amount": "12.00", "currency": "EUR"}, "account_id": %q, "tax_code": "V1"}]}`, f.DE, f.Supplier, f.Account(t, "2000", "520000")), "")
		id := o["id"].(string)
		f.Must(200, "POST", "/v1/purchase-orders/"+id+":release", "", tag)
		f.Must(201, "POST", "/v1/goods-receipts", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-05", "posting_date": "2026-03-05",
			"items": [{"purchase_order_id": %q, "po_item_no": 1, "quantity": {"value": "4", "unit": "EA"}}]}`, f.DE, id), "")
		return id
	}
	released, closed := order(), order()
	_, tag := f.Must(200, "GET", "/v1/purchase-orders/"+closed, "", "")
	f.Must(200, "POST", "/v1/purchase-orders/"+closed+":close", "", tag)
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)

	item := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s, s.ten.Human, "/v1/purchase-orders/"+released)
		items, _ := body["items"].([]any) // the order has one item
		if len(items) != 1 {
			return fmt.Sprint("items=", len(items))
		}
		m, _ := items[0].(map[string]any) // an item is an object
		q, _ := m["open_quantity"].(map[string]any)
		return fmt.Sprintf("%v v%v by hand=%v completed=%v open=%v", body["status"], body["version"], m["delivery_completed_by_hand"], m["delivery_completed"], q["value"])
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/items/{item}/delivery-completed", page: ordersPath + "/" + released, form: "po-delivery-1",
		read: item, want: "released v3 by hand=true completed=true open=0", done: "The item is set delivery completed",
		shown: []string{"Completed by hand", "Take off"},
		list:  ordersPath, listed: []string{documentNumber(t, s, s.ten.Human, "/v1/purchase-orders/"+released)}})

	clearings := ordersPath + "/" + closed + "/gr-ir-clearings"
	linked := false
	walkNodes(v.get(ordersPath+"/"+closed).doc, func(n *html.Node) { linked = linked || attrValue(n, "href") == clearings })
	if !linked {
		t.Fatalf("the closed order's page: got no link to %s, want its clearings linked", clearings)
	}
	held := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s, s.ten.Human, "/v1/purchase-orders/"+closed+"/gr-ir-clearings") {
			total, _ := c["total"].(map[string]any) // a clearing has its total
			items, _ := c["items"].([]any)          // and the positions it clears
			out = append(out, fmt.Sprintf("%v on %v: %v, %d item(s), total %v %v", c["status"], c["posting_date"], c["reason"], len(items), total["amount"], total["currency"]))
		}
		return strings.Join(out, "; ")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/gr-ir-clearings", page: clearings, form: "po-clearing",
		wrong: map[string]string{"comment": "Delivered short; the supplier will not invoice", "posting_date": "next week"}, field: "posting_date",
		right: map[string]string{"posting_date": "2026-03-20"},
		read:  held, want: "pending on 2026-03-20: Delivered short; the supplier will not invoice, 1 item(s), total -48.00 EUR",
		done: "The clearing is proposed and waits for its approval.", shown: []string{"Delivered short; the supplier will not invoice", "(48.00)", "590000"},
		list: clearings})
}

// TestRoundTripsOfTheCatalog: a new catalog item (refused first for a
// price that is no amount), a new price of it from a day on (refused
// first for a day that is no date), the mapping of the company's keys
// onto materials (a button, answered with the API's report), and the
// item's retirement (a button), each read back through the API.
func TestRoundTripsOfTheCatalog(t *testing.T) {
	endToEnd(t)
	f := fixture.New(t, "tenancy.org.read", "partner.supplier.read", "procurement.catalog.read", "procurement.catalog.manage")
	lamp, _ := f.Must(201, "POST", "/v1/catalog-items", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "item_key": "LAMP-03", "description": "Desk lamp",
		"unit": "EA", "unit_price": {"amount": "45.00", "currency": "EUR"}}`, f.DE, f.Supplier), "")
	bp, _ := f.Must(200, "GET", "/v1/business-partners/"+f.Supplier.String(), "", "")
	supplier, _ := bp["number"].(string) // a partner has its number
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	held := func(status string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, it := range apiItems(t, s, s.ten.Human, "/v1/catalog-items?legal_entity_id="+f.DE.String()+"&status="+status) {
				price, _ := it["unit_price"].(map[string]any) // an item has its price
				prices, _ := it["prices"].([]any)             // and its prices over time
				last, _ := prices[len(prices)-1].(map[string]any)
				lastPrice, _ := last["unit_price"].(map[string]any)
				out = append(out, fmt.Sprintf("%v %v %v %v/%v %v, %d price(s), the last %v from %v, material=%v", it["item_key"], it["description"], it["status"],
					price["amount"], it["price_unit"], it["unit"], len(prices), lastPrice["amount"], last["valid_from"], it["material_id"] != nil))
			}
			return strings.Join(out, "; ")
		}
	}
	list := "/purchasing/catalog?legal_entity_id=" + f.DE.String()
	roundTrip(t, v, trip{route: "POST /purchasing/catalog/new", page: "/purchasing/catalog/new?legal_entity_id=" + f.DE.String(), form: "catalog-form",
		wrong: map[string]string{"supplier": supplier, "item_key": "CHAIR-01", "item_description": "Office chair", "item_unit": "EA", "item_price": "cheap",
			"currency": "EUR"},
		field: "item_price", right: map[string]string{"item_price": "129.00"}, read: held("active"),
		want: "CHAIR-01 Office chair active 129.00/1 EA, 1 price(s), the last 129.00 from <nil>, material=false; " +
			"LAMP-03 Desk lamp active 45.00/1 EA, 1 price(s), the last 45.00 from <nil>, material=false",
		done: "The item is in the catalog.", shown: []string{"CHAIR-01", "Office chair", "129.00"}, list: list})

	item := "/purchasing/catalog/" + lamp["id"].(string)
	from := daysFromNow(30)
	roundTrip(t, v, trip{route: "POST /purchasing/catalog/{id}/prices", page: item, form: "catalog-price",
		wrong: map[string]string{"valid_from": "next month", "item_price": "49.50"}, field: "valid_from", right: map[string]string{"valid_from": from},
		read: held("active"),
		want: "CHAIR-01 Office chair active 129.00/1 EA, 1 price(s), the last 129.00 from <nil>, material=false; " +
			"LAMP-03 Desk lamp active 45.00/1 EA, 2 price(s), the last 49.50 from " + from + ", material=false",
		done: "The new price is saved.", shown: []string{"49.50", from}, list: list, listed: []string{"LAMP-03", "45.00"}})

	roundTrip(t, v, trip{route: "POST /purchasing/catalog/map-materials", page: list, form: "catalog-map", answered: true, read: held("active"),
		want: "CHAIR-01 Office chair active 129.00/1 EA, 1 price(s), the last 129.00 from <nil>, material=false; " +
			"LAMP-03 Desk lamp active 45.00/1 EA, 2 price(s), the last 49.50 from " + from + ", material=false",
		done: "The mapping ran.", shown: []string{"CHAIR-01", "LAMP-03", "No such material"}, list: list, listed: []string{"Free text"}})

	roundTrip(t, v, trip{route: "POST /purchasing/catalog/{id}/retire", page: item, form: "catalog-retire", read: held("retired"),
		want: "LAMP-03 Desk lamp retired 45.00/1 EA, 2 price(s), the last 49.50 from " + from + ", material=false",
		done: "The item is retired.", shown: []string{"Retired"}, list: list + "&status=retired", listed: []string{"LAMP-03"}})
}

// TestRoundTripsOfStockTransportOrders: a new stock transport order
// between two plants of company 2000 (refused first for a quantity that
// is no number), its goods issue and its goods receipt (buttons: the
// material is managed in neither batches nor serial numbers), and a
// second order cancelled (a button), each read back through the API.
func TestRoundTripsOfStockTransportOrders(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, fixture.Inventory, append([]string{"tenancy.org.read", "inventory.stock.read", "procurement.stock_transport.read",
		"procurement.stock_transport.write", "procurement.stock_transport.post"}, fixture.InventoryPermissions...)...)
	p1, s1 := f.Plant(t, f.DE, "P1")
	p2, s2 := f.Plant(t, f.DE, "P2")
	m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Bracket", "base_unit": "EA", "material_type": "trading_good",
		"material_group": "B", "confirm_duplicate": true, "plants": [{"plant_id": %q, "storage_location_ids": [%q]}, {"plant_id": %q, "storage_location_ids": [%q]}]}`,
		f.DE, p1, s1, p2, s2), "")
	f.Approve(t, m["pending_change_id"].(string))
	material, number := m["id"].(string), m["number"].(string)
	for _, plant := range []fmt.Stringer{p1, p2} {
		f.Must(201, "POST", "/v1/material-valuations", fmt.Sprintf(`{"material_id": %q, "plant_id": %q, "valuation_class": "3000", "price_control": "moving_average",
			"price": {"amount": "5.00", "currency": "EUR"}}`, material, plant), "")
	}
	f.Must(201, "POST", "/v1/material-documents", fmt.Sprintf(`{"movement_type": "561", "items": [{"material_id": %q, "plant_id": %q, "storage_location_id": %q,
		"quantity": {"value": "50", "unit": "EA"}}]}`, material, p1, s1), "")
	spare, _ := f.Must(201, "POST", "/v1/stock-transport-orders", fmt.Sprintf(`{"supplying_plant_id": %q, "receiving_plant_id": %q, "items": [{"material_id": %q,
		"quantity": {"value": "1", "unit": "EA"}, "supplying_storage_location_id": %q, "receiving_storage_location_id": %q}]}`, p1, p2, material, s1, s2), "")
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	held := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, o := range apiItems(t, s, s.ten.Human, "/v1/stock-transport-orders") {
			items, _ := o["items"].([]any) // an order has its items
			it, _ := items[0].(map[string]any)
			q, _ := it["quantity"].(map[string]any)
			transit, _ := it["in_transit_quantity"].(map[string]any)
			out = append(out, fmt.Sprintf("%v %v>%v %v %v %v, %v in transit, issue=%v receipt=%v", o["status"], o["supplying_plant_code"], o["receiving_plant_code"],
				it["material_number"], q["value"], q["unit"], transit["value"], o["issue_document_number"] != nil, o["receipt_document_number"] != nil))
		}
		sort.Strings(out)
		return strings.Join(out, "; ")
	}
	const list = "/purchasing/stock-transport-orders"
	first := "open P1>P2 " + number + " 1 EA, 0 in transit, issue=false receipt=false; "
	roundTrip(t, v, trip{route: "POST /purchasing/stock-transport-orders/new", page: list + "/new", form: "stockorder-form",
		wrong: map[string]string{"supplying_plant": "P1", "receiving_plant": "P2", "item_material#1": number, "item_quantity#1": "a few",
			"item_from_location#1": "P1S", "item_to_location#1": "P2S"},
		field: "item_quantity", right: map[string]string{"item_quantity#1": "12"}, read: held,
		want: first + "open P1>P2 " + number + " 12 EA, 0 in transit, issue=false receipt=false",
		done: "The order is created.", shown: []string{number, "Bracket", "P1S", "P2S"}, list: list + "?status=open", listed: []string{"P1", "P2"}})

	var order string
	for _, o := range apiItems(t, s, s.ten.Human, "/v1/stock-transport-orders") {
		if o["id"] != spare["id"] {
			order = fmt.Sprint(o["id"])
		}
	}
	roundTrip(t, v, trip{route: "POST /purchasing/stock-transport-orders/{id}/goods-issue", page: list + "/" + order, form: "stockorder-goods-issue",
		read: held, want: "in_transit P1>P2 " + number + " 12 EA, 12 in transit, issue=true receipt=false; " + strings.TrimSuffix(first, "; "),
		done: "The goods issue is posted: the stock is in transit.", shown: []string{"In transit", "Post the goods receipt"},
		list: list + "?status=in_transit", listed: []string{"P1", "P2"}})
	roundTrip(t, v, trip{route: "POST /purchasing/stock-transport-orders/{id}/goods-receipt", page: list + "/" + order, form: "stockorder-goods-receipt",
		read: held, want: first + "received P1>P2 " + number + " 12 EA, 0 in transit, issue=true receipt=true",
		done: "The goods receipt is posted: the order is received.", shown: []string{"Received"}, list: list + "?status=received", listed: []string{"P1", "P2"}})
	roundTrip(t, v, trip{route: "POST /purchasing/stock-transport-orders/{id}/cancel", page: list + "/" + fmt.Sprint(spare["id"]), form: "stockorder-cancel",
		read: held, want: "cancelled P1>P2 " + number + " 1 EA, 0 in transit, issue=false receipt=false; received P1>P2 " + number +
			" 12 EA, 0 in transit, issue=true receipt=true",
		done: "The order is cancelled.", shown: []string{"Cancelled"}, list: list + "?status=cancelled", listed: []string{"P1", "P2"}})
}

// TestRoundTripsOfAnIntercompanyGoodsIssue: company 2000's released order
// supplied by a plant of company 1000, its goods issue posted from the
// order's page of it (refused first for a storage location the supplying
// plant does not have) and read back through the API.
func TestRoundTripsOfAnIntercompanyGoodsIssue(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		fixture.Inventory(c)
		fixture.GRIRAccounts(c)
		us := c.Company("1000")
		us.ChartOfAccounts = append(us.ChartOfAccounts, config.Account{Number: "585000", Name: "Cost of goods sold", Type: config.Expense})
		for i := range us.AccountDetermination.Inventory {
			us.AccountDetermination.Inventory[i].CostOfGoodsSold = "585000"
		}
	}, append([]string{"tenancy.org.read", "inventory.stock.read", "procurement.stock_transport.post", "procurement.order.read", "procurement.order.create",
		"procurement.order.release", "partner.supplier.read", "lookup.code.read"}, fixture.InventoryPermissions...)...)
	p1, s1 := f.Plant(t, f.DE, "P1")
	p3, s3 := f.Plant(t, f.US, "P3")
	m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Widget", "base_unit": "EA", "material_type": "trading_good",
		"material_group": "B", "confirm_duplicate": true, "plants": [{"plant_id": %q, "storage_location_ids": [%q]}, {"plant_id": %q, "storage_location_ids": [%q]}]}`,
		f.DE, p1, s1, p3, s3), "")
	f.Approve(t, m["pending_change_id"].(string))
	material := m["id"].(string)
	for plant, price := range map[fmt.Stringer]string{p1: `{"amount": "2.00", "currency": "EUR"}`, p3: `{"amount": "1.50", "currency": "USD"}`} {
		f.Must(201, "POST", "/v1/material-valuations", fmt.Sprintf(`{"material_id": %q, "plant_id": %q, "valuation_class": "3000",
			"price_control": "moving_average", "price": %s}`, material, plant, price), "")
	}
	// Company 1000's postings are converted into the group currency, EUR.
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-01-01', 0.8, 'ECB', $2)`, f.Tenant.ID, f.Tenant.Human.ID)
	f.Must(201, "POST", "/v1/material-documents", fmt.Sprintf(`{"movement_type": "561", "items": [{"material_id": %q, "plant_id": %q, "storage_location_id": %q,
		"quantity": {"value": "20", "unit": "EA"}}]}`, material, p3, s3), "")
	sister := f.NewSupplier(t, "IC-1000")
	pgtest.Exec(t, `UPDATE partner.business_partner SET group_company_id = $2, version = version + 1 WHERE id = $1`, sister, f.US)
	o, tag := f.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR", "order_date": "2026-11-02",
		"supplying_plant_id": %q, "items": [{"material_id": %q, "description": "Widget", "quantity": {"value": "10", "unit": "EA"},
		"unit_price": {"amount": "3.00", "currency": "EUR"}, "account_id": %q, "plant_id": %q, "storage_location_id": %q}]}`,
		f.DE, sister, p3, material, f.Account(t, "2000", "520000"), p1, s1), "")
	order := o["id"].(string)
	f.Must(200, "POST", "/v1/purchase-orders/"+order+":release", "", tag)
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	issued := func(t *testing.T) string {
		t.Helper()
		code, got := apiRead(t, s, s.ten.Human, "/v1/purchase-orders/"+order)
		if code != 200 {
			t.Fatalf("the order: got %d %v", code, got)
		}
		return fmt.Sprintf("%v issued=%v", got["status"], got["issue_document_number"] != nil)
	}
	if got := issued(t); got != "released issued=false" {
		t.Fatalf("before the issue: got %q, want the order released and not issued", got)
	}
	page := "/purchasing/orders/" + order + "/intercompany-goods-issue"
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/intercompany-goods-issue", page: page, form: "po-issue",
		// The storage location is a list now and offers no wrong one: the
		// batch, searched, is one the list does not hold.
		wrong: map[string]string{"issue_location": "P3S", "batch_number": "NOPE"}, field: "batch_number",
		right: map[string]string{"issue_location": "P3S", "batch_number": ""},
		read:  issued, want: "released issued=true", done: "The goods issue is posted: the stock is in transit to the receiving company.",
		shown: []string{"P3", "Widget"}, list: "/purchasing/orders", listed: []string{fmt.Sprint(o["document_number"])}})
}

// TestRoundTripsOfTheEmployeesOwnExpenses: the person signed in named an
// employee of company 2000 (refused first for a supplier that is none),
// their own expense report submitted (refused first for an amount that
// is none) and the assignment removed (a button), each read back through
// the API.
func TestRoundTripsOfTheEmployeesOwnExpenses(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, expenseTypes, append([]string{"tenancy.org.read", "payables.expense.read", "payables.expense.write",
		"payables.expense.post", "payables.expense.submit", "payables.expense.employee.assign", "partner.supplier.read"}, fixture.InvoicePermissions...)...)
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	named := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, e := range apiItems(t, s, f.Tenant.Human, "/v1/expense-employees") {
			out = append(out, fmt.Sprintf("%v %v mine=%v", e["status"], e["employee_number"], e["principal_id"] == f.Approver.ID.String()))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /expense-employees/new", page: "/expense-employees/new", form: "expense-employee",
		wrong: map[string]string{"legal_entity_id": f.DE.String(), "person": f.Approver.ID.String(), "employee": "NOPE"},
		field: "employee", right: map[string]string{"employee": "BP90000001"},
		read: named, want: "active BP90000001 mine=true", done: "The person is named the employee", shown: []string{"BP90000001"},
		list: "/expense-employees?status=active", listed: []string{"BP90000001"}})
	submitted := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s, f.Tenant.Human, "/v1/expense-reports?page_size=100") {
			out = append(out, fmt.Sprintf("%v %v %v by the employee=%v", r["description"], r["status"], r["gross_amount"], r["submitted_by_employee"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /my-expense-reports/new", page: "/my-expense-reports/new", form: "expense",
		wrong: map[string]string{"legal_entity_id": f.DE.String(), "currency": "EUR", "description": "Train to Bonn", "exp_date": "2026-03-10",
			"exp_type": "TRAVEL", "exp_amount": "lots"},
		field: "exp_amount", right: map[string]string{"exp_amount": "450.00"},
		read: submitted, want: "Train to Bonn submitted map[amount:450.00 currency:EUR] by the employee=true",
		done: "The expense report is submitted and waits for its approval.", shown: []string{"Train to Bonn", "450.00"},
		list: "/my-expense-reports?status=submitted", listed: []string{"450.00"}})
	var assignment string
	for _, e := range apiItems(t, s, f.Tenant.Human, "/v1/expense-employees") {
		assignment = fmt.Sprint(e["id"])
	}
	roundTrip(t, v, trip{route: "POST /expense-employees/{id}/remove", page: "/expense-employees", form: "expense-employee-" + assignment,
		read: named, want: "removed BP90000001 mine=true", done: "The assignment is removed.", shown: []string{"Removed"},
		list: "/expense-employees?status=removed", listed: []string{"BP90000001"}})
}
