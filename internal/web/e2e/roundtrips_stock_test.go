package e2e

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// The round trips of the stock module's forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16): the material master's (a material changed, a new
// one confirmed no duplicate, a material valued at a plant, its class and
// its price changed), counting's (a count document made, counted, sent
// for a recount and posted) and the warehouse's (a movement posted and a
// document reversed), each form a person types into sent wrong once and
// then right; a decision with nothing to type (a button) has no wrong
// input, and its ledger row waives the refusal.

// materialChanges are the material's changes of its fields as the API
// holds them, "kind status description" joined by commas, with the
// description each asks for (its creation left out).
func materialChanges(t *testing.T, s stack, material string) string {
	t.Helper()
	var out []string
	for _, c := range apiItems(t, s, s.ten.Human, "/v1/material-changes?material_id="+material) {
		req, _ := c["requested"].(map[string]any) // every change says what it asks for
		if c["kind"] == "update" {
			out = append(out, fmt.Sprintf("%v %v %v", c["kind"], c["status"], req["description"]))
		}
	}
	return strings.Join(out, ",")
}

// TestRoundTripsOfMaterials: a material's description and weight changed
// (an edit at its version, which waits for approval, refused first for a
// weight that is no number), and a new material similar to another
// confirmed no duplicate (a button).
func TestRoundTripsOfMaterials(t *testing.T) {
	endToEnd(t)
	s := newMaterialForms(t)
	v := visiting(t, s.stack)
	roundTrip(t, v, trip{route: "POST /materials/{id}/edit", page: s.editPath(), form: "materialform", press: "materialform-save",
		wrong: map[string]string{"description": "Bolt M8 steel", "reason": "Steel grade", "base_gross_weight": "heavy", "base_weight_unit": "KG"},
		field: "base_gross_weight", right: map[string]string{"base_gross_weight": "0.01"},
		read: func(t *testing.T) string { t.Helper(); return materialChanges(t, s.stack, s.bolt) },
		want: "update pending Bolt M8 steel", done: "The material was saved as this change",
		shown: []string{"Bolt M8 steel", "Steel grade"}, list: "/material-changes", listed: []string{"Steel grade"}})

	m := newMaterials(t)
	v = visiting(t, m.stack)
	change := "/material-changes/" + m.zinc
	confirmed := func(t *testing.T) string {
		t.Helper()
		code, body := apiRead(t, m.stack, m.ten.Human, "/v1"+change)
		if code != 200 {
			return fmt.Sprintf("status=%d", code)
		}
		return fmt.Sprintf("%v confirmed=%v", body["status"], body["duplicates_confirmed_at"] != nil)
	}
	roundTrip(t, v, trip{route: "POST /material-changes/{id}/confirm-not-duplicate", page: change, form: "change-confirm",
		read: confirmed, want: "pending confirmed=true", done: "The new material was confirmed no duplicate.",
		shown: []string{"Bolt M8 zinc", "Confirmed no duplicate"}, list: "/material-changes", listed: []string{"Bolt M8 zinc"}})
}

