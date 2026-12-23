package inventory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// NRV is an item's net realisable value for a key date (V373; IAS 2 ¶6):
// the estimated selling price less the costs of completion and of the
// sale, of a material's valuation in a plant (the valuation area), per
// the valuation's price unit of the base unit in its currency, as the
// price is. A write-down run reads it; nothing else does: the material's
// price and stock value stay as they are (product owner, 2026-12-21).
type NRV struct {
	ID, ValuationID, LegalEntityID, MaterialID, PlantID uuid.UUID
	KeyDate                                             time.Time
	Price                                               money.Minor
	PriceUnit                                           int32
	Currency                                            string
	Exponent                                            int
	Version                                             int32
	CreatedAt, UpdatedAt                                time.Time
	CreatedBy, UpdatedBy                                uuid.UUID
}

// NRVInput is an item's net realisable value as a request enters it.
type NRVInput struct {
	MaterialID, PlantID uuid.UUID
	Price               Amount
}

// nrvLoadInvalid refuses a load whose items are not all values of
// valuations; maxRefusals is how many of its fields it names at most.
const (
	nrvLoadInvalid = "inventory.nrv_load_invalid"
	maxRefusals    = 100
)

const nrvSelect = `SELECT n.id, n.valuation_id, v.legal_entity_id, v.material_id, v.plant_id, n.key_date, n.price, v.price_unit, v.currency,
		c.exponent, n.version, n.created_at, n.created_by, n.updated_at, n.updated_by
	FROM inventory.net_realizable_value n JOIN inventory.valuation v ON v.tenant_id = n.tenant_id AND v.id = n.valuation_id
		JOIN ref.currency c ON c.code = v.currency`

func scanNRV(row pgx.Row) (NRV, error) {
	var n NRV
	err := row.Scan(&n.ID, &n.ValuationID, &n.LegalEntityID, &n.MaterialID, &n.PlantID, &n.KeyDate, &n.Price, &n.PriceUnit, &n.Currency, &n.Exponent,
		&n.Version, &n.CreatedAt, &n.CreatedBy, &n.UpdatedAt, &n.UpdatedBy)
	return n, errs.Wrapf(err, "scan net realisable value")
}

// nrvTarget is the valuation an item's value is entered for.
type nrvTarget struct {
	valuation, company uuid.UUID
	currency           string
	exponent           int
}

// nrvItem is an item checked: its valuation and value in minor units.
type nrvItem struct {
	valuation uuid.UUID
	price     money.Minor
	currency  string
	exponent  int
}

// LoadNRV enters the net realisable values of items for a key date
// (V373, ADR-0082 As built V373): every item is checked first, and if any
// is wrong nothing is written (422 inventory.nrv_load_invalid naming each
// wrong field, at most 100); an item's value replaces the one entered for
// its valuation and key date at a new version, and one given again
// unchanged is left as it is. Each value written is audited. Answers the
// request's values in its order.
func (e *Endpoints) LoadNRV(ctx context.Context, keyDate time.Time, in []NRVInput) ([]NRV, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	a, err := access(ctx)
	if err != nil {
		return nil, err
	}
	targets, err := nrvTargets(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	items, err := checkNRV(in, targets, a)
	if err != nil {
		return nil, err
	}
	if err := e.writeNRV(ctx, tx, p, keyDate, items); err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.valuation
	}
	rows, _ := tx.Query(ctx, nrvSelect+` WHERE n.key_date = $1 AND n.valuation_id = ANY($2)`, keyDate, ids)
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NRV, error) { return scanNRV(r) })
	if err != nil {
		return nil, fmt.Errorf("inventory: read %d net realisable values: %w", len(ids), err)
	}
	byValuation := make(map[uuid.UUID]NRV, len(got))
	for _, n := range got {
		byValuation[n.ValuationID] = n
	}
	out := make([]NRV, len(items))
	for i, it := range items {
		out[i] = byValuation[it.valuation]
	}
	return out, nil
}

