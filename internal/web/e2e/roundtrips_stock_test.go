package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of the stock module's forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16): the material master's (a material changed, a new
// one confirmed no duplicate, a material valued at a plant, its class and
// its price changed), each form a person types into sent wrong once and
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
