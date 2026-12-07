package fixture

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Valued stock through the API, for the tests of what reads it (the
// analytical store's stock, ADR-0044 As built, inventory metrics): a
// plant, a material kept there, approved and valued, and its opening
// stock, each as a person enters it.

// InventoryPermissions are those Plant and Stock need of the person.
var InventoryPermissions = []string{"materials.material.read", "materials.material.write", "tenancy.org.manage", "inventory.movement.post",
	"inventory.valuation.read", "inventory.valuation.write"}

// Inventory gives both companies valuation class 3000 with a stock
// account, an initial entry account and a revaluation account, for a
// price change of stock (extend for NewWith).
func Inventory(c *config.Config) {
	for _, code := range []string{"1000", "2000"} {
		co := c.Company(code)
		co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "150000", Name: "Inventory", Type: config.Asset},
			config.Account{Number: "391000", Name: "Initial entries of stock", Type: config.Equity},
			config.Account{Number: "541000", Name: "Revaluation of stock", Type: config.Expense})
		co.AccountDetermination.Inventory = append(co.AccountDetermination.Inventory,
			config.InventoryAccounts{ValuationClass: "3000", Stock: "150000", InitialEntry: "391000", Revaluation: "541000"})
	}
}

// Plant creates an active plant of the legal entity and an active
// storage location in it, both of the code, and returns their ids.
func (e Env) Plant(tb testing.TB, legalEntity uuid.UUID, code string) (plant, location uuid.UUID) {
	tb.Helper()
	plant = e.orgUnit(tb, legalEntity, "plant", code, nil)
	return plant, e.orgUnit(tb, legalEntity, "storage_location", code+"S", &plant)
}

func (e Env) orgUnit(tb testing.TB, legalEntity uuid.UUID, kind, code string, parent *uuid.UUID) uuid.UUID {
	tb.Helper()
	body := map[string]any{"legal_entity_id": legalEntity, "kind": kind, "code": code, "name": "Unit " + code}
	if parent != nil {
		body["parent_id"] = *parent
	}
	got, _ := e.Must(201, "POST", "/v1/org-units", jsonOf(tb, body), "")
	id := got["id"].(string)
	e.Must(200, "POST", "/v1/org-units/"+id+":activate", "", `"1"`)
	return uuid.MustParse(id)
}

// StockItem is a material Stock creates: its description, base unit and
// group, its price control and price per base unit in the company's
// currency, and the opening stock entered in its base unit.
type StockItem struct {
	Description, Unit, Group string
	Control, Price, Currency string
	Quantity                 string
}

// Stock creates the material of the legal entity kept at the plant's
// storage location, has it approved, values it in the plant under class
// 3000 and enters its opening stock (561), and returns its id and number.
func (e Env) Stock(tb testing.TB, legalEntity, plant, location uuid.UUID, s StockItem) (id, number string) {
	tb.Helper()
	m, _ := e.Must(201, "POST", "/v1/materials", jsonOf(tb, map[string]any{"legal_entity_id": legalEntity, "description": s.Description,
		"base_unit": s.Unit, "material_type": "trading_good", "material_group": s.Group, "confirm_duplicate": true,
		"plants": []any{map[string]any{"plant_id": plant, "storage_location_ids": []any{location}}}}), "")
	e.Approve(tb, m["pending_change_id"].(string))
	id, number = m["id"].(string), m["number"].(string)
	e.Must(201, "POST", "/v1/material-valuations", jsonOf(tb, map[string]any{"material_id": id, "plant_id": plant, "valuation_class": "3000",
		"price_control": s.Control, "price": map[string]any{"amount": s.Price, "currency": s.Currency}}), "")
	e.Must(201, "POST", "/v1/material-documents", jsonOf(tb, map[string]any{"movement_type": "561", "items": []any{map[string]any{"material_id": id,
		"plant_id": plant, "storage_location_id": location, "quantity": map[string]any{"value": s.Quantity, "unit": s.Unit}}}}), "")
	return id, number
}