// nrvTargets reads the valuations of the items' materials in their
// plants, by material and plant, whatever their companies.
func nrvTargets(ctx context.Context, tx pgx.Tx, in []NRVInput) (map[[2]uuid.UUID]nrvTarget, error) {
	ms, plants := make([]uuid.UUID, len(in)), make([]uuid.UUID, len(in))
	for i, it := range in {
		ms[i], plants[i] = it.MaterialID, it.PlantID
	}
	rows, _ := tx.Query(ctx, `SELECT v.material_id, v.plant_id, v.id, v.legal_entity_id, v.currency, c.exponent
		FROM inventory.valuation v JOIN ref.currency c ON c.code = v.currency
			JOIN unnest($1::uuid[], $2::uuid[]) AS i(material_id, plant_id) ON i.material_id = v.material_id AND i.plant_id = v.plant_id`, ms, plants)
	out := map[[2]uuid.UUID]nrvTarget{}
	var m, plant uuid.UUID
	var t nrvTarget
	_, err := pgx.ForEachRow(rows, []any{&m, &plant, &t.valuation, &t.company, &t.currency, &t.exponent}, func() error {
		out[[2]uuid.UUID{m, plant}] = t
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: valuations of %d net realisable values: %w", len(in), err)
	}
	return out, nil
}

// checkNRV checks every item, naming each wrong field: an item names the
// material and plant of a valuation of a company the caller may act in,
// once, and an amount in its currency, not negative.
func checkNRV(in []NRVInput, targets map[[2]uuid.UUID]nrvTarget, a authz.Access) ([]nrvItem, error) {
	var bad []problem.FieldError
	refuse := func(i int, field, message string) {
		if len(bad) < maxRefusals {
			bad = append(bad, problem.FieldError{Field: fmt.Sprintf("items[%d].%s", i, field), Code: "invalid", Message: message})
		}
	}
	seen := map[[2]uuid.UUID]bool{}
	items := make([]nrvItem, 0, len(in))
	for i, it := range in {
		key := [2]uuid.UUID{it.MaterialID, it.PlantID}
		t, ok := targets[key]
		switch {
		case seen[key]:
			refuse(i, "plant_id", "the material in this plant is named once")
		case !ok || !a.Allows(t.company):
			refuse(i, "plant_id", "no valuation of the material in this plant of a company you can act in")
		case it.Price.Currency != t.currency:
			refuse(i, "price.currency", "the company's currency "+t.currency)
		default:
			price, err := money.ParseAmount(it.Price.Value, t.exponent)
			switch {
			case err != nil:
				refuse(i, "price.amount", fmt.Sprintf("an amount with %d decimals", t.exponent))
			case price < 0:
				refuse(i, "price.amount", "zero or more")
			default:
				items = append(items, nrvItem{valuation: t.valuation, price: price, currency: t.currency, exponent: t.exponent})
			}
		}
		seen[key] = true
	}
	if len(bad) > 0 {
		return nil, problem.Unprocessable(nrvLoadInvalid, "Some items are not net realisable values of valuations; nothing was written.", bad...)
	}
	return items, nil
}

// writeNRV writes the items' values: each valuation's value for the key
// date is created, or changed at a new version when it differs, in the
// valuations' order, so that two loads of the same items wait for each
// other rather than deadlock. Each value written is audited with the
// value it replaced, read under its row lock first (a value two loads
// create at once is audited by the second as a change at version 2,
// without the first's value).
func (e *Endpoints) writeNRV(ctx context.Context, tx pgx.Tx, p reqctx.Principal, keyDate time.Time, items []nrvItem) error {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b nrvItem) int { return slices.Compare(a.valuation[:], b.valuation[:]) })
	ids, valuations, prices := make([]uuid.UUID, len(sorted)), make([]uuid.UUID, len(sorted)), make([]int64, len(sorted))
	for i, it := range sorted {
		ids[i], valuations[i], prices[i] = uuid.Must(uuid.NewV7()), it.valuation, int64(it.price)
	}
	rows, _ := tx.Query(ctx, `SELECT valuation_id, price FROM inventory.net_realizable_value WHERE key_date = $1 AND valuation_id = ANY($2)
		ORDER BY valuation_id FOR UPDATE`, keyDate, valuations)
	before := map[uuid.UUID]money.Minor{}
	var v uuid.UUID
	var price money.Minor
	if _, err := pgx.ForEachRow(rows, []any{&v, &price}, func() error { before[v] = price; return nil }); err != nil {
		return fmt.Errorf("inventory: net realisable values entered for %s: %w", keyDate.Format(time.DateOnly), err)
	}
	rows, _ = tx.Query(ctx, `INSERT INTO inventory.net_realizable_value AS n (tenant_id, id, valuation_id, key_date, price, created_by, updated_by)
			SELECT $1, i.id, i.valuation_id, $2, i.price, $3, $3 FROM unnest($4::uuid[], $5::uuid[], $6::bigint[]) WITH ORDINALITY AS i(id, valuation_id, price, o)
			ORDER BY i.o
		ON CONFLICT ON CONSTRAINT net_realizable_value_once DO UPDATE SET price = EXCLUDED.price, version = n.version + 1, updated_by = EXCLUDED.updated_by
			WHERE n.price <> EXCLUDED.price
		RETURNING n.id, n.valuation_id, n.price, n.version`, p.TenantID, keyDate, p.ID, ids, valuations, prices)
	written := map[uuid.UUID]NRV{}
	var w NRV
	if _, err := pgx.ForEachRow(rows, []any{&w.ID, &w.ValuationID, &w.Price, &w.Version}, func() error { written[w.ValuationID] = w; return nil }); err != nil {
		return fmt.Errorf("inventory: write %d net realisable values for %s: %w", len(sorted), keyDate.Format(time.DateOnly), err)
	}
	// Recorded in valuation order, not RETURNING's, which is unspecified;
	// each error names its action.
	var audited []error
	for _, it := range sorted {
		n, ok := written[it.valuation]
		if !ok {
			continue // unchanged: nothing written, nothing to record
		}
		detail := map[string]any{"valuation_id": n.ValuationID, "key_date": keyDate.Format(time.DateOnly),
			"price": money.EventAmount(n.Price, it.currency, it.exponent), "version": n.Version}
		if b, ok := before[n.ValuationID]; ok {
			detail["price_before"] = money.EventAmount(b, it.currency, it.exponent)
		}
		audited = append(audited, audit.Record(ctx, "inventory.net_realizable_value.enter", "inventory.net_realizable_value", n.ID, detail))
	}
	return errors.Join(audited...)
}
