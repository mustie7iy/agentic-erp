package e2e

import (
	"context"
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The repeating fields (lookup roll-out, lane lrep; ADR-0087) in a
// browser against the real API: a field that held several codes is a
// line a code, each picked from the lookup's list, with a button for
// more lines. A stock transport order's serial numbers at its goods
// issue and its goods receipt, and an allocation cycle's basis accounts.

// serialOrder is company 2000 with plants P1 and P2 and a material
// managed in serial numbers, the serials in stock at P1, and an open
// stock transport order of them all to P2, for a person who posts stock
// transports and reads the lists through the lookup, without a read of
// the stock or its serial numbers. It returns the order's page and the
// material's number.
func serialOrder(t *testing.T, serials ...string) (f fixture.Env, page, number string) {
	t.Helper()
	f = fixture.NewWith(t, nil, fixture.Inventory, append(append([]string{"tenancy.org.read", "procurement.stock_transport.read",
		"procurement.stock_transport.write", "procurement.stock_transport.post"}, lookupPermissions...), fixture.InventoryPermissions...)...)
	p1, s1 := f.Plant(t, f.DE, "P1")
	p2, s2 := f.Plant(t, f.DE, "P2")
	m, _ := f.Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Gauge", "base_unit": "EA", "material_type": "trading_good",
		"material_group": "G", "confirm_duplicate": true, "serial_managed": true,
		"plants": [{"plant_id": %q, "storage_location_ids": [%q]}, {"plant_id": %q, "storage_location_ids": [%q]}]}`, f.DE, p1, s1, p2, s2), "")
	f.Approve(t, m["pending_change_id"].(string))
	material := m["id"].(string)
	for _, plant := range []fmt.Stringer{p1, p2} {
		f.Must(201, "POST", "/v1/material-valuations", fmt.Sprintf(`{"material_id": %q, "plant_id": %q, "valuation_class": "3000", "price_control": "moving_average",
			"price": {"amount": "5.00", "currency": "EUR"}}`, material, plant), "")
	}
	numbers := ""
	for i, n := range serials {
		if i > 0 {
			numbers += ", "
		}
		numbers += fmt.Sprintf("%q", n)
	}
	quantity := fmt.Sprint(len(serials))
	f.Must(201, "POST", "/v1/material-documents", fmt.Sprintf(`{"movement_type": "561", "items": [{"material_id": %q, "plant_id": %q, "storage_location_id": %q,
		"quantity": {"value": %q, "unit": "EA"}, "serial_numbers": [%s]}]}`, material, p1, s1, quantity, numbers), "")
	o, _ := f.Must(201, "POST", "/v1/stock-transport-orders", fmt.Sprintf(`{"supplying_plant_id": %q, "receiving_plant_id": %q, "items": [{"material_id": %q,
		"quantity": {"value": %q, "unit": "EA"}, "supplying_storage_location_id": %q, "receiving_storage_location_id": %q}]}`, p1, p2, material, quantity, s1, s2), "")
	return f, "/purchasing/stock-transport-orders/" + fmt.Sprint(o["id"]), m["number"].(string)
}

// orderStatus is the status of the tenant's one stock transport order,
// as the API holds it.
func orderStatus(t *testing.T, s stack) string {
	t.Helper()
	orders := apiItems(t, s, s.ten.Human, "/v1/stock-transport-orders")
	if len(orders) != 1 {
		t.Fatalf("the orders: got %d, want one", len(orders))
	}
	return fmt.Sprint(orders[0]["status"])
}

// pressButton presses the button with the id, as send presses a form's
// own.
func pressButton(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`document.getElementById(%q).scrollIntoView({block: "center"})`, id)),
		chromedp.Click(chromedp.CSS("#"+id))); err != nil {
		t.Fatal(err)
	}
}

// shownField waits until the page draws the field with the id.
func shownField(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.WaitVisible(chromedp.CSS("#"+id)), loaded); err != nil {
		t.Fatal(err)
	}
}

// TestSerialNumberPickListsInTheBrowser: a stock transport order of two
// units of a material managed in serial numbers. At the goods issue the
// item's serial number is a search in the company's serial numbers, one
// field a number; the first is picked, the button for more draws the
// form again with what was picked and more lines, the second is picked
// there, and the issue is posted: the API holds the order in transit,
// which it refuses without both numbers. The goods receipt names them
// the same way and the order is received. The form passes axe with its
// lines.
func TestSerialNumberPickListsInTheBrowser(t *testing.T) {
	f, page, _ := serialOrder(t, "SN-1", "SN-2")
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	for _, step := range []struct{ form, done, status string }{
		{"stockorder-goods-issue", "The goods issue is posted: the stock is in transit.", "in_transit"},
		{"stockorder-goods-receipt", "The goods receipt is posted: the order is received.", "received"},
	} {
		first, second := step.form+"-serials-1-1", step.form+"-serials-1-2"
		if err := chromedp.Do(desk, chromedp.Navigate(s.url+page)); err != nil {
			t.Fatal(err)
		}
		shownField(t, desk, first)
		audit(t, desk, src, "en", "ltr", 1280)
		picksOnly(t, desk, first)
		pickCode(t, desk, first, "SN", "SN-1")
		pressButton(t, desk, step.form+"-serials-more")
		shownField(t, desk, second)
		holdsValue(t, desk, first, "SN-1")
		picksOnly(t, desk, first, second, step.form+"-serials-1-6")
		pickCode(t, desk, second, "SN", "SN-2")
		refocus(t, desk)
		audit(t, desk, src, "en", "ltr", 1280)
		if got := orderStatus(t, s); got == step.status {
			t.Fatalf("%s: the order is %s before the form is sent: the button for more posted it", step.form, got)
		}
		send(t, desk, step.form)
		waitForText(t, desk, page, step.done)
		if got := orderStatus(t, s); got != step.status {
			t.Errorf("%s: the API holds the order %s, want %s", step.form, got, step.status)
		}
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestRoundTripsOfSerialNumbers: the goods issue and the goods receipt
// of a stock transport order of one unit managed in serial numbers, each
// refused first for a serial number the company's list does not hold,
// said at its line with nothing posted, then posted with the one it
// holds, read back through the API.
func TestRoundTripsOfSerialNumbers(t *testing.T) {
	endToEnd(t)
	f, page, number := serialOrder(t, "SN-1")
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	held := func(t *testing.T) string { t.Helper(); return orderStatus(t, s) }
	const list = "/purchasing/stock-transport-orders"
	roundTrip(t, v, trip{route: "POST /purchasing/stock-transport-orders/{id}/goods-issue", page: page, form: "stockorder-goods-issue",
		wrong: map[string]string{"serial_numbers_1": "SN-9"}, field: "serial_numbers_1", right: map[string]string{"serial_numbers_1": "SN-1"},
		read: held, want: "in_transit", done: "The goods issue is posted: the stock is in transit.", shown: []string{"In transit", number},
		list: list + "?status=in_transit", listed: []string{"P1", "P2"}})
	roundTrip(t, v, trip{route: "POST /purchasing/stock-transport-orders/{id}/goods-receipt", page: page, form: "stockorder-goods-receipt",
		wrong: map[string]string{"serial_numbers_1": "SN-9"}, field: "serial_numbers_1", right: map[string]string{"serial_numbers_1": "SN-1"},
		read: held, want: "received", done: "The goods receipt is posted: the order is received.", shown: []string{"Received", number},
		list: list + "?status=received", listed: []string{"P1", "P2"}})
}

// TestAllocationCycleBasisAccountsInTheBrowser: the controller creates a
// distribution cycle of company 2000 shared by actual values: a basis
// account is a search in the company's accounts, a line an account; the
// first is picked, the button for another draws the form again with what
// was typed and picked and one more line, the second is picked there,
// and the cycle is created: the API holds it with the two accounts in
// the lines' order. The form passes axe with its lines.
func TestAllocationCycleBasisAccountsInTheBrowser(t *testing.T) {
	f, _ := pickControlling(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/allocation-cycles/new?legal_entity_id="+f.DE.String())); err != nil {
		t.Fatal(err)
	}
	const first, second = "alloc-cycle-basis-accounts-1", "alloc-cycle-basis-accounts-2"
	shownField(t, desk, first)
	picksOnly(t, desk, first)
	typedIn(t, desk, "alloc-cycle-code", "BYCOST")
	typedIn(t, desk, "alloc-cycle-name", "By cost")
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#alloc-cycle-basis"), "actual_values")); err != nil {
		t.Fatal(err)
	}
	pickCode(t, desk, "alloc-cycle-sender", "10", "1000")
	pickCode(t, desk, "line-1-receiver", "20", "2000")
	pickCode(t, desk, first, "52", "520000")
	pressButton(t, desk, "alloc-cycle-add-basis")
	shownField(t, desk, second)
	holdsValue(t, desk, first, "520000")
	holdsValue(t, desk, "alloc-cycle-code", "BYCOST")
	picksOnly(t, desk, first, second)
	if cycles := apiItems(t, s, f.Tenant.Human, "/v1/allocation-cycles?legal_entity_id="+f.DE.String()); len(cycles) != 0 {
		t.Fatalf("the cycles: got %v before the form is sent: the button for another account created one", cycles)
	}
	pickCode(t, desk, second, "53", "530000")
	refocus(t, desk)
	audit(t, desk, src, "en", "ltr", 1280)
	send(t, desk, "alloc-cycle-form")
	waitForText(t, desk, "?done=created", "The cycle was created.")
	cycles := apiItems(t, s, f.Tenant.Human, "/v1/allocation-cycles?legal_entity_id="+f.DE.String())
	if len(cycles) != 1 {
		t.Fatalf("the cycles: got %v, want one", cycles)
	}
	got := ""
	accounts, _ := cycles[0]["basis_accounts"].([]any) // a cycle by actual values has its accounts
	for _, a := range accounts {
		got += fmt.Sprint(a.(map[string]any)["account_number"], " ")
	}
	if got != "520000 530000 " {
		t.Errorf("the cycle's basis accounts: got %q, want the two picked, in the lines' order", got)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
