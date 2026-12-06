package materials

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The tenant's own units of measure (ADR-0082 As built V336; SAP's T006
// maintained in CUNI with its ISO code, from memory): beside the
// platform's standard units (ref.unit_of_measure), a tenant adds units of
// its own, such as a carton of twelve, which materials and documents then
// name as they name a standard one (migration 000572: the foreign keys to
// the standard units became materials.unit_known, which takes the
// tenant's too). A unit is changed in its name, its external code and
// whether it is retired; it is removed only while nothing names it
// (materials.unit_in_use), and nothing is deleted.

// Dimensions are what a unit measures, as the standard units' and the
// database's unit_of_measure_dimension_check name them.
var Dimensions = []string{"count", "mass", "length", "area", "volume", "time", "energy"}

// MaxOwnUnits bounds a tenant's own units, so listUnitsOfMeasure answers
// them whole.
const MaxOwnUnits = 500

// OwnUnit is a unit of measure of the tenant's own.
type OwnUnit struct {
	ID                    uuid.UUID
	Code, Name, Dimension string // Dimension "": none
	Decimals              int16
	ExternalCode          string // "": none
	Retired               bool
	Version               int32
	CreatedAt, UpdatedAt  time.Time
	removed               bool
}

const unitColumns = `id, code, name, coalesce(dimension, ''), decimals, coalesce(external_code, ''), retired_at IS NOT NULL, version, created_at,
	updated_at, removed_at IS NOT NULL`

// The statements writing a unit, each returning it (writeUnit).
const (
	insertUnitSQL = `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, dimension, decimals, external_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, nullif($5, ''), $6, nullif($7, ''), $8, $8)`
	// updateUnitSQL: retiring keeps the first retirement's time and
	// person; taking it back into use clears both.
	updateUnitSQL = `UPDATE materials.unit_of_measure SET name = $2, external_code = nullif($3, ''),
			retired_at = CASE WHEN NOT $4 THEN NULL WHEN retired_at IS NULL THEN now() ELSE retired_at END,
			retired_by = CASE WHEN NOT $4 THEN NULL WHEN retired_at IS NULL THEN $5 ELSE retired_by END,
			version = version + 1, updated_at = now(), updated_by = $5
		WHERE id = $1`
	removeUnitSQL = `UPDATE materials.unit_of_measure SET removed_at = now(), removed_by = $2, version = version + 1, updated_at = now(), updated_by = $2
		WHERE id = $1`
)

func scanUnit(row pgx.Row) (OwnUnit, error) {
	var u OwnUnit
	err := row.Scan(&u.ID, &u.Code, &u.Name, &u.Dimension, &u.Decimals, &u.ExternalCode, &u.Retired, &u.Version, &u.CreatedAt, &u.UpdatedAt,
		&u.removed)
	return u, errs.Wrapf(err, "scan unit of measure")
}

func init() {
	taken := func() *problem.Problem {
		return problem.Conflict("materials.unit_taken", "The code is a standard unit's or another unit's of the tenant, a removed one's included.")
	}
	problem.RegisterConstraint("unit_of_measure_code_once", taken)
	problem.RegisterConstraint("unit_of_measure_not_standard", taken)
	problem.RegisterConstraint("unit_of_measure_in_use", func() *problem.Problem {
		return problem.Conflict("materials.unit_in_use", "The unit of measure is named by a material, a measure or a document of the tenant's, "+
			"now or before; it is not removed. Retire it instead: no material is given it anew then.")
	})
}