// StockVolume writes documents material documents of the legal entity in
// bulk, for the budget tests of the stock's movements (V549): each of one
// line of one of the materials at the plant's location, posted on one of
// the 700 days from 1 January 2025, the odd ones a receipt (501) of 2 at
// 5.00 EUR, the even ones an issue to a cost center (201) of 1 at 2.50
// EUR. They are written without the tables' triggers, so no stock or
// valuation follows them: the stock's movements are read from the
// documents alone.
func (e Env) StockVolume(tb testing.TB, legalEntity, plant, location uuid.UUID, materials []string, documents int) {
	tb.Helper()
	pgtest.Unguarded(tb, `WITH d AS (INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type,
			posting_date, currency, created_by)
		SELECT $1::text::uuid, md5($1::text || 'md' || n)::uuid, $2, extract(year FROM DATE '2025-01-01' + n % 700), 'V' || n,
			CASE n % 2 WHEN 1 THEN '501' ELSE '201' END, DATE '2025-01-01' + n % 700, 'EUR', $3
		FROM generate_series(1, $4::int) n)
		INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id, quantity,
			entry_quantity, entry_uom_code, amount)
		SELECT $1::text::uuid, md5($1::text || 'md' || n)::uuid, 1, 1, ($5::uuid[])[n % cardinality($5::uuid[]) + 1], $6, $7,
			CASE n % 2 WHEN 1 THEN 2 ELSE -1 END, CASE n % 2 WHEN 1 THEN 2 ELSE 1 END, 'EA', CASE n % 2 WHEN 1 THEN 500 ELSE -250 END
		FROM generate_series(1, $4::int) n`, e.Tenant.ID.String(), legalEntity, e.Tenant.Human.ID, documents, materials, plant, location)
	// The planner's statistics as autovacuum would leave them after such a
	// load, so a read is planned for the volume rather than for empty
	// tables.
	pgtest.Unguarded(tb, `ANALYZE inventory.material_document, inventory.movement`)
}

func jsonOf(tb testing.TB, v any) string {
	tb.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatal(fmt.Errorf("fixture: %w", err))
	}
	return string(b)
}

// QuantityRows are an analytics query's rows whose last cell is a
// quantity, each "cell cell … quantity" with the quantity's trailing
// zeros cut, rows of nothing left out, sorted: what a stock view holds
// (ADR-0044 As built V550), comparable with what a test expects whatever
// order the query answers in.
func QuantityRows(res map[string]any) []string {
	var out []string
	for _, r := range res["rows"].([]any) {
		var cells []string
		for _, c := range r.([]any) {
			cells = append(cells, fmt.Sprint(c.(map[string]any)["value"]))
		}
		qty := cells[len(cells)-1]
		if strings.Contains(qty, ".") { // "10" keeps its zero
			qty = strings.TrimSuffix(strings.TrimRight(qty, "0"), ".")
		}
		if qty != "0" && qty != "-0" {
			out = append(out, strings.Join(append(cells[:len(cells)-1], qty), " "))
		}
	}
	slices.Sort(out)
	return out
}

// TenantUnit adds the tenant's own unit code, counted whole and of no
// dimension (a carton), and gives material it as an alternative unit of
// numerator base units (ADR-0082 As built V336). Both are written in the
// tenant's session, as the API writes them: materials.unit_known reads a
// tenant's units under row-level security, so a write naming one outside
// it is refused.
func (e Env) TenantUnit(tb testing.TB, code string, material uuid.UUID, numerator int32) {
	tb.Helper()
	pgtest.Exec(tb, `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, created_by, updated_by)
		SELECT $1, gen_random_uuid(), $2, $2, 0, $3, $3 FROM `+asTenant, e.Tenant.ID, code, e.Tenant.Human.ID)
	pgtest.Exec(tb, `INSERT INTO materials.unit_conversion (tenant_id, material_id, uom_code, numerator, denominator, created_by)
		SELECT $1, $2, $3, $4, 1, $5 FROM `+asTenant, e.Tenant.ID, material, code, numerator, e.Tenant.Human.ID)
}
