package analytics

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The stock (datasets stock_values and stock_quantities v1; ADR-0082 S1d,
// ADR-0044 As built, inventory metrics): one fact per material valuation in
// a plant, as GET /v1/material-valuations lists it, of its valuated stock
// as it is now, stock in transit to the plant included: its value in the
// company's local currency in stock_values, its quantity in the
// material's base unit in stock_quantities. A fact holds one measure, so
// the quantity is a table of its own; its unit takes the place of a
// currency, and two units are never added together (mixed). Each is dated
// the UTC day its valuation last changed (changed_on), which says how far
// the data reaches; the stock metrics break down by neither that date nor
// its fiscal periods, a valuation being today's stock, not a posting of
// that day.

const (
	stockValues     = "stock_values"
	stockQuantities = "stock_quantities"
)

// quantityDatasets are the fact tables whose amounts are quantities in a
// unit (the contract's unit role, TestQuantityDatasets): a sum of one is a
// quantity metric, and only such a sum is (checkSourceMetric).
var quantityDatasets = []string{movementQuantities, stockQuantities}

// todayDatasets are the fact tables of the stock as it is now: a metric
// over them names no date or fiscal period (checkToday).
var todayDatasets = []string{stockValues, stockQuantities}

// placeDimensions say where a quantity of the stock's movements is held
// (ADR-0044 As built V550), which no value and no valuation is kept by.
var placeDimensions = []string{"storage_location", "batch", "stock_type"}

// notHeldBy is why a metric does not break down or filter by d, when d
// says where stock is held: a value is kept per material and plant (its
// valuation, SAP MBEW), so a value by storage location, batch or stock
// type would be invented, and the stock now is read from the valuations
// too; the movements' quantity is the figure kept there. "" for any other
// dimension.
func notHeldBy(d string) string {
	if !slices.Contains(placeDimensions, d) {
		return ""
	}
	return ": the stock's value is kept per material and plant (its valuation), not by storage location, batch or stock type, " +
		"and stock_quantity is read from the valuations; stock_quantity_as_at is (the stock now without a key date)"
}

// valuation is a material's valuation in a plant as the API lists it.
type valuation struct {
	ID                  string
	MaterialID          string `json:"material_id"`
	MaterialNumber      string `json:"material_number"`
	MaterialDescription string `json:"material_description"`
	PlantCode           string `json:"plant_code"`
	CompanyCode         string `json:"company_code"`
	Quantity            struct{ Value, Unit string }
	Value               amount
	UpdatedAt           time.Time `json:"updated_at"`
}

// material is a material as the API lists it: its number, default
// description and group, which the valuations do not name all of.
type material struct {
	ID, Number, Description string
	MaterialGroup           string `json:"material_group"`
}

// materialsOf is the materials by id, read once for whatever needs them:
// the spend lines' groups, then the stock.
func (s Source) materialsOf(ctx context.Context, b *factBuilder) (map[string]material, error) {
	if b.materials != nil {
		return b.materials, nil
	}
	list, err := apitools.List[material](ctx, s.API, "/v1/materials", nil)
	if err != nil {
		return nil, err
	}
	b.materials = make(map[string]material, len(list))
	for _, m := range list {
		b.materials[m.ID] = m
	}
	return b.materials, nil
}

// addInventory adds the stock as it is now and its movements to the
// tables it builds, after the materials are read once for both (or for
// the spend already): the
// valuations, then the material documents and the revaluations, as
// FactDatasets orders their permissions.
func (s Source) addInventory(ctx context.Context, b *factBuilder) error {
	if !slices.ContainsFunc([]string{stockValues, stockQuantities, movementValues, movementQuantities}, s.builds) {
		return nil
	}
	materials, err := s.materialsOf(ctx, b)
	if err != nil {
		return err
	}
	if err := s.addStock(ctx, b, materials); err != nil {
		return err
	}
	return s.addMovements(ctx, b, materials)
}

// addStock adds every valuation the caller may read to the stock tables
// it builds: the API's list holds the valuations of the companies the
// caller may act in.
func (s Source) addStock(ctx context.Context, b *factBuilder, materials map[string]material) error {
	if !s.builds(stockValues) && !s.builds(stockQuantities) {
		return nil
	}
	valuations, err := apitools.List[valuation](ctx, s.API, "/v1/material-valuations", nil)
	if err != nil {
		return err
	}
	for _, v := range valuations {
		if err := b.addValuation(s, v, materials[v.MaterialID].MaterialGroup); err != nil {
			return fmt.Errorf("material valuation %s: %w", v.ID, err)
		}
	}
	return nil
}

// addValuation adds a valuation's value and quantity, as facts of the
// tables the source builds.
func (b *factBuilder) addValuation(s Source, v valuation, group string) error {
	dims := map[string]string{"company": v.CompanyCode, "plant": v.PlantCode, "material": v.MaterialNumber,
		"material_description": v.MaterialDescription, "material_group": group}
	b.calendarOn(dims, "changed_on", v.UpdatedAt.UTC())
	if s.builds(stockValues) {
		value, err := b.minor(v.Value)
		if err != nil {
			return err
		}
		b.f.Tables[stockValues] = append(b.f.Tables[stockValues], Fact{ID: v.ID, Dims: withDim(dims, "currency", v.Value.Currency),
			Amount: value, Currency: v.Value.Currency})
	}
	if s.builds(stockQuantities) {
		// Exactly: the API writes a quantity with at most six decimals.
		qty, err := money.ParseDecimal(v.Quantity.Value, QuantityScale)
		if err != nil {
			return fmt.Errorf("quantity %s %s: %w", v.Quantity.Value, v.Quantity.Unit, err)
		}
		b.f.Tables[stockQuantities] = append(b.f.Tables[stockQuantities], Fact{ID: v.ID, Dims: withDim(dims, "unit", v.Quantity.Unit),
			Amount: qty, Unit: v.Quantity.Unit})
	}
	return nil
}

// withDim is a copy of dims with the dimension set: the two tables' facts
// share the valuation's dimensions but for their currency or unit.
func withDim(dims map[string]string, name, value string) map[string]string {
	out := maps.Clone(dims)
	out[name] = value
	return out
}
