package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of purchasing's ordering forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16): a purchase order made and changed, released (at
// once, or waiting for its approval), closed and cancelled; a released
// order's change proposed, changed, submitted and cancelled; a
// requisition changed, submitted and cancelled. Each form a person types
// into is sent wrong once and then right; a decision with nothing to type
// (a button) has no wrong input, and its ledger row waives the refusal.

// orderItems are the order's items as the API holds them, "description
// quantity unit at price" joined by commas, with its status and version.
func orderItems(t *testing.T, s stack, path string) string {
	t.Helper()
	code, body := apiRead(t, s, s.ten.Human, path)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // an order without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		q, _ := m["quantity"].(map[string]any)
		p, _ := m["unit_price"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v %v at %v", m["description"], q["value"], q["unit"], p["amount"]))
	}
	return fmt.Sprintf("%v v%v: %s", body["status"], body["version"], strings.Join(items, ", "))
}

// requestsFor are the statuses of the approval requests of the object
// id, read through the API as who, "none" when it has none.
func requestsFor(t *testing.T, s stack, who pgtest.Actor, id string) string {
	t.Helper()
	var out []string
	for _, a := range apiItems(t, s, who, "/v1/approval-requests?page_size=100") {
		if strings.HasSuffix(fmt.Sprint(a["object_resource"]), id) {
			out = append(out, fmt.Sprint(a["status"]))
		}
	}
	if len(out) == 0 {
		return "none"
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// TestRoundTripsOfPurchaseOrders: a new order (a create with a line,
// refused first for a line without its price), and a draft's quantity
// changed (an edit at its version, refused first for a quantity that is
// no number).
func TestRoundTripsOfPurchaseOrders(t *testing.T) {
	endToEnd(t)
	s := newOrderForms(t)
	v := visiting(t, s.stack)
	// The new order as the API holds it, with whether its supplier is the
	// one whose number was typed and its line's account the one whose
	// number was typed.
	account := s.f.Account(t, "2000", "520000").String()
	toner := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, o := range apiItems(t, s.stack, s.ten.Human, "/v1/purchase-orders?page_size=100") {
			if o["id"] == s.draft {
				continue
			}
			path := fmt.Sprint("/v1/purchase-orders/", o["id"])
			_, body := apiRead(t, s.stack, s.ten.Human, path)
			raw, _ := body["items"].([]any) // an order without items holds none
			var accounts []string
			for _, it := range raw {
				m, _ := it.(map[string]any) // an item is an object
				accounts = append(accounts, fmt.Sprint(m["account_id"] == account))
			}
			out = append(out, fmt.Sprintf("%s supplier=%v account=%s", orderItems(t, s.stack, path), body["supplier_id"] == s.f.Supplier.String(),
				strings.Join(accounts, ",")))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/new", page: newOrder + "?legal_entity_id=" + s.f.DE.String(), form: "poform",
		wrong: map[string]string{"supplier": "BP90000001", "item_description": "Toner", "item_quantity": "3", "item_unit": "EA", "item_account": "520000"},
		field: "item_price", right: map[string]string{"item_price": "40.00"},
		read: toner, want: "draft v1: Toner 3 EA at 40.00 supplier=true account=true", done: "The draft is saved.",
		shown: []string{"Toner", "120.00"}, list: ordersPath, listed: []string{"120.00"}})

	draft := ordersPath + "/" + s.draft
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/edit", page: s.editPath(), form: "poform",
		wrong: map[string]string{"item_quantity#1": "twenty"}, field: "item_quantity", right: map[string]string{"item_quantity#1": "20"},
		read: func(t *testing.T) string { t.Helper(); return orderItems(t, s.stack, "/v1/purchase-orders/"+s.draft) },
		want: "draft v2: Paper 20 EA at 12.00, Bolt M8 500 EA at 250.00", done: "1,490.00",
		detail: draft, shown: []string{"Paper", "Bolt M8"}, list: ordersPath, listed: []string{"1,490.00"}})
}

// TestRoundTripsOfOrderDecisions: a draft below the first release tier
// released and then closed, and one above it released, which waits for
// its approval (the request read through the API), and cancelled, which
// withdraws the request.
func TestRoundTripsOfOrderDecisions(t *testing.T) {
	endToEnd(t)
	s := newOrders(t)
	v := visiting(t, s.stack)
	small, large := ordersPath+"/"+s.small, ordersPath+"/"+s.large
	// The lists are checked for the order's own number, as the API gave it
	// (documentNumber): an order dated today is numbered in today's fiscal
	// year's range.
	smallNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/purchase-orders/"+s.small)
	largeNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/purchase-orders/"+s.large)
	status := func(path string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.ten.Human, "/v1/purchase-orders/"+strings.TrimPrefix(path, ordersPath+"/"), "status")
		}
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/release", page: small, form: "po-release",
		read: status(small), want: "status=released", done: "The order is released.", shown: []string{"Released"}, list: ordersPath + "?status=released",
		listed: []string{smallNumber}})
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/close", page: small, form: "po-close",
		read: status(small), want: "status=closed", done: "The order is closed.", shown: []string{"Closed"}, list: ordersPath + "?status=closed",
		listed: []string{smallNumber}})

	waits := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("%s requests=%s", status(large)(t), requestsFor(t, s.stack, s.ten.Human, s.large))
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/release", page: large, form: "po-release",
		read: waits, want: "status=pending_approval requests=pending", done: "The order waits for the approval of its release.",
		shown: []string{"Waiting for approval", "Open the approval request"}, list: ordersPath + "?status=pending_approval",
		listed: []string{largeNumber}})
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/cancel", page: large, form: "po-cancel",
		read: waits, want: "status=cancelled requests=cancelled", done: "The order is cancelled.", shown: []string{"Cancelled"}, list: ordersPath + "?status=cancelled",
		listed: []string{largeNumber}})
}

