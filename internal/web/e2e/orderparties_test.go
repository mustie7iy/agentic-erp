package e2e

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// orderParties is the stack of a tenant whose customer Northwind Traders
// (BP70000001) has sales data in company 2000 that name Northwind
// Holdings (BP70000002) as its payer; Eastwind (BP70000003) is a customer
// there that is no party of Northwind's (V251, lane scrdun).
type orderParties struct {
	stack
	f fixture.Env
}

func newOrderParties(t *testing.T) orderParties {
	t.Helper()
	receivables := func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
	}
	f := fixture.NewWith(t, nil, receivables, "tenancy.org.read", "partner.supplier.read", "sales.order.read", "sales.order.write", "sales.price.read",
		"sales.price.write", "materials.material.read", "ledger.account.read", "sales.customer_sales_data.read", "sales.customer_sales_data.write")
	ids := map[string]string{}
	for number, name := range map[string]string{"BP70000001": "Northwind Traders", "BP70000002": "Northwind Holdings", "BP70000003": "Eastwind"} {
		id := f.Customer(t, number, name)
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
				created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, id, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
		ids[number] = id.String()
	}
	f.Must(201, "POST", "/v1/sales-prices", fmt.Sprintf(`{"legal_entity_id": %q, "item_key": "SERVICE", "unit": "EA",
		"unit_price": {"amount": "90.00", "currency": "EUR"}, "valid_from": "2026-01-01"}`, f.DE), "")
	f.Must(201, "POST", "/v1/customer-sales-data", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
		"partner_functions": [{"function": "payer", "partner_id": %q}]}`, f.DE, ids["BP70000001"], ids["BP70000002"]), "")
	return orderParties{f: f, stack: stackFor(t, f.Tenant, f.Approver)}
}

// partiesHeld are the orders the API holds, each as its customer, its
// bill-to party and its payer by number.
func (s orderParties) partiesHeld(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, o := range apiItems(t, s.stack, s.ten.Human, "/v1/sales-orders?page_size=100") {
		billTo, _ := o["bill_to"].(map[string]any) // an order names both parties
		payer, _ := o["payer"].(map[string]any)
		out = append(out, fmt.Sprintf("%v billed to %v paid by %v", o["customer_number"], billTo["partner_number"], payer["partner_number"]))
	}
	return out
}

// TestOrderPartiesThroughTheForm: a new order's payer typed as a customer
// that is no party of the order's customer is refused by the API at the
// payer's field, with what was typed kept and no order made; with both
// parties left empty the order takes the API's own (the customer as its
// bill-to party, the sales data's payer), which its page and its change
// name; and a payer typed is the order's.
func TestOrderPartiesThroughTheForm(t *testing.T) {
	endToEnd(t)
	s := newOrderParties(t)
	v := visiting(t, s.stack)
	typed := map[string]string{"customer": "BP70000001", "item_key": "SERVICE", "item_description": "Workshop day", "item_quantity": "3",
		"item_unit": "EA", "item_account": "400000", "payer": "BP70000003"}
	fill := func(f *form, values map[string]string) *form {
		for name, value := range values {
			f.set(t, name, value)
		}
		return f
	}
	open := func() *form {
		return formOf(t, v.get(newSalesOrder+"?legal_entity_id="+s.f.DE.String()), "orderentry")
	}
	r := fill(open(), typed).submit(v, nil)
	if r.status != http.StatusUnprocessableEntity {
		t.Fatalf("a payer that is no party of the customer: got %d, want 422 and the form again (%s)", r.status, mainText(r))
	}
	again := formOf(t, r, "orderentry")
	if msg := fieldMessage(again, "payer"); msg == "" {
		t.Errorf("a payer that is no party of the customer: got no message at the payer's field (%s)", mainText(r))
	}
	for name, value := range typed {
		if !again.holds(t, name, value) {
			t.Errorf("the form refused: field %s does not show %q as typed", name, value)
		}
	}
	if held := s.partiesHeld(t); len(held) != 0 {
		t.Fatalf("the form refused: the API holds %v, want no order", held)
	}

	r = fill(again, map[string]string{"payer": ""}).submit(v, nil)
	if r.status != http.StatusSeeOther {
		t.Fatalf("the order with its parties left to the API: got %d, want it saved (%s)", r.status, mainText(r))
	}
	if held := s.partiesHeld(t); len(held) != 1 || held[0] != "BP70000001 billed to BP70000001 paid by BP70000002" {
		t.Fatalf("the parties left empty: the API holds %v, want the customer billed and its sales data's payer", held)
	}
	order := apiItems(t, s.stack, s.ten.Human, "/v1/sales-orders?page_size=100")[0]["id"]
	shows(t, v.get(fmt.Sprintf("/sales-orders/%v", order)), "Bill-to party", "BP70000001 Northwind Traders", "Payer", "BP70000002 Northwind Holdings")
	shows(t, v.get(fmt.Sprintf("/sales-orders/%v/edit", order)), "Bill-to party", "Payer", "BP70000002 Northwind Holdings")

	typed["payer"], typed["bill_to"] = "BP70000002", "BP70000001"
	if r = fill(open(), typed).submit(v, nil); r.status != http.StatusSeeOther {
		t.Fatalf("the order with its parties typed: got %d, want it saved (%s)", r.status, mainText(r))
	}
	held := s.partiesHeld(t)
	if len(held) != 2 || held[0] != held[1] {
		t.Errorf("the parties typed: the API holds %v, want two orders of the same parties", held)
	}
}
