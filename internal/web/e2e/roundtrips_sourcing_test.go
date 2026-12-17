package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of purchasing's sourcing forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16): a contract made, released and terminated, and a
// scheduling agreement's line called off; a request for quotation made,
// published, quoted and closed, another cancelled, and a third awarded.
// Each form a person types into is sent wrong once and then right; a
// decision with nothing to type (a button) has no wrong input, and its
// ledger row waives the refusal.

// contractHeld is the contract as the API holds it: its number, status
// and version, its supplier and currency, its items "key description
// price unit", and the reasons its audit trail records.
func contractHeld(t *testing.T, s contracts, id string) string {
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
	var reasons []string
	for _, e := range apiItems(t, s.stack, s.ten.Human, "/v1/audit-events?object_id="+id) {
		if d, _ := e["detail"].(map[string]any); d["reason"] != nil {
			reasons = append(reasons, fmt.Sprint(d["reason"]))
		}
	}
	return fmt.Sprintf("%v %v v%v %v %v: %s reasons=%s", body["document_number"], body["status"], body["version"], body["supplier_id"], body["currency"],
		strings.Join(items, ", "), strings.Join(reasons, ","))
}

// TestRoundTripsOfContracts: a new contract (a create refused first for
// a target that is no amount), released and terminated (refused first
// for a reason of spaces), and the scheduling agreement's first line
// called off as an order.
func TestRoundTripsOfContracts(t *testing.T) {
	endToEnd(t)
	s := newContracts(t, "audit.event.read")
	v := visiting(t, s.stack)
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts?page_size=100") {
			if id := fmt.Sprint(c["id"]); id != s.agreement.String() && id != s.draft.String() {
				out = append(out, contractHeld(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	// A fresh tenant's contracts are numbered from CT100000 as
	// newContracts makes them: the agreement, then the draft (CT100001),
	// then the one the form makes (CT100002); its call-off is the
	// tenant's first order (PO100000). Lists are checked for the number.
	from, to, sup := daysFromNow(0), daysFromNow(730), s.f.Supplier.String()
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/new", page: "/purchasing/contracts/new?legal_entity_id=" + s.f.DE.String(),
		form: "contract-form", press: "contract-send-button",
		wrong: map[string]string{"supplier": s.supplier, "currency": "EUR", "valid_from": from, "valid_to": to, "target_value": "plenty",
			"item_key": "DESK-STAND-02", "item_description": "Standing desks", "item_price": "845.00", "item_unit": "EA", "item_account": "520000"},
		field: "target_value", right: map[string]string{"target_value": "33800.00"},
		read: made, want: "CT100002 draft v1 " + sup + " EUR: DESK-STAND-02 Standing desks 845.00 EA reasons=", done: "The contract is created as a draft.",
		shown: []string{s.supplier, "DESK-STAND-02", "Standing desks", "845.00", "520000", "33,800.00", from, to}, list: "/purchasing/contracts?status=draft",
		listed: []string{"CT100002"}})

	created := ""
	for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts?page_size=100") {
		if id := fmt.Sprint(c["id"]); id != s.agreement.String() && id != s.draft.String() {
			created = id
		}
	}
	if created == "" {
		t.Fatal("contracts: got none made by the form")
	}
	page := "/purchasing/contracts/" + created
	held := func(t *testing.T) string { t.Helper(); return contractHeld(t, s, created) }
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/release", page: page, form: "contract-release",
		read: held, want: "CT100002 active v2 " + sup + " EUR: DESK-STAND-02 Standing desks 845.00 EA reasons=", done: "The contract is released and active.",
		shown: []string{"Active", "CT100002"}, list: "/purchasing/contracts?status=active", listed: []string{"CT100002"}})
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/terminate", page: page, form: "contract-terminate",
		wrong: map[string]string{"comment": "   "}, field: "comment", right: map[string]string{"comment": "Desks now bought through the group"},
		read: held, want: "CT100002 terminated v3 " + sup + " EUR: DESK-STAND-02 Standing desks 845.00 EA reasons=Desks now bought through the group",
		done: "The contract is terminated.", detail: "/reports/audit?object_id=" + created, shown: []string{"Desks now bought through the group"},
		list: "/purchasing/contracts?status=terminated", listed: []string{"CT100002"}})

	lines := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, l := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts/"+s.agreement.String()+"/schedule-lines") {
			out = append(out, fmt.Sprintf("%v %v %v", l["line_no"], l["status"], l["purchase_order_document_number"]))
		}
		return strings.Join(out, ",")
	}
	agreement := contractPage(s.agreement)
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/call-off", page: agreement, form: "/purchasing/contracts/" + s.agreement.String() + "/call-off",
		read: lines, want: "1 called_off PO100000,2 scheduled <nil>", done: "The line is called off", shown: []string{"PO100000"},
		list: ordersPath + "?status=draft", listed: []string{"PO100000"}})
}

