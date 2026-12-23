package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// partiesOf is an order's parties as "ship_to, bill_to, payer", each by
// number and name.
func partiesOf(t *testing.T, o map[string]any) string {
	t.Helper()
	var out []string
	for _, f := range []string{"ship_to", "bill_to", "payer"} {
		p, ok := o[f].(map[string]any)
		if !ok {
			t.Fatalf("%s: got %v, want a party", f, o[f])
		}
		out = append(out, fmt.Sprintf("%v %v", p["partner_number"], p["partner_name"]))
	}
	return strings.Join(out, ", ")
}

// TestOrderParties (V251): an order takes its ship-to, bill-to and payer
// parties from the customer's sales data in the company, each function's
// default, the customer itself where they name none or the customer has
// no sales data; a request names another of the sales data's parties, on
// an order created directly or from a quotation; the parties are kept as
// created, published by id and audited.
func TestOrderParties(t *testing.T) {
	e := setupGroups(t)
	halifax := e.partner(t, "BP70000011", "Northwind Halifax", "active", "customer")
	moncton := e.partner(t, "BP70000012", "Northwind Moncton", "active", "customer")
	holdings := e.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")
	e.companyData(t, holdings, e.DE, "NT30")
	own := "BP70000001 Northwind Traders"
	t.Run("without sales data, the customer itself", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
		if p := partiesOf(t, got); p != own+", "+own+", "+own {
			t.Errorf("parties: got %s, want the customer three times", p)
		}
	})
	e.Must(201, "POST", "/v1/customer-sales-data", e.withFunctions(e.customer, party("ship_to", halifax, true), party("ship_to", moncton, false),
		party("bill_to", holdings, false), party("payer", holdings, false)), "")
	t.Run("the defaults", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
		if p, want := partiesOf(t, got), "BP70000011 Northwind Halifax, BP70000013 Northwind Holdings, BP70000013 Northwind Holdings"; p != want {
			t.Errorf("parties: got %s, want %s", p, want)
		}
		id := got["id"].(string)
		read, _ := e.In(t).Must(200, "GET", "/v1/sales-orders/"+id, "", "")
		if p := partiesOf(t, read); p != partiesOf(t, got) {
			t.Errorf("read back: got %s, want %s", p, partiesOf(t, got))
		}
		ev := e.events(t, "sales_order_changed", "sales_order_id", id)
		if len(ev) != 1 {
			t.Fatalf("its events: got %d, want 1", len(ev))
		}
		fields(t, ev[0], map[string]any{"ship_to_id": halifax.String(), "bill_to_id": holdings.String(), "payer_id": holdings.String()})
		if d := e.auditDetail(t, "sales.sales_order.create", id, "ship_to_id"); d != `"`+halifax.String()+`"` {
			t.Errorf("audit record's ship-to party: got %s, want %s", d, halifax)
		}
	})
	t.Run("another ship-to party named", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, fmt.Sprintf(`, "ship_to_id": %q`, moncton), e.item(line{})), "")
		if p := partiesOf(t, got); !strings.HasPrefix(p, "BP70000012 Northwind Moncton, ") {
			t.Errorf("parties: got %s, want Moncton the ship-to party", p)
		}
	})
	t.Run("from a quotation", func(t *testing.T) {
		q := e.accepted(t, e.customer, e.item(line{}))
		got, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", fmt.Sprintf(`{"quotation_id": %q, "ship_to_id": %q}`, q, moncton), "")
		if p := partiesOf(t, got); !strings.HasPrefix(p, "BP70000012 Northwind Moncton, ") {
			t.Errorf("parties: got %s, want Moncton the ship-to party", p)
		}
	})
	t.Run("kept as created", func(t *testing.T) {
		got, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
		page, _ := e.In(t).Must(200, "GET", "/v1/customer-sales-data?customer_id="+e.customer.String(), "", "")
		data := items(t, page)[0]
		e.In(t).Must(200, "PATCH", "/v1/customer-sales-data/"+data["id"].(string), `{"partner_functions": []}`, fmt.Sprintf(`"%v"`, data["version"]))
		read, _ := e.In(t).Must(200, "GET", "/v1/sales-orders/"+got["id"].(string), "", "")
		if p := partiesOf(t, read); p != partiesOf(t, got) {
			t.Errorf("after the sales data changed: got %s, want %s, as created", p, partiesOf(t, got))
		}
	})
}

// TestOrderPartyRefusals (V251): a party the customer's sales data do
// not name for the function, the customer itself among them when they
// name others, is refused naming the request's field; so is a party that
// can no longer play its function, checked when the order is created.
func TestOrderPartyRefusals(t *testing.T) {
	e := setupGroups(t)
	halifax := e.partner(t, "BP70000011", "Northwind Halifax", "active", "customer")
	holdings := e.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")
	stranger := e.partner(t, "BP70000014", "Somebody Else", "active", "customer")
	e.companyData(t, holdings, e.DE, "NT30")
	e.Must(201, "POST", "/v1/customer-sales-data", e.withFunctions(e.customer, party("ship_to", halifax, true), party("payer", holdings, false)), "")
	for name, c := range map[string]struct{ extra, field string }{
		"the customer as ship-to party, the sales data naming one": {fmt.Sprintf(`, "ship_to_id": %q`, e.customer), "ship_to_id"},
		"a party the sales data do not name":                       {fmt.Sprintf(`, "bill_to_id": %q`, stranger), "bill_to_id"},
		"the ship-to party as payer":                               {fmt.Sprintf(`, "payer_id": %q`, halifax), "payer_id"},
	} {
		t.Run(name, func(t *testing.T) {
			p := e.In(t).Problem(422, "request.validation_failed", "POST", "/v1/sales-orders", e.direct(e.customer, c.extra, e.item(line{})), "")
			fieldCode(t, p, c.field, "not_a_party")
		})
	}
	t.Run("a ship-to party no longer active", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'inactive', version = version + 1 WHERE id = $1`, halifax)
		p := e.In(t).Problem(422, "sales.customer_not_usable", "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
		fieldCode(t, p, "ship_to_id", "")
		if d, _ := p["detail"].(string); !strings.HasPrefix(d, "The default ship_to party BP70000011 cannot be named") {
			t.Errorf("detail: got %q, want it to name the default ship_to party BP70000011", d)
		}
	})
}

// fieldCode checks that the problem names the field, with the code when
// it is not empty.
func fieldCode(t *testing.T, p map[string]any, field, code string) {
	t.Helper()
	errs, _ := p["errors"].([]any)
	if len(errs) != 1 {
		t.Fatalf("field errors: got %v, want one", p["errors"])
	}
	f := errs[0].(map[string]any)
	if f["field"] != field {
		t.Errorf("field: got %v, want %s", f["field"], field)
	}
	if code != "" && f["code"] != code {
		t.Errorf("code: got %v, want %s", f["code"], code)
	}
}
