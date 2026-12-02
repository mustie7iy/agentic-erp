package controlling_test

import (
	"testing"
)

// Batch 106F's cross-lane check of a budget transferred between internal
// orders (T60r) against internal order types (T60q, batch 105F).

// TestTypedOrdersTransferABudget (batch 106F: T60r × T60q): an order of
// the externally numbered type CAPX sends 30.00 EUR of its budget to an
// order of the internally numbered type FAIR and receives 10.00 EUR back
// from it, as untyped orders do: each read through orderInCompany with
// its type, each side named by its code, and both budgets' figures show
// the transfers.
func TestTypedOrdersTransferABudget(t *testing.T) {
	p := typed(t)
	capx, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("CAPX", "CX7"), "")
	fair, _ := p.Must(201, "POST", "/v1/internal-orders", p.typedBody("FAIR", ""), "")
	sender, receiver := capx["id"].(string), fair["id"].(string)
	p.Must(200, "PATCH", "/v1/internal-orders/"+sender+"/budget", budgetBody("100.00", "EUR"), `"0"`)
	p.Must(200, "PATCH", "/v1/internal-orders/"+receiver+"/budget", budgetBody("50.00", "EUR"), `"0"`)
	out, _ := p.Must(201, "POST", "/v1/internal-orders/"+sender+"/budget-transfers", transferBody(receiver, "30.00", "EUR", 0, ""), `"1"`)
	want(t, "the sending side", transferLine(out["sending"].(map[string]any)), "v2 transfer_out 100.00 -> 70.00 (-30.00) -  IO100000")
	want(t, "the receiving side", transferLine(out["receiving"].(map[string]any)), "v2 transfer_in 50.00 -> 80.00 (30.00) -  CX7")
	p.Must(201, "POST", "/v1/internal-orders/"+receiver+"/budget-transfers", transferBody(sender, "10.00", "EUR", 0, ""), `"2"`)
	for id, line := range map[string]string{sender: "100.00 + 0.00 - 0.00 + 10.00 - 30.00 = 80.00", receiver: "50.00 + 0.00 - 0.00 + 30.00 - 10.00 = 70.00"} {
		b, _ := p.Must(200, "GET", "/v1/internal-orders/"+id+"/budget", "", "")
		want(t, "the budget of "+id, transferFiguresLine(t, b)[0], line)
	}
}