// TestRoundTripsOfValuations: a material valued at a plant (a create,
// refused first for a valuation class the company does not hold), its
// class changed while it has no stock there (refused first for a class
// that is no code), and another material's price changed (refused first
// for a price that is no number).
func TestRoundTripsOfValuations(t *testing.T) {
	endToEnd(t)
	s := newValuations(t)
	v := visiting(t, s.stack)
	hinge := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, s.stack, s.ten.Human, "/v1/material-valuations?plant_id="+s.plant) {
			if it["material_number"] == s.hinge {
				p, _ := it["price"].(map[string]any) // a valuation has its price
				out = append(out, fmt.Sprintf("%v %v %v", it["valuation_class"], it["price_control"], p["amount"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /valuations/new", page: "/valuations/new?material=" + s.hinge + "&plant_id=" + s.plant, form: "valuation-form",
		wrong: map[string]string{"valuation_class": "9999", "price": "4.00"}, field: "valuation_class", right: map[string]string{"valuation_class": "3000"},
		read: hinge, want: "3000 moving_average 4.00", done: "The material was valued at this plant.",
		shown: []string{"Hinge", "3000", "4.00"}, list: "/valuations?material=" + s.hinge, listed: []string{"Hinge", "3000"}})

	valued := apiItems(t, s.stack, s.ten.Human, "/v1/material-valuations?plant_id="+s.plant)
	var created string
	for _, it := range valued {
		if it["material_number"] == s.hinge {
			created = fmt.Sprint(it["id"])
		}
	}
	page := "/valuations/" + created
	roundTrip(t, v, trip{route: "POST /valuations/{id}/class", page: page, form: "valuation-class",
		wrong: map[string]string{"valuation_class": "39-9"}, field: "valuation_class", right: map[string]string{"valuation_class": "3100"},
		read: hinge, want: "3100 moving_average 4.00", done: "The valuation class was changed.",
		shown: []string{"3100"}, list: "/valuations?material=" + s.hinge, listed: []string{"3100"}})

	bracket := "/valuations/" + s.valuation
	price := func(t *testing.T) string {
		t.Helper()
		code, body := apiRead(t, s.stack, s.ten.Human, "/v1/material-valuations/"+s.valuation)
		if code != 200 {
			return fmt.Sprintf("status=%d", code)
		}
		p, _ := body["price"].(map[string]any)   // a valuation has its price
		val, _ := body["value"].(map[string]any) // and its stock's value
		return fmt.Sprintf("%v %v", p["amount"], val["amount"])
	}
	roundTrip(t, v, trip{route: "POST /valuations/{id}/price", page: bracket, form: "valuation-price",
		wrong: map[string]string{"price": "cheap"}, field: "price", right: map[string]string{"price": "3.25"},
		read: price, want: "3.25 32.50", done: "The price was changed.",
		shown: []string{"3.25", "32.50"}, list: "/valuations", listed: []string{"Bracket", "3.25"}})
}

// countDocument is the count document as the API holds it: its status,
// then "item material counted×count" for each item, the counted quantity
// "-" until the item is counted.
func countDocument(t *testing.T, s stack, id string) string {
	t.Helper()
	code, body := apiRead(t, s, s.ten.Human, "/v1/physical-inventory-documents/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	items, _ := body["items"].([]any) // a document counts its items
	out := []string{fmt.Sprint(body["status"])}
	for _, it := range items {
		m, _ := it.(map[string]any)
		counted := "-"
		if q, ok := m["counted_quantity"].(map[string]any); ok {
			counted = fmt.Sprint(q["value"])
		}
		out = append(out, fmt.Sprintf("%v %v %s×%v", m["item_no"], m["material_description"], counted, m["count_no"]))
	}
	return strings.Join(out, ", ")
}

// TestRoundTripsOfCounts: a count document made for two materials of a
// storage location (refused first for a material number none has), the
// open document's second item counted (refused first for a quantity that
// is no number) and its first sent for a recount (refused first with
// none ticked), and the new document's differences posted (a button).
func TestRoundTripsOfCounts(t *testing.T) {
	endToEnd(t)
	s := newInvCounts(t)
	v := visiting(t, s.stack)
	numbers := map[string]string{}
	for _, m := range apiItems(t, s.stack, s.ten.Human, "/v1/materials?page_size=100") {
		numbers[fmt.Sprint(m["description"])] = fmt.Sprint(m["number"])
	}
	open := strings.TrimPrefix(s.document, "/counts/")
	// The new document is numbered next after the open one, in the range of
	// the company's year, whichever year that is.
	_, doc := apiRead(t, s.stack, s.ten.Human, "/v1/physical-inventory-documents/"+open)
	next := nextNumber(t, fmt.Sprint(doc["number"]))
	documents := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, d := range apiItems(t, s.stack, s.ten.Human, "/v1/physical-inventory-documents?storage_location_id="+s.location) {
			if d["id"] != open {
				out = append(out, countDocument(t, s.stack, fmt.Sprint(d["id"])))
			}
		}
		return strings.Join(out, "; ")
	}
	roundTrip(t, v, trip{route: "POST /counts/new", page: "/counts/new?storage_location_id=" + s.location, form: "/counts/new",
		wrong: map[string]string{"materials": numbers["Bolt M8"] + "\nNOPE-1"}, field: "materials",
		right: map[string]string{"materials": numbers["Bolt M8"] + "\n" + numbers["Bracket"]},
		read:  documents, want: "counting, 1 Bolt M8 -×1, 2 Bracket -×1", done: "The count document is created.",
		shown: []string{"Bolt M8", "Bracket"}, list: "/counts", listed: []string{next}})

	held := func(t *testing.T) string { t.Helper(); return countDocument(t, s.stack, open) }
	roundTrip(t, v, trip{route: "POST /counts/{id}/count", page: s.document, form: "invcount-enter",
		wrong: map[string]string{"quantity_2": "lots"}, field: "quantity_2", right: map[string]string{"quantity_2": "38"},
		read: held, want: "counted, 1 Nut M8 19×1, 2 Washer 38×1", done: "The counts are entered.",
		shown: []string{"38"}, list: "/counts", listed: []string{"P100S"}})
	roundTrip(t, v, trip{route: "POST /counts/{id}/recount", page: s.document, form: "invcount-recount", press: "invcount-recount-here",
		wrong: map[string]string{}, field: "item", right: map[string]string{"item": "1"},
		read: held, want: "counting, 1 Nut M8 -×2, 2 Washer 38×1", done: "The items are open to be counted again.",
		shown: []string{"Sent for a recount by"}, list: "/counts", listed: []string{"P100S"}})

	var created string
	for _, d := range apiItems(t, s.stack, s.ten.Human, "/v1/physical-inventory-documents?storage_location_id="+s.location) {
		if d["id"] != open {
			created = fmt.Sprint(d["id"])
		}
	}
	path := "/v1/physical-inventory-documents/" + created
	apiSend(t, s.stack, s.ten.Human, 200, path+":enterCount", `{"items":[{"item_no":1,"quantity":{"value":"9","unit":"EA"}},
		{"item_no":2,"quantity":{"value":"5","unit":"EA"}}]}`, versionOf(t, s.stack, s.ten.Human, path))
	roundTrip(t, v, trip{route: "POST /counts/{id}/post", page: "/counts/" + created, form: "invcount-post",
		read: func(t *testing.T) string { t.Helper(); return countDocument(t, s.stack, created) }, want: "posted, 1 Bolt M8 9×1, 2 Bracket 5×1",
		done: "The differences are posted.", shown: []string{"Bolt M8"}, list: "/counts?status=posted", listed: []string{"P100S"}})
}

// materialDocuments are the material's documents as the API holds them,
// the latest first: "type text reason quantity reversed-by" of each line,
// the reason the line's or the document's own (a reversal's), "-" for
// what it does not hold, "reversed" when it is.
func materialDocuments(t *testing.T, s stack, material string) string {
	t.Helper()
	var out []string
	for _, d := range apiItems(t, s, s.ten.Human, "/v1/material-documents?material_number="+material) {
		lines, _ := d["lines"].([]any) // a document moves its lines
		for _, l := range lines {
			m, _ := l.(map[string]any)
			q, _ := m["quantity"].(map[string]any)
			reason := cmp.Or(m["reason_code"], d["reason_code"], any("-"))
			out = append(out, fmt.Sprintf("%v %v %v %v %v", d["movement_type"], cmp.Or(d["header_text"], any("-")), reason, q["value"],
				map[bool]string{true: "reversed", false: "-"}[d["reversed_by_number"] != nil]))
		}
	}
	return strings.Join(out, "; ")
}

// TestRoundTripsOfMovements: an initial entry of stock with its reason
// and text (a create with a line, refused first for a quantity that is no
// number), and the opening entry reversed with the reversal's reason
// (refused first for a reason that is no code).
func TestRoundTripsOfMovements(t *testing.T) {
	endToEnd(t)
	s := newMovements(t)
	v := visiting(t, s.stack)
	held := func(t *testing.T) string { t.Helper(); return materialDocuments(t, s.stack, s.number) }
	roundTrip(t, v, trip{route: "POST /stock-movements/new", page: "/stock-movements/new?type=561", form: "movement-form", press: "movement-post",
		wrong: map[string]string{"reason": "FOUND", "header_text": "Found in the yard", "item_material": s.number, "item_plant": "P100",
			"item_location": "P100S", "item_quantity": "ten"}, field: "item_quantity", right: map[string]string{"item_quantity": "10"},
		read: held, want: "561 Found in the yard FOUND 10 -; 561 - - 100 -", done: "The movement is posted.",
		shown: []string{"Found in the yard", "FOUND", "10"}, list: "/stock-movements?material=" + s.number, listed: []string{"561"}})

	opening := "/stock-movements/" + s.opening
	roundTrip(t, v, trip{route: "POST /stock-movements/{id}/reverse", page: opening, form: "movement-reverse",
		wrong: map[string]string{"reason": "NO WAY"}, field: "reason", right: map[string]string{"reason": "WRONG"},
		read: held, want: "562 - WRONG -100 -; 561 Found in the yard FOUND 10 -; 561 - - 100 reversed", done: "The document is reversed: this is its reversal.",
		shown: []string{"WRONG"}, list: "/stock-movements?material=" + s.number, listed: []string{"562"}})
}

// nextNumber is the document number after n, its prefix and its digits'
// width kept: a range's numbers follow one another.
func nextNumber(t *testing.T, n string) string {
	t.Helper()
	i := strings.IndexFunc(n, func(r rune) bool { return r >= '0' && r <= '9' })
	if i < 0 {
		t.Fatalf("number %q: no digits", n)
	}
	v, err := strconv.Atoi(n[i:])
	if err != nil {
		t.Fatalf("number %q: %v", n, err)
	}
	return fmt.Sprintf("%s%0*d", n[:i], len(n)-i, v+1)
}
