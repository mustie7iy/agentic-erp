package e2e

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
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
