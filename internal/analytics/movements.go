package analytics

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mustie7iy/agentic-erp/analytics/datasets"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The stock's movements (datasets stock_movement_values and
// stock_movement_quantities v1; ADR-0044 As built V549): one fact per line
// of a material document that moved stock on a valuation, as GET
// /v1/material-documents lists it, its value in stock_movement_values and
// its quantity in stock_movement_quantities, and one per revaluation, as
// GET /v1/material-revaluations lists it, in stock_movement_values alone,
// each dated the day it was posted on. A valuation starts empty, so the
// facts posted up to a day add up to its stock as at the end of that day
// (Query.KeyDate); with none, to the stock now (stock_values). A
// document posted before materials were valued is in no valuation (its
// lines' amounts are absent) and is left out of both.

const (
	movementValues     = "stock_movement_values"
	movementQuantities = "stock_movement_quantities"
)

// materialDocument is a material document as the API lists it, with the
// lines whose value and quantity it moved.
type materialDocument struct {
	ID           string
	CompanyCode  string `json:"company_code"`
	MovementType string `json:"movement_type"`
	PostingDate  string `json:"posting_date"`
	Lines        []documentLine
}

// documentLine is a line of a material document as the API lists it; its
// amount is absent on a document posted before materials were valued, its
// batch on a line of a material not managed in batches.
type documentLine struct {
	LineNo              int    `json:"line_no"`
	MaterialID          string `json:"material_id"`
	PlantCode           string `json:"plant_code"`
	StorageLocationCode string `json:"storage_location_code"`
	BatchNumber         string `json:"batch_number"`
	StockType           string `json:"stock_type"`
	InTransit           bool   `json:"in_transit"`
	Quantity            struct{ Value, Unit string }
	Amount              *amount
}

// kind is the document's lines' movement kind: a stock transport order's
// receipt is told by a line in transit (datasets.MovementKind).
func (d materialDocument) kind() string {
	return datasets.MovementKind(d.MovementType, slices.ContainsFunc(d.Lines, func(l documentLine) bool { return l.InTransit }))
}

// revaluation is a valuation's revaluation as the API lists it.
type revaluation struct {
	ID          string
	MaterialID  string `json:"material_id"`
	PlantCode   string `json:"plant_code"`
	CompanyCode string `json:"company_code"`
	PostingDate string `json:"posting_date"`
	Kind        string
	Amount      amount
}

// addMovements adds every material document's lines and, for the values,
// every revaluation the caller may read to the tables it builds: the API's
// lists hold those of the companies the caller may act in.
func (s Source) addMovements(ctx context.Context, b *factBuilder, materials map[string]material) error {
	if !s.builds(movementValues) && !s.builds(movementQuantities) {
		return nil
	}
	docs, err := apitools.List[materialDocument](ctx, s.API, "/v1/material-documents", nil)
	if err != nil {
		return err
	}
	for _, d := range docs {
		if err := b.addDocument(s, d, materials); err != nil {
			return fmt.Errorf("material document %s: %w", d.ID, err)
		}
	}
	if !s.builds(movementValues) {
		return nil
	}
	revaluations, err := apitools.List[revaluation](ctx, s.API, "/v1/material-revaluations", nil)
	if err != nil {
		return err
	}
	for _, r := range revaluations {
		if err := b.addRevaluation(r, materials[r.MaterialID]); err != nil {
			return fmt.Errorf("material revaluation %s: %w", r.ID, err)
		}
	}
	return nil
}

// addDocument adds a document's lines that moved value on a valuation,
// as facts of the tables the source builds.
func (b *factBuilder) addDocument(s Source, d materialDocument, materials map[string]material) error {
	day, err := time.Parse(time.DateOnly, d.PostingDate)
	if err != nil {
		return fmt.Errorf("posting date: %w", err)
	}
	kind := d.kind()
	for _, l := range d.Lines {
		if l.Amount == nil {
			continue
		}
		dims := b.movementDims(d.CompanyCode, l.PlantCode, materials[l.MaterialID], d.MovementType, kind, day)
		if s.builds(movementValues) {
			value, err := b.minor(*l.Amount)
			if err != nil {
				return fmt.Errorf("line %d: %w", l.LineNo, err)
			}
			b.f.Tables[movementValues] = append(b.f.Tables[movementValues], Fact{ID: d.ID, Dims: withDim(dims, "currency", l.Amount.Currency),
				Amount: value, Currency: l.Amount.Currency})
		}
		if s.builds(movementQuantities) {
			// Exactly: the API writes a quantity with at most six decimals.
			qty, err := money.ParseDecimal(l.Quantity.Value, QuantityScale)
			if err != nil {
				return fmt.Errorf("line %d: quantity %s %s: %w", l.LineNo, l.Quantity.Value, l.Quantity.Unit, err)
			}
			b.f.Tables[movementQuantities] = append(b.f.Tables[movementQuantities], Fact{ID: d.ID, Dims: l.place(withDim(dims, "unit", l.Quantity.Unit)),
				Amount: qty, Unit: l.Quantity.Unit})
		}
	}
	return nil
}

// place sets on a quantity's dimensions where the line holds it: its
// storage location, batch and stock type, a line in transit at no
// location and of stock type in_transit (datasets.StockPlace; ADR-0044 As
// built V550).
func (l documentLine) place(dims map[string]string) map[string]string {
	dims["storage_location"], dims["stock_type"] = datasets.StockPlace(l.StorageLocationCode, l.StockType, l.InTransit)
	dims["batch"] = l.BatchNumber
	return dims
}

// addRevaluation adds a revaluation's value to stock_movement_values.
func (b *factBuilder) addRevaluation(r revaluation, m material) error {
	day, err := time.Parse(time.DateOnly, r.PostingDate)
	if err != nil {
		return fmt.Errorf("posting date: %w", err)
	}
	value, err := b.minor(r.Amount)
	if err != nil {
		return err
	}
	dims := b.movementDims(r.CompanyCode, r.PlantCode, m, "", r.Kind, day)
	dims["currency"] = r.Amount.Currency
	b.f.Tables[movementValues] = append(b.f.Tables[movementValues], Fact{ID: r.ID, Dims: dims, Amount: value, Currency: r.Amount.Currency})
	return nil
}

// movementDims are a movement's dimensions: its company, plant and
// material, by its number, default description and group as they are
// now, its movement type and kind, and its posting date with the fiscal
// periods it falls in.
func (b *factBuilder) movementDims(company, plant string, m material, movementType, kind string, day time.Time) map[string]string {
	dims := map[string]string{"company": company, "plant": plant, "material": m.Number, "material_description": m.Description,
		"material_group": m.MaterialGroup, "movement_type": movementType, "movement_kind": kind}
	b.calendarOn(dims, "posting_date", day)
	return dims
}
