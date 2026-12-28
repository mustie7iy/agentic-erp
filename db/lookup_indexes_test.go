package db

import (
	"context"
	"testing"
)

// TestLookupIndexes (ADR-0087 As built; migrations 000692 to 000695 and
// 000698 to 000703): the indexes the pick lists of batch numbers, serial
// numbers, business partners, materials and assets find a typed prefix
// with exist, valid (built concurrently, a
// failed build leaves an invalid one), the tenant first, on the column the
// prefix is compared with: in the C collation where the index also gives
// the list's order, with text_pattern_ops where a key gives it.
func TestLookupIndexes(t *testing.T) {
	ctx := context.Background()
	for name, want := range map[string]string{
		"batch_number_prefix":            `CREATE INDEX batch_number_prefix ON inventory.batch USING btree (tenant_id, number COLLATE "C")`,
		"serial_number_prefix":           `CREATE INDEX serial_number_prefix ON inventory.serial USING btree (tenant_id, number COLLATE "C")`,
		"business_partner_number_prefix": `CREATE INDEX business_partner_number_prefix ON partner.business_partner USING btree (tenant_id, number COLLATE "C")`,
		"business_partner_name_prefix":   "CREATE INDEX business_partner_name_prefix ON partner.business_partner USING btree (tenant_id, name_norm text_pattern_ops)",
		"material_number_prefix":         "CREATE INDEX material_number_prefix ON materials.material USING btree (tenant_id, number_norm text_pattern_ops)",
		"material_description_prefix":    "CREATE INDEX material_description_prefix ON materials.material USING btree (tenant_id, description_norm text_pattern_ops)",
		"asset_number_prefix":            "CREATE INDEX asset_number_prefix ON assets.asset USING btree (tenant_id, legal_entity_id, asset_number_norm text_pattern_ops)",
		"asset_description_prefix":       "CREATE INDEX asset_description_prefix ON assets.asset USING btree (tenant_id, legal_entity_id, description_norm text_pattern_ops)",
		"material_number_order":          `CREATE INDEX material_number_order ON materials.material USING btree (tenant_id, number COLLATE "C")`,
		"asset_number_order":             `CREATE INDEX asset_number_order ON assets.asset USING btree (tenant_id, legal_entity_id, asset_number COLLATE "C")`,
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