// ListUnitsOfMeasure implements GET /v1/units-of-measure: the standard
// units by code, then the tenant's own by code, a removed one left out.
func (e *Endpoints) ListUnitsOfMeasure(ctx context.Context) (gen.ListUnitsOfMeasureRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT code, name, coalesce(dimension, '') FROM ref.unit_of_measure ORDER BY code`)
	var code, name, dimension string
	out := &gen.UnitOfMeasureList{Items: []gen.UnitOfMeasure{}}
	if _, err := pgx.ForEachRow(rows, []any{&code, &name, &dimension}, func() error {
		out.Items = append(out.Items, gen.UnitOfMeasure{Code: code, Name: name, Dimension: apitypes.OptText(dimension), Standard: true})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("materials: read the standard units of measure: %w", err)
	}
	rows, _ = tx.Query(ctx, `SELECT `+unitColumns+` FROM materials.unit_of_measure WHERE removed_at IS NULL ORDER BY code`)
	own, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (OwnUnit, error) { return scanUnit(r) })
	if err != nil {
		return nil, fmt.Errorf("materials: read the tenant's units of measure: %w", err)
	}
	for _, u := range own {
		out.Items = append(out.Items, unitAPI(u))
	}
	return out, nil
}

// CreateUnitOfMeasure implements POST /v1/units-of-measure: a unit of the
// tenant's own of a known dimension or none, within MaxOwnUnits, its code
// no standard unit's (unit_of_measure_not_standard) nor another of the
// tenant's (unit_of_measure_code_once); audited.
func (e *Endpoints) CreateUnitOfMeasure(ctx context.Context, req *gen.UnitOfMeasureCreate, _ gen.CreateUnitOfMeasureParams) (gen.CreateUnitOfMeasureRes,
	error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	if d, ok := req.Dimension.Get(); ok && !slices.Contains(Dimensions, d) {
		return nil, problem.Invalid("materials.unknown_dimension", "dimension", d+" is none of "+strings.Join(Dimensions, ", ")+".")
	}
	if err := withinOwnUnitBound(ctx, tx); err != nil {
		return nil, err
	}
	u, err := writeUnit(ctx, tx, "create", req.Code, func(u OwnUnit) map[string]any {
		return map[string]any{"code": u.Code, "name": u.Name, "dimension": u.Dimension, "decimals": u.Decimals, "external_code": u.ExternalCode}
	}, insertUnitSQL, p.TenantID, uuid.Must(uuid.NewV7()), req.Code, req.Name, req.Dimension.Value, req.Decimals, req.ExternalCode.Value, p.ID)
	if err != nil {
		return nil, err
	}
	return &gen.UnitOfMeasureHeaders{ETag: gen.NewOptString(etag.Format(u.Version)), Location: gen.NewOptString("/v1/units-of-measure/" + u.ID.String()),
		Response: unitAPI(u)}, nil
}

// withinOwnUnitBound refuses a unit beyond MaxOwnUnits (removed ones
// count: their codes stay taken), counted under a lock of the tenant's
// units so two additions at once do not both pass the bound.
func withinOwnUnitBound(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('materials.unit_of_measure.' || platform.require_tenant()::text, 0))`); err != nil {
		return fmt.Errorf("materials: lock the tenant's units of measure: %w", err)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM materials.unit_of_measure`).Scan(&n); err != nil {
		return fmt.Errorf("materials: count the tenant's units of measure: %w", err)
	}
	if n >= MaxOwnUnits {
		return problem.Conflict("materials.too_many_units", fmt.Sprintf("The tenant has %d units of measure of its own, the most it may have.", n))
	}
	return nil
}

// GetUnitOfMeasure implements GET /v1/units-of-measure/{id}: a unit of the
// tenant's own, not removed.
func (e *Endpoints) GetUnitOfMeasure(ctx context.Context, params gen.GetUnitOfMeasureParams) (gen.GetUnitOfMeasureRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	u, err := loadUnit(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	return &gen.GetUnitOfMeasureOKHeaders{ETag: gen.NewOptString(etag.Format(u.Version)), Response: unitAPI(u)}, nil
}

// loadUnit reads a unit of the tenant's own, not removed (404 otherwise);
// lock takes its row lock FOR UPDATE, which waits for every row naming it
// that is being written (materials.unit_known holds it FOR SHARE).
func loadUnit(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (OwnUnit, error) {
	q := `SELECT ` + unitColumns + ` FROM materials.unit_of_measure WHERE id = $1`
	if lock {
		q += ` FOR UPDATE`
	}
	u, err := scanUnit(tx.QueryRow(ctx, q, id))
	switch {
	case errors.Is(err, pgx.ErrNoRows) || err == nil && u.removed:
		return OwnUnit{}, problem.NotFoundOf("unit of measure")
	case err != nil:
		return OwnUnit{}, fmt.Errorf("materials: read unit of measure %s: %w", id, err)
	}
	return u, nil
}

// UpdateUnitOfMeasure implements PATCH /v1/units-of-measure/{id}: its
// name, external code and retirement at the caller's version; audited
// with what changed.
func (e *Endpoints) UpdateUnitOfMeasure(ctx context.Context, req *gen.UnitOfMeasureUpdate, params gen.UpdateUnitOfMeasureParams) (gen.UpdateUnitOfMeasureRes,
	error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	was, err := loadUnit(ctx, tx, params.ID, true)
	if err != nil {
		return nil, err
	}
	if err := etag.Check(params.IfMatch, was.Version); err != nil {
		return nil, err
	}
	to := was
	to.Name = req.Name.Or(was.Name)
	if v := apitypes.OptNilString(req.ExternalCode); v != nil {
		to.ExternalCode = ""
		if *v != nil {
			to.ExternalCode = **v
		}
	}
	to.Retired = req.Retired.Or(was.Retired)
	if to == was {
		return nil, problem.Invalid("materials.nothing_to_change", "name", "The change changes nothing of unit "+was.Code+".")
	}
	u, err := writeUnit(ctx, tx, "update", was.Code, func(u OwnUnit) map[string]any {
		return map[string]any{"code": u.Code, "before": ownUnitDetail(was), "after": ownUnitDetail(u)}
	}, updateUnitSQL, was.ID, to.Name, to.ExternalCode, to.Retired, p.ID)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateUnitOfMeasureOKHeaders{ETag: gen.NewOptString(etag.Format(u.Version)), Response: unitAPI(u)}, nil
}

// RemoveUnitOfMeasure implements POST /v1/units-of-measure/{id}:remove: a
// unit nothing names, marked removed at the caller's version; the
// database refuses one named anywhere (unit_of_measure_in_use, 409
// materials.unit_in_use), which it reads under the unit's row lock, so a
// row naming it written at once waits and then finds it removed; audited.
func (e *Endpoints) RemoveUnitOfMeasure(ctx context.Context, params gen.RemoveUnitOfMeasureParams) (gen.RemoveUnitOfMeasureRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	was, err := loadUnit(ctx, tx, params.ID, true)
	if err != nil {
		return nil, err
	}
	if err := etag.Check(params.IfMatch, was.Version); err != nil {
		return nil, err
	}
	u, err := writeUnit(ctx, tx, "remove", was.Code, func(u OwnUnit) map[string]any { return map[string]any{"code": u.Code} },
		removeUnitSQL, was.ID, p.ID)
	if err != nil {
		return nil, err
	}
	return &gen.RemoveUnitOfMeasureOKHeaders{Response: unitAPI(u)}, nil
}

// writeUnit runs the statement writing the unit code, which returns it,
// and records the write's audit, the detail of the unit written.
func writeUnit(ctx context.Context, tx pgx.Tx, action, code string, detail func(OwnUnit) map[string]any, sql string, args ...any) (OwnUnit, error) {
	u, err := scanUnit(tx.QueryRow(ctx, sql+` RETURNING `+unitColumns, args...))
	if err == nil {
		err = audit.Record(ctx, "materials.unit_of_measure."+action, "materials.unit_of_measure", u.ID, detail(u))
	}
	if err != nil {
		return OwnUnit{}, fmt.Errorf("materials: %s unit of measure %s: %w", action, code, err)
	}
	return u, nil
}

// ownUnitDetail is what a change of a unit may change, as its audit names it.
func ownUnitDetail(u OwnUnit) map[string]any {
	return map[string]any{"name": u.Name, "external_code": u.ExternalCode, "retired": u.Retired}
}

// unitAPI is a unit of the tenant's own as the API gives it.
func unitAPI(u OwnUnit) gen.UnitOfMeasure {
	return gen.UnitOfMeasure{ID: gen.NewOptUUID(u.ID), Code: u.Code, Name: u.Name, Dimension: apitypes.OptText(u.Dimension),
		Decimals: gen.NewOptInt32(int32(u.Decimals)), ExternalCode: apitypes.OptText(u.ExternalCode), Retired: u.Retired,
		Version: gen.NewOptInt32(u.Version), CreatedAt: gen.NewOptDateTime(u.CreatedAt), UpdatedAt: gen.NewOptDateTime(u.UpdatedAt)}
}