// rfqHeld is the request as the API holds it: its number, status and
// version, its due date, currency and suppliers invited, its items "key
// description quantity unit", and the reasons it was closed or awarded
// with and the contract an award made.
func rfqHeld(t *testing.T, s rfqs, id string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	raw, _ := body["items"].([]any) // a request without items holds none
	var items []string
	for _, it := range raw {
		m, _ := it.(map[string]any) // an item is an object
		q, _ := m["quantity"].(map[string]any)
		items = append(items, fmt.Sprintf("%v %v %v %v", m["material_key"], m["description"], q["value"], q["unit"]))
	}
	sup, _ := body["suppliers"].([]any) // a request invites at least one
	var suppliers []string
	for _, x := range sup {
		m, _ := x.(map[string]any) // a supplier is an object
		suppliers = append(suppliers, fmt.Sprint(m["supplier_number"]))
	}
	return fmt.Sprintf("%v %v v%v due %v %v to %s: %s closing=%v award=%v contract=%v", body["document_number"], body["status"], body["version"],
		body["due_date"], body["currency"], strings.Join(suppliers, " "), strings.Join(items, ", "), body["closing_reason"], body["award_reason"], body["contract_document_number"])
}

// TestRoundTripsOfRfqs: a new request (a create refused first for a
// quantity that is no number), published, quoted by its supplier
// (refused first for a currency that is no code) and closed (refused
// first without its reason); a draft cancelled (refused first without
// its reason); and the published request awarded to its dearer
// quotation (refused first for a day that is no date).
func TestRoundTripsOfRfqs(t *testing.T) {
	endToEnd(t)
	var cancelled string
	lampsDue := daysFromNow(30) // read once: a run that crosses midnight keeps one date
	s := newRfqsWith(t, func(s *rfqs) {
		made, _ := s.f.Must(201, "POST", "/v1/rfqs", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "due_date": %q, "supplier_ids": [%q],
			"items": [{"material_key": "LAMP-02", "description": "Desk lamps", "quantity": {"value": "12", "unit": "EA"}, "account_id": %q}]}`,
			s.f.DE, lampsDue, s.f.Supplier, s.f.Account(t, "2000", "520000")), "")
		cancelled = made["id"].(string)
	})
	v := visiting(t, s.stack)
	// A fresh tenant's requests are numbered from RQ100000 as newRfqsWith
	// makes them: the published one, then the draft to cancel (RQ100001),
	// then the one the form makes (RQ100002); the award's contract is the
	// tenant's first (CT100000). Lists are checked for the number.
	known := map[string]bool{s.published: true, cancelled: true}
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/rfqs?page_size=100") {
			if id := fmt.Sprint(r["id"]); !known[id] {
				out = append(out, rfqHeld(t, s, id))
			}
		}
		return strings.Join(out, ",")
	}
	// The form's due date is one the fixture's requests do not have.
	due := daysFromNow(45)
	invited := " due " + due + " EUR to " + s.first + ": "
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/new", page: "/purchasing/rfqs/new?legal_entity_id=" + s.f.DE.String(), form: "rfq-form",
		wrong: map[string]string{"currency": "EUR", "due_date": due, "suppliers": s.first, "item_key": "CAB-STEEL-03",
			"item_description": "Steel cabinets", "item_quantity": "eight", "item_unit": "EA", "item_account": "520000"},
		field: "item_quantity", right: map[string]string{"item_quantity": "8"},
		read: made, want: "RQ100002 draft v1" + invited + "CAB-STEEL-03 Steel cabinets 8 EA closing=<nil> award=<nil> contract=<nil>",
		done: "The request is created as a draft.", shown: []string{"CAB-STEEL-03", "Steel cabinets", "520000", due},
		list: "/purchasing/rfqs?status=draft", listed: []string{"RQ100002", due}})

	var created string
	for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/rfqs?page_size=100") {
		if id := fmt.Sprint(r["id"]); !known[id] {
			created = id
		}
	}
	if created == "" {
		t.Fatal("requests for quotation: got none made by the form")
	}
	page := "/purchasing/rfqs/" + created
	held := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return rfqHeld(t, s, id) }
	}
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/publish", page: page, form: "rfq-publish",
		read: held(created), want: "RQ100002 published v2" + invited + "CAB-STEEL-03 Steel cabinets 8 EA closing=<nil> award=<nil> contract=<nil>",
		done: "The request is published.", shown: []string{"Published"},
		list: "/purchasing/rfqs?status=published", listed: []string{"RQ100002"}})

	quotes := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, q := range apiItems(t, s.stack, s.ten.Human, "/v1/rfqs/"+created+"/quotations") {
			total, _ := q["total"].(map[string]any)
			out = append(out, fmt.Sprintf("%v %v %v %v %v", q["supplier_number"], q["supplier_reference"], q["valid_until"], q["currency"], total["amount"]))
		}
		return strings.Join(out, ",")
	}
	until := daysFromNow(60)
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/quotations/new", page: page + "/quotations/new", form: "rfq-quote-form",
		wrong: map[string]string{"supplier_id": s.f.Supplier.String(), "supplier_reference": "ANG-2026-881", "valid_until": until, "currency": "EURO",
			"price": "310.00"},
		field: "currency", right: map[string]string{"currency": "EUR"},
		read: quotes, want: fmt.Sprintf("%s ANG-2026-881 %s EUR 2480.00", s.first, until), done: "The quotation is recorded.",
		detail: page, shown: []string{"ANG-2026-881", until, "2,480.00"}, list: page + "/comparison", listed: []string{"ANG-2026-881"}})
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/close", page: page, form: "rfq-close",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Cabinets dropped from the budget"},
		read: held(created), want: "RQ100002 closed v3" + invited + "CAB-STEEL-03 Steel cabinets 8 EA closing=Cabinets dropped from the budget award=<nil> contract=<nil>",
		done: "The request is closed without an award.", shown: []string{"Cabinets dropped from the budget"},
		list: "/purchasing/rfqs?status=closed", listed: []string{"RQ100002"}})

	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/cancel", page: "/purchasing/rfqs/" + cancelled, form: "rfq-cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Lamps come with the new desks"},
		read: held(cancelled), want: "RQ100001 cancelled v2 due " + lampsDue + " EUR to " + s.first + ": LAMP-02 Desk lamps 12 EA closing=Lamps come with the new desks award=<nil> contract=<nil>",
		done: "The request is cancelled.", shown: []string{"Lamps come with the new desks"},
		list: "/purchasing/rfqs?status=cancelled", listed: []string{"RQ100001"}})

	// The award's contract is read with the validity typed for it.
	awarded := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published) // a failed read leaves contract_id absent, and rfqHeld reports the status
		validity := "none"
		if c, ok := body["contract_id"].(string); ok {
			validity = apiFields(t, s.stack, s.ten.Human, "/v1/contracts/"+c, "supplier_id", "currency", "valid_from", "valid_to")
		}
		return rfqHeld(t, s, s.published) + " " + validity
	}
	from, to := daysFromNow(1), daysFromNow(365)
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/award", page: s.comparison(), form: "rfq-award",
		wrong: map[string]string{"quotation_id": s.dearer, "award_to": "contract", "valid_from": "next week", "valid_to": to,
			"comment": "Delivers to Hamburg in two weeks"},
		field: "valid_from", right: map[string]string{"valid_from": from}, read: awarded,
		want: "RQ100000 awarded v3 due " + publishedDue + " EUR to " + s.first + " " + s.second + ": CHAIR-ERGO-01 Office chairs, ergonomic 40 EA, DESK-01 Desks, height-adjustable 10 EA closing=<nil> " +
			"award=Delivers to Hamburg in two weeks contract=CT100000 supplier_id=" + s.f.Vendor.String() + " currency=USD valid_from=" + from + " valid_to=" + to,
		done: "The request is awarded.", shown: []string{"Delivers to Hamburg in two weeks", "CT100000"},
		list: "/purchasing/rfqs?status=awarded", listed: []string{"RQ100000"}})
}
