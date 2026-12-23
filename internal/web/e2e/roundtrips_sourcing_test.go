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
// called off as an order; then its second line moved and made smaller
// (refused first for a quantity that is no number) and deleted (a
// button).
func TestRoundTripsOfContracts(t *testing.T) {
	endToEnd(t)
	s := newContracts(t, "audit.event.read")
	v := visiting(t, s.stack)
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts?page_size=100") {
			if id := fmt.Sprint(c["id"]); id != s.agreement.String() && id != s.draft.String() {
				out = append(out, withoutNumber(contractHeld(t, s, id)))
			}
		}
		return strings.Join(out, ",")
	}
	// The numbers are the API's: a contract or an order dated today is
	// numbered in today's fiscal year's range (documentNumber). The one
	// the form makes and the call-off's order are read once they are made,
	// and the lists checked for them.
	from, to, sup := daysFromNow(0), daysFromNow(730), s.f.Supplier.String()
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/new", page: "/purchasing/contracts/new?legal_entity_id=" + s.f.DE.String(),
		form: "contract-form", press: "contract-send-button",
		wrong: map[string]string{"supplier": s.supplier, "currency": "EUR", "valid_from": from, "valid_to": to, "target_value": "plenty",
			"item_key": "DESK-STAND-02", "item_description": "Standing desks", "item_price": "845.00", "item_unit": "EA", "item_account": "520000"},
		field: "target_value", right: map[string]string{"target_value": "33800.00"},
		read: made, want: "draft v1 " + sup + " EUR: DESK-STAND-02 Standing desks 845.00 EA reasons=", done: "The contract is created as a draft.",
		shown: []string{s.supplier, "DESK-STAND-02", "Standing desks", "845.00", "520000", "33,800.00", from, to}, list: "/purchasing/contracts?status=draft",
		listed: []string{to}})

	created := ""
	for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts?page_size=100") {
		if id := fmt.Sprint(c["id"]); id != s.agreement.String() && id != s.draft.String() {
			created = id
		}
	}
	if created == "" {
		t.Fatal("contracts: got none made by the form")
	}
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/contracts/"+created)
	shows(t, v.get("/purchasing/contracts?status=draft"), number)
	page := "/purchasing/contracts/" + created
	held := func(t *testing.T) string { t.Helper(); return contractHeld(t, s, created) }
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/release", page: page, form: "contract-release",
		read: held, want: number + " active v2 " + sup + " EUR: DESK-STAND-02 Standing desks 845.00 EA reasons=", done: "The contract is released and active.",
		shown: []string{"Active", number}, list: "/purchasing/contracts?status=active", listed: []string{number}})
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/terminate", page: page, form: "contract-terminate",
		wrong: map[string]string{"comment": "   "}, field: "comment", right: map[string]string{"comment": "Desks now bought through the group"},
		read: held, want: number + " terminated v3 " + sup + " EUR: DESK-STAND-02 Standing desks 845.00 EA reasons=Desks now bought through the group",
		done: "The contract is terminated.", detail: "/reports/audit?object_id=" + created, shown: []string{"Desks now bought through the group"},
		list: "/purchasing/contracts?status=terminated", listed: []string{number}})

	lines := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, l := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts/"+s.agreement.String()+"/schedule-lines") {
			out = append(out, fmt.Sprintf("%v %v ordered=%v", l["line_no"], l["status"], l["purchase_order_document_number"] != nil))
		}
		return strings.Join(out, ",")
	}
	agreement := contractPage(s.agreement)
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/call-off", page: agreement, form: "/purchasing/contracts/" + s.agreement.String() + "/call-off",
		read: lines, want: "1 called_off ordered=true,2 scheduled ordered=false", done: "The line is called off",
		list: ordersPath + "?status=draft"})
	// The call-off's order, by the number the API gave it, on the
	// agreement's page and in the draft orders.
	var order string
	for _, l := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts/"+s.agreement.String()+"/schedule-lines") {
		if n, ok := l["purchase_order_document_number"].(string); ok {
			order = n
		}
	}
	if order == "" {
		t.Fatal("the agreement's lines: got no order called off")
	}
	shows(t, v.get(agreement), order)
	shows(t, v.get(ordersPath+"?status=draft"), order)

	due := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, l := range apiItems(t, s.stack, s.ten.Human, "/v1/contracts/"+s.agreement.String()+"/schedule-lines") {
			q, _ := l["quantity"].(map[string]any) // a line has its quantity
			value := fmt.Sprint(q["value"])
			if strings.Contains(value, ".") {
				value = strings.TrimSuffix(strings.TrimRight(value, "0"), ".")
			}
			out = append(out, fmt.Sprintf("%v %v %v on %v", l["line_no"], l["status"], value, l["delivery_date"]))
		}
		return strings.Join(out, ",")
	}
	line := agreement + "/lines/2"
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/lines/{line}", page: line, form: "schedule-line",
		wrong: map[string]string{"delivery_date": "2027-02-01", "quantity": "a dozen"}, field: "quantity", right: map[string]string{"quantity": "12"},
		read: due, want: "1 called_off 40 on 2027-01-15,2 scheduled 12 on 2027-02-01", done: "The schedule line is changed.",
		shown: []string{"2027-02-01", "12"}, list: agreement, listed: []string{"Scheduled"}})
	roundTrip(t, v, trip{route: "POST /purchasing/contracts/{id}/lines/{line}/delete", page: line, form: "schedule-line-delete",
		read: due, want: "1 called_off 40 on 2027-01-15,2 deleted 12 on 2027-02-01", done: "The schedule line is deleted.",
		shown: []string{"Deleted"}, list: agreement, listed: []string{"Deleted"}})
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
	// The numbers are the API's: a request dated today is numbered in
	// today's fiscal year's range (documentNumber). The one the form makes
	// and the award's contract are read once they are made, and the pages
	// checked for them.
	publishedNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published)
	cancelledNumber := documentNumber(t, s.stack, s.ten.Human, "/v1/rfqs/"+cancelled)
	known := map[string]bool{s.published: true, cancelled: true}
	made := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/rfqs?page_size=100") {
			if id := fmt.Sprint(r["id"]); !known[id] {
				out = append(out, withoutNumber(rfqHeld(t, s, id)))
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
		read: made, want: "draft v1" + invited + "CAB-STEEL-03 Steel cabinets 8 EA closing=<nil> award=<nil> contract=<nil>",
		done: "The request is created as a draft.", shown: []string{"CAB-STEEL-03", "Steel cabinets", "520000", due},
		list: "/purchasing/rfqs?status=draft", listed: []string{due}})

	var created string
	for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/rfqs?page_size=100") {
		if id := fmt.Sprint(r["id"]); !known[id] {
			created = id
		}
	}
	if created == "" {
		t.Fatal("requests for quotation: got none made by the form")
	}
	number := documentNumber(t, s.stack, s.ten.Human, "/v1/rfqs/"+created)
	shows(t, v.get("/purchasing/rfqs?status=draft"), number)
	page := "/purchasing/rfqs/" + created
	held := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return rfqHeld(t, s, id) }
	}
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/publish", page: page, form: "rfq-publish",
		read: held(created), want: number + " published v2" + invited + "CAB-STEEL-03 Steel cabinets 8 EA closing=<nil> award=<nil> contract=<nil>",
		done: "The request is published.", shown: []string{"Published"},
		list: "/purchasing/rfqs?status=published", listed: []string{number}})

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
		read: held(created), want: number + " closed v3" + invited + "CAB-STEEL-03 Steel cabinets 8 EA closing=Cabinets dropped from the budget award=<nil> contract=<nil>",
		done: "The request is closed without an award.", shown: []string{"Cabinets dropped from the budget"},
		list: "/purchasing/rfqs?status=closed", listed: []string{number}})

	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/cancel", page: "/purchasing/rfqs/" + cancelled, form: "rfq-cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Lamps come with the new desks"},
		read: held(cancelled), want: cancelledNumber + " cancelled v2 due " + lampsDue + " EUR to " + s.first + ": LAMP-02 Desk lamps 12 EA closing=Lamps come with the new desks award=<nil> contract=<nil>",
		done: "The request is cancelled.", shown: []string{"Lamps come with the new desks"},
		list: "/purchasing/rfqs?status=cancelled", listed: []string{cancelledNumber}})

	// The award's contract is read with the validity typed for it, and
	// the request names it by the contract's own number.
	awarded := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published) // a failed read leaves contract_id absent, and rfqHeld reports the status
		held, validity := rfqHeld(t, s, s.published), "none"
		if c, ok := body["contract_id"].(string); ok {
			validity = apiFields(t, s.stack, s.ten.Human, "/v1/contracts/"+c, "supplier_id", "currency", "valid_from", "valid_to")
			if own := " contract=" + documentNumber(t, s.stack, s.ten.Human, "/v1/contracts/"+c); strings.HasSuffix(held, own) {
				held = strings.TrimSuffix(held, own) + " contract=its own"
			}
		}
		return held + " " + validity
	}
	from, to := daysFromNow(1), daysFromNow(365)
	roundTrip(t, v, trip{route: "POST /purchasing/rfqs/{id}/award", page: s.comparison(), form: "rfq-award",
		wrong: map[string]string{"quotation_id": s.dearer, "award_to": "contract", "valid_from": "next week", "valid_to": to,
			"comment": "Delivers to Hamburg in two weeks"},
		field: "valid_from", right: map[string]string{"valid_from": from}, read: awarded,
		want: publishedNumber + " awarded v3 due " + publishedDue + " EUR to " + s.first + " " + s.second + ": CHAIR-ERGO-01 Office chairs, ergonomic 40 EA, DESK-01 Desks, height-adjustable 10 EA closing=<nil> " +
			"award=Delivers to Hamburg in two weeks contract=its own supplier_id=" + s.f.Vendor.String() + " currency=USD valid_from=" + from + " valid_to=" + to,
		done: "The request is awarded.", shown: []string{"Delivers to Hamburg in two weeks"},
		list: "/purchasing/rfqs?status=awarded", listed: []string{publishedNumber}})
	_, body := apiRead(t, s.stack, s.ten.Human, "/v1/rfqs/"+s.published) // a failed read leaves contract_id absent, and documentNumber fails on it
	contract, _ := body["contract_id"].(string)                          // the award made one: awarded read it
	shows(t, v.get("/purchasing/rfqs/"+s.published), documentNumber(t, s.stack, s.ten.Human, "/v1/contracts/"+contract))
}