// TestRoundTripsOfOrderChanges: a drafted change's toner lowered (an edit
// refused first for a quantity of none) and submitted, applied at once; a
// change of an order without one proposed (refused first without its
// reason) and cancelled.
func TestRoundTripsOfOrderChanges(t *testing.T) {
	endToEnd(t)
	s := newOrderChanges(t)
	v := visiting(t, s.stack)
	page := orderChangesPage(s.drafted) + "/" + s.draft
	drafted := func(t *testing.T) string {
		t.Helper()
		return orderItems(t, s.stack, "/v1/purchase-orders/"+s.drafted+"/changes/"+s.draft)
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/changes/{change}/edit", page: page + "/edit", form: "pochange-form",
		wrong: map[string]string{"item_quantity#2": "0"}, field: "item_quantity", right: map[string]string{"item_quantity#2": "3"},
		read: drafted, want: "draft v2: Paper 10 EA at 12.00, Toner 3 KG at 3.00", done: "The change is saved.",
		shown: []string{"Less toner this quarter"}, list: orderChangesPage(s.drafted), listed: []string{"Less toner this quarter"}})
	order := func(t *testing.T) string { t.Helper(); return orderItems(t, s.stack, "/v1/purchase-orders/"+s.drafted) }
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/changes/{change}/submit", page: page, form: "pochange-submit",
		read: order, want: "released v4: Paper 10 EA at 12.00, Toner 3 KG at 3.00", done: "The change is submitted.",
		shown: []string{"Less toner this quarter"}, list: orderChangesPage(s.drafted), listed: []string{"Less toner this quarter"}})

	changes := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/purchase-orders/"+s.plain+"/changes") {
			out = append(out, fmt.Sprintf("%v %v", c["reason"], c["status"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/changes/new", page: orderChangesPage(s.plain) + "/new", form: "pochange-form",
		wrong: map[string]string{"reason": "", "item_unit_price#1": "12.50"}, field: "reason", right: map[string]string{"reason": "Paper is dearer"},
		read: changes, want: "Paper is dearer draft", done: "The change is drafted.",
		shown: []string{"Paper is dearer", "12.50"}, list: orderChangesPage(s.plain), listed: []string{"Paper is dearer"}})
	created := apiItems(t, s.stack, s.ten.Human, "/v1/purchase-orders/"+s.plain+"/changes")
	if len(created) != 1 {
		t.Fatalf("changes of the order: got %d, want the one drafted", len(created))
	}
	roundTrip(t, v, trip{route: "POST /purchasing/orders/{id}/changes/{change}/cancel",
		page: orderChangesPage(s.plain) + "/" + fmt.Sprint(created[0]["id"]), form: "pochange-cancel",
		read: changes, want: "Paper is dearer cancelled", done: "The change is cancelled.",
		shown: []string{"Paper is dearer"}, list: orderChangesPage(s.plain), listed: []string{"Paper is dearer"}})
}

// TestRoundTripsOfRequisitionDecisions: the person's own draft changed
// (an edit refused first for a quantity that is no number), submitted
// for approval (the request read through the API) and cancelled, which
// withdraws the request.
func TestRoundTripsOfRequisitionDecisions(t *testing.T) {
	endToEnd(t)
	s := newRequisitions(t)
	v := visiting(t, s.stack)
	draft := requisitionPage(s.draft)
	held := func(t *testing.T) string {
		t.Helper()
		code, body := apiRead(t, s.stack, s.f.Approver, "/v1/requisitions/"+s.draft.String())
		if code != 200 {
			return fmt.Sprintf("status=%d", code)
		}
		items, _ := body["items"].([]any) // the draft holds one line
		var q []string
		for _, it := range items {
			m, _ := it.(map[string]any)
			qty, _ := m["quantity"].(map[string]any)
			q = append(q, fmt.Sprintf("%v %v", qty["value"], qty["unit"]))
		}
		return fmt.Sprintf("%v v%v %s requests=%s", body["status"], body["version"], strings.Join(q, ","),
			requestsFor(t, s.stack, s.f.Approver, s.draft.String()))
	}
	roundTrip(t, v, trip{route: "POST /purchasing/requisitions/{id}/edit", page: draft + "/edit", form: "requisition-form",
		wrong: map[string]string{"pr_quantity": "four"}, field: "pr_quantity", right: map[string]string{"pr_quantity": "4"},
		read: held, want: "draft v2 4 EA requests=none", done: "The requisition is changed.",
		shown: []string{"Monitor", "600.00"}, list: "/purchasing/requisitions?status=draft", listed: []string{"600.00"}})
	roundTrip(t, v, trip{route: "POST /purchasing/requisitions/{id}/submit", page: draft, form: "requisition-submit",
		read: held, want: "pending_approval v3 4 EA requests=pending", done: "The requisition is submitted",
		shown: []string{"Monitor"}, list: "/purchasing/requisitions?status=pending_approval", listed: []string{"600.00"}})
	roundTrip(t, v, trip{route: "POST /purchasing/requisitions/{id}/cancel", page: draft, form: "requisition-cancel",
		read: held, want: "cancelled v4 4 EA requests=cancelled", done: "The requisition is cancelled.",
		shown: []string{"Monitor"}, list: "/purchasing/requisitions?status=cancelled", listed: []string{"600.00"}})
}
