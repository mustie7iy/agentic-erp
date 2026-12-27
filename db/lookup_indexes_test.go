package db

import (
	"context"
	"testing"
)

// TestLookupIndexes (ADR-0087 As built; migrations 000691 to 000694): the
// indexes the pick lists of batch numbers, serial numbers and business
// partners find a typed prefix with exist, valid (built concurrently, a
// failed build leaves an invalid one), the tenant first, on the column the
// prefix is compared with: in the C collation where the index also gives
// the list's order, with text_pattern_ops where a key gives it.
func TestLookupIndexes(t *testing.T) {
	ctx := context.Background()
	for name, want := range map[string]string{
		"batch_number_prefix":            `CREATE INDEX batch_number_prefix ON inventory.batch USING btree (tenant_id, number COLLATE "C")`,
		"serial_number_prefix":           `CREATE INDEX serial_number_prefix ON inventory.serial USING btree (tenant_id, number COLLATE "C")`,
		"business_partner_number_prefix": "CREATE INDEX business_partner_number_prefix ON partner.business_partner USING btree (tenant_id, number text_pattern_ops)",
		"business_partner_name_prefix":   "CREATE INDEX business_partner_name_prefix ON partner.business_partner USING btree (tenant_id, name_norm text_pattern_ops)",
	} {
		t.Run(name, func(t *testing.T) {
			var def string
			var valid bool
			if err := testDB.QueryRow(ctx, `SELECT x.indexdef, i.indisvalid FROM pg_indexes x JOIN pg_index i
				ON i.indexrelid = (quote_ident(x.schemaname) || '.' || quote_ident(x.indexname))::regclass WHERE x.indexname = $1`, name).Scan(&def, &valid); err != nil {
				t.Fatalf("index %s: %v", name, err)
			}
			if def != want {
				t.Errorf("index %s: got %q, want %q", name, def, want)
			}
			if !valid {
				t.Errorf("index %s valid: got false, want true", name)
			}
		})
	}
}
