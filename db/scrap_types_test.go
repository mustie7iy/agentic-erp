package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestScrappingFromStockTypesRules (V354, migrations 000590 and 000591;
// ADR-0082 As built V354): a material document takes the scrappings out
// of quality inspection (553) and blocked stock (555) with no original,
// and their reversals (554, 556) only as the reversal of their own
// forward type, once; a type beyond them is still refused.
func TestScrappingFromStockTypesRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name     string
		original string // empty: none
		mt       string
		want     string // empty: allowed
	}{
		{"a 553 posted", "", "553", ""},
		{"a 555 posted", "", "555", ""},
		{"a 554 reversing a 553", "553", "554", ""},
		{"a 556 reversing a 555", "555", "556", ""},
		{"a 554 with no original", "", "554", "material_document_reversal_check"},
		{"a 556 with no original", "", "556", "material_document_reversal_check"},
		{"a 556 reversing a 553", "553", "556", "a reversal is of its original"},
		{"a 553 reversing a 552", "552", "553", "material_document_reversal_check"},
		{"a 557", "", "557", "material_document_movement_type_check"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := inventoryScene{tenant: id(), company: id(), doc: id()}
			var steps []stmt
			var of any
			if c.original != "" {
				steps, of = []stmt{step(transferDocument, s.tenant, s.doc, s.company, "MD1", c.original, nil)}, s.doc
			}
			steps = append(steps, step(transferDocument, s.tenant, id(), s.company, "MD2", c.mt, of))
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, steps...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestScrappingFromStockTypesDownRefused: 000590's down refuses while a
// scrapping out of quality inspection or blocked stock, or its reversal,
// exists, reading every tenant's rows (06 §6.4: a down loses no data).
func TestScrappingFromStockTypesDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000590_scrapping_from_stock_types").Down
	for _, mt := range []string{"553", "555"} {
		t.Run(mt, func(t *testing.T) {
			s := inventoryScene{tenant: id(), company: id(), doc: id()}
			downRefused(t, down, s.tenant, []stmt{step(transferDocument, s.tenant, s.doc, s.company, "MD1", mt, nil)},
				"scrappings out of quality inspection or blocked stock exist")
		})
	}
}
