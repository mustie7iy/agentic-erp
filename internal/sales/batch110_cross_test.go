package sales_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// changeRecord is one item entry of an order's change or a quotation's
// revision as "no kind quantity before>after net before>after".
func changeRecord(t *testing.T, ch map[string]any) string {
	t.Helper()
	return fmt.Sprintf("%v %v %s>%s %s>%s", ch["item_no"], ch["change"], quantity(t, ch, "quantity_before"), quantity(t, ch, "quantity_after"),
		amount(t, ch, "net_amount_before"), amount(t, ch, "net_amount_after"))
}

// recordKeys are an entry's field names, sorted.
func recordKeys(ch map[string]any) string {
	return strings.Join(slices.Sorted(maps.Keys(ch)), " ")
}

// TestWithdrawnRejectionOnARevisedQuotationsOrder (batch 110S: T78g ×
// T78a2): a quotation revised (its item 1 removed, item 2 raised to 4 KG,
// an item of 10 EA added as 3) is accepted and ordered: the order's items
// are numbered from 1 (4 KG at 20.00, 10 EA at 100.00). Item 2 has 4 EA
// delivered and its rest rejected, then the rejection withdrawn: the item
// has its 10 EA at 100.00 again, taken from the rejecting change's entry,
// and the order its 120.00. The changes name item 2, the order's own
// number, rejected 10>4 and rejection_withdrawn 4>10, in one shape (the
// rejection's entry adds its reason) with each other and with the
// quotation revision's entries, which the same record helper
// (changedRecord, items.go) builds.
func TestWithdrawnRejectionOnARevisedQuotationsOrder(t *testing.T) {
	e := setupRejecting(t)
	created, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.item(line{quantity: "3"}),
		e.item(line{quantity: "2", unit: "KG", price: "5.00"})), "")
	q := created["id"].(string)
	e.Must(200, "POST", revising(q), `{"items": [{"item_no": 2, "quantity": {"value": "4", "unit": "KG"}}], "removed_items": [1], "new_items": [`+
		e.item(line{quantity: "10"})+`]}`, `"1"`)
	page, _ := e.Must(200, "GET", revisions(q), "", "")
	revision := items(t, items(t, page)[0])
	e.Must(200, "POST", "/v1/quotations/"+q+":accept", "", `"2"`)
	order, _ := e.Must(201, "POST", "/v1/sales-orders", fromQuotation(q), "")
	id := order["id"].(string)
	if s := standing(t, order); s != "1 4 KG = 20.00 EUR; 2 10 EA = 100.00 EUR" {
		t.Fatalf("the order's items: got %s, want the revised quotation's numbered from 1", s)
	}
	e.Must(200, "POST", "/v1/sales-orders/"+id+":confirm", "", `"1"`)
	e.Must(201, "POST", deliveries(id), delivered(order["order_date"].(string), "2 4 EA"), "")
	rejected, _ := e.Must(200, "POST", changing(id), rejecting("", "2 PRICE"), e.version(t, id))
	if n := amount(t, rejected, "net_amount"); n != "60.00 EUR" {
		t.Errorf("net value with the rest rejected: got %s, want 60.00 EUR", n)
	}
	got, _ := e.Must(200, "POST", withdrawing(id), withdrawal(2, "The customer takes the rest"), e.version(t, id))
	if s := standing(t, got); s != "1 4 KG = 20.00 EUR; 2 10 EA = 100.00 EUR" {
		t.Errorf("the items after the withdrawal: got %s, want item 2 at 10 EA and 100.00 EUR again", s)
	}
	if n := amount(t, got, "net_amount"); n != "120.00 EUR" {
		t.Errorf("net value after the withdrawal: got %s, want 120.00 EUR", n)
	}
	changes, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	kept := items(t, changes)
	if len(kept) != 2 {
		t.Fatalf("the order's changes: got %d, want 2", len(kept))
	}
	rejection, withdrawn := items(t, kept[0]), items(t, kept[1])
	if len(rejection) != 1 || len(withdrawn) != 1 {
		t.Fatalf("the changes' entries: got %d and %d, want 1 each", len(rejection), len(withdrawn))
	}
	for _, c := range []struct {
		name  string
		entry map[string]any
		want  string
	}{
		{"rejected", rejection[0], "2 rejected 10 EA>4 EA 100.00 EUR>40.00 EUR"},
		{"withdrawn", withdrawn[0], "2 rejection_withdrawn 4 EA>10 EA 40.00 EUR>100.00 EUR"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if s := changeRecord(t, c.entry); s != c.want {
				t.Errorf("the entry: got %s, want %s", s, c.want)
			}
		})
	}
	reasonless := maps.Clone(rejection[0])
	delete(reasonless, "rejection_reason")
	delete(reasonless, "rejection_reason_code")
	if a, b := recordKeys(reasonless), recordKeys(withdrawn[0]); a != b {
		t.Errorf("the withdrawal's entry: got fields %s, want the rejection's without its reason, %s", b, a)
	}
	for _, r := range revision {
		t.Run(fmt.Sprint("revision item ", r["item_no"]), func(t *testing.T) {
			for _, k := range []string{"item_no", "change", "quantity_before", "quantity_after", "net_amount_before", "net_amount_after",
				"unit_price_before", "unit_price_after"} {
				if _, ok := withdrawn[0][k]; !ok {
					t.Errorf("the withdrawal's entry: got no %s, want it as the revision's entry has it", k)
				}
				if _, ok := r[k]; !ok {
					t.Errorf("the revision's entry: got no %s, want it as the order change's entry has it", k)
				}
			}
		})
	}
}
