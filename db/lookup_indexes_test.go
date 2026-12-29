package db

import (
	"context"
	"testing"
)

// TestLookupIndexes (ADR-0087 As built; migrations 000692 to 000695,
// 000698 to 000703 and 000705 to 000710): the indexes the pick lists of
// batch numbers, serial numbers, business partners, materials, assets and
// item keys find a typed prefix with, and those the languages of the
// materials' descriptions are found by, exist, valid (built concurrently, a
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
		// Lane lkk (000705 to 000710): the item keys of the price records and
		// of the active catalog items, and the languages of the materials'
		// descriptions.
		"price_item_key_prefix":         "CREATE INDEX price_item_key_prefix ON sales.price USING btree (tenant_id, item_key_norm text_pattern_ops)",
		"price_item_key_order":          `CREATE INDEX price_item_key_order ON sales.price USING btree (tenant_id, item_key COLLATE "C", legal_entity_id)`,
		"catalog_item_key_prefix":       "CREATE INDEX catalog_item_key_prefix ON procurement.catalog_item USING btree (tenant_id, item_key_norm text_pattern_ops) WHERE (status = 'active'::text)",
		"catalog_item_key_order":        `CREATE INDEX catalog_item_key_order ON procurement.catalog_item USING btree (tenant_id, item_key COLLATE "C", legal_entity_id) WHERE (status = 'active'::text)`,
		"material_default_language":     "CREATE INDEX material_default_language ON materials.material USING btree (tenant_id, description_language)",
		"material_description_language": "CREATE INDEX material_description_language ON materials.material_description USING btree (tenant_id, language) WHERE (removed_at IS NULL)",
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
