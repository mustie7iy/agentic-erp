package inventory

import (
	"strings"
	"testing"
)

// TestDueSelectUnchanged (batch 104S integration): the counts due's query,
// put together from the fragments the count calendar shares (S2c4), is
// the query it was before them, white space aside, so the due list reads
// what it read; since S2d5 an item handed to a recount document is not
// its posted document's count, and since V356 only an item of
// unrestricted stock is a material's last cycle count.
func TestDueSelectUnchanged(t *testing.T) {
	before := `SELECT id, legal_entity_id, plant_id, storage_location_id, material_id, indicator_id, code, interval_days, last_id, last_number,
		last_date, due_on FROM (
	SELECT s.id, s.legal_entity_id, s.plant_id, s.storage_location_id, s.material_id, a.indicator_id, i.code, i.interval_days,
		l.id AS last_id, l.number AS last_number, l.document_date AS last_date, l.document_date + i.interval_days AS due_on,
		coalesce(l.document_date + i.interval_days, '-infinity'::date) AS due_key
	FROM inventory.stock s
	JOIN inventory.cycle_count_material a ON a.tenant_id = s.tenant_id AND a.plant_id = s.plant_id AND a.material_id = s.material_id
		AND a.status = 'active'
	JOIN inventory.cycle_count_indicator i ON i.tenant_id = a.tenant_id AND i.id = a.indicator_id
	LEFT JOIN LATERAL (SELECT d.id, d.number, d.document_date FROM inventory.count_item c
			JOIN inventory.count_document d ON d.tenant_id = c.tenant_id AND d.id = c.count_document_id
			WHERE c.tenant_id = s.tenant_id AND c.material_id = s.material_id AND c.plant_id = s.plant_id AND c.storage_location_id = s.storage_location_id
				AND d.status = 'posted' AND c.recount_document_id IS NULL AND c.stock_type = 'unrestricted'
			ORDER BY d.document_date DESC, d.created_at DESC, d.id DESC LIMIT 1) l ON true
	WHERE s.plant_id = $1 AND s.quantity <> 0 AND ($2::uuid IS NULL OR s.storage_location_id = $2) AND ($3::uuid IS NULL OR a.indicator_id = $3)
		AND NOT EXISTS (SELECT FROM inventory.count_item o WHERE o.tenant_id = s.tenant_id AND o.material_id = s.material_id AND o.plant_id = s.plant_id
			AND o.storage_location_id = s.storage_location_id AND o.open)) x
	WHERE x.due_key <= $4`
	if got, want := strings.Join(strings.Fields(dueSelect), " "), strings.Join(strings.Fields(before), " "); got != want {
		t.Errorf("the counts due's query:\ngot  %s\nwant %s", got, want)
	}
}
