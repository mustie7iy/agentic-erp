package fixture

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Valued stock through the API, for the tests of what reads it (the
// analytical store's stock, ADR-0044 As built, inventory metrics): a
// plant, a material kept there, approved and valued, and its opening
// stock, each as a person enters it.

// InventoryPermissions are those Plant and Stock need of the person.
var InventoryPermissions = []string{"materials.material.read", "materials.material.write", "tenancy.org.manage", "inventory.movement.post",
	"inventory.valuation.read", "inventory.valuation.write"}

// Inventory gives both companies valuation class 3000 with a stock
// account and an initial entry account (extend for NewWith).
func Inventory(c *config.Config) {
	for _, code := range []string{"1000", "2000"} {
		co := c.Company(code)
		co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "150000", Name: "Inventory", Type: config.Asset},
			config.Account{Number: "391000", Name: "Initial entries of stock", Type: config.Equity})
		co.AccountDetermination.Inventory = append(co.AccountDetermination.Inventory,
			config.InventoryAccounts{ValuationClass: "3000", Stock: "150000", InitialEntry: "391000"})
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

func jsonOf(tb testing.TB, v any) string {
	tb.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatal(fmt.Errorf("fixture: %w", err))
	}
	return string(b)
}
