package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// nrvAPI is a net realisable value as the API gives it, naming its
// material, plant and company.
func nrvAPI(n NRV, r refs) gen.NetRealizableValue {
	m, plant := r.materials[n.MaterialID], r.units[n.PlantID]
	return gen.NetRealizableValue{ID: n.ID, Version: n.Version, CreatedAt: n.CreatedAt, CreatedBy: n.CreatedBy, UpdatedAt: n.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(n.UpdatedBy), ValuationID: n.ValuationID, MaterialID: n.MaterialID, MaterialNumber: m.Number,
		MaterialDescription: m.Description, PlantID: n.PlantID, PlantCode: plant.Code, LegalEntityID: n.LegalEntityID,
		CompanyCode: r.companies[n.LegalEntityID].Code, KeyDate: n.KeyDate, Price: apitypes.Money(n.Price, n.Currency, n.Exponent), PriceUnit: n.PriceUnit}
}

// nrvRefs reads what values name.
func (e *Endpoints) nrvRefs(ctx context.Context, ns []NRV) (refs, error) {
	var ms, units, companies []uuid.UUID
	for _, n := range ns {
		ms, units, companies = append(ms, n.MaterialID), append(units, n.PlantID), append(companies, n.LegalEntityID)
	}
	return e.read(ctx, ms, units, nil, companies)
}

// LoadNetRealizableValues implements POST /v1/net-realizable-values.
func (e *Endpoints) LoadNetRealizableValues(ctx context.Context, req *gen.NetRealizableValueLoad, _ gen.LoadNetRealizableValuesParams) (gen.LoadNetRealizableValuesRes, error) {
	in := make([]NRVInput, len(req.Items))
	for i, it := range req.Items {
		in[i] = NRVInput{MaterialID: it.MaterialID, PlantID: it.PlantID, Price: Amount{Value: it.Price.Amount, Currency: it.Price.Currency}}
	}
	ns, err := e.LoadNRV(ctx, req.KeyDate, in)
	if err != nil {
		return nil, err
	}
	r, err := e.nrvRefs(ctx, ns)
	if err != nil {
		return nil, err
	}
	out := &gen.NetRealizableValueListHeaders{Response: gen.NetRealizableValueList{Items: make([]gen.NetRealizableValue, len(ns))}}
	for i, n := range ns {
		out.Response.Items[i] = nrvAPI(n, r)
	}
	return out, nil
}

var nrvSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListNetRealizableValues implements GET /v1/net-realizable-values: the
// values of the valuations in the plants of the companies the caller may
// act in, in the order they were first entered, filtered by key date,
// company, material and plant.
func (e *Endpoints) ListNetRealizableValues(ctx context.Context, params gen.ListNetRealizableValuesParams) (gen.ListNetRealizableValuesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	day := apitypes.Ptr[time.Time](params.KeyDate)
	company, material, plant := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.MaterialID), apitypes.Ptr[uuid.UUID](params.PlantID)
	ks, err := e.Pages.Keyset(nrvSort, fmt.Sprintf("listNetRealizableValues|%s|%s|%s|%s", apitypes.OptDate(day).Value.Format(time.DateOnly), company,
		material, plant), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("inventory: page of net realisable values: %w", err)
	}
	a, err := access(ctx)
	if err != nil {
		return nil, err
	}
	query, args := ks.SQL(`SELECT * FROM (`+nrvSelect+` WHERE ($1 OR v.legal_entity_id = ANY($2)) AND ($3::date IS NULL OR n.key_date = $3)
		AND ($4::uuid IS NULL OR v.legal_entity_id = $4) AND ($5::uuid IS NULL OR v.material_id = $5) AND ($6::uuid IS NULL OR v.plant_id = $6)) x WHERE true`,
		[]any{a.All, a.IDs, day, company, material, plant})
	rows, _ := tx.Query(ctx, query, args...)
	ns, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NRV, error) { return scanNRV(r) })
	if err != nil {
		return nil, fmt.Errorf("inventory: list net realisable values: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, ns, func(n NRV) (string, uuid.UUID) { return pagination.Instant(n.CreatedAt), n.ID },
		func(page []NRV) (refs, error) { return e.nrvRefs(ctx, page) }, nrvAPI)
	if err != nil {
		return nil, err
	}
	return &gen.NetRealizableValuePage{Items: items, NextPageToken: next}, nil
}

// runRefs are what runs name: their companies and who computed them.
type runRefs struct {
	refs
	names map[uuid.UUID]string
}

// runRefs reads what the runs name.
func (e *Endpoints) runRefs(ctx context.Context, rs []NRVRun) (runRefs, error) {
	var companies, people []uuid.UUID
	for _, r := range rs {
		companies, people = append(companies, r.LegalEntityID), append(people, r.CreatedBy)
		if r.PostedBy != nil {
			people = append(people, *r.PostedBy)
		}
	}
	r, err := e.read(ctx, nil, nil, nil, companies)
	if err != nil {
		return runRefs{}, err
	}
	names, err := e.People.PersonNames(ctx, people)
	if err != nil {
		return runRefs{}, fmt.Errorf("inventory: names of who computed %d write-down runs: %w", len(rs), err)
	}
	return runRefs{refs: r, names: names}, nil
}

// runAPI is a run as the API gives it.
func runAPI(r NRVRun, x runRefs) gen.NetRealizableValueRun {
	out := gen.NetRealizableValueRun{ID: r.ID, Version: r.Version, LegalEntityID: r.LegalEntityID, CompanyCode: x.companies[r.LegalEntityID].Code,
		KeyDate: r.KeyDate, Status: r.Status, CarryingValue: apitypes.Money(r.CarryingValue, r.Currency, r.Exponent),
		WriteDown: apitypes.Money(r.WriteDown, r.Currency, r.Exponent), LineCount: r.LineCount, WithoutValue: r.WithoutValue, WrittenDown: r.WrittenDown,
		NegativeValue: r.NegativeValue, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, CreatedByName: x.names[r.CreatedBy],
		PostedAt: apitypes.OptDateTime(r.PostedAt), PostedBy: apitypes.OptUUID(r.PostedBy), JournalEntryID: apitypes.OptUUID(r.Entry.id),
		JournalEntryNumber: apitypes.OptString(r.Entry.number), ReversedByRunID: apitypes.OptUUID(r.ReversedBy), ReplacedRunID: apitypes.OptUUID(r.Replaced),
		ReversalEntryID: apitypes.OptUUID(r.Reversal.id), ReversalEntryNumber: apitypes.OptString(r.Reversal.number),
		JournalEntryYear: optYear(r.Entry.year), ReversalEntryYear: optYear(r.Reversal.year)}
	if r.PostedBy != nil {
		out.PostedByName = gen.NewOptString(x.names[*r.PostedBy])
	}
	return out
}

// optYear is an entry's fiscal year as the API gives it, absent when it
// has none.
func optYear(y *int16) gen.OptInt32 {
	if y == nil {
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(int32(*y))
}

// oneRun is a run as the API gives it.
func (e *Endpoints) oneRun(ctx context.Context, r NRVRun, err error) (gen.NetRealizableValueRun, error) {
	if err != nil {
		return gen.NetRealizableValueRun{}, err
	}
	x, err := e.runRefs(ctx, []NRVRun{r})
	if err != nil {
		return gen.NetRealizableValueRun{}, err
	}
	return runAPI(r, x), nil
}

// CreateNetRealizableValueRun implements POST /v1/net-realizable-value-runs.
func (e *Endpoints) CreateNetRealizableValueRun(ctx context.Context, req *gen.NetRealizableValueRunCreate,
	_ gen.CreateNetRealizableValueRunParams) (gen.CreateNetRealizableValueRunRes, error) {
	r, err := e.ComputeNRV(ctx, req.LegalEntityID, req.KeyDate)
	out, err := e.oneRun(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.NetRealizableValueRunHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Location: gen.NewOptString("/v1/net-realizable-value-runs/" +
		r.ID.String()), Response: out}, nil
}

// GetNetRealizableValueRun implements GET /v1/net-realizable-value-runs/{id}.
func (e *Endpoints) GetNetRealizableValueRun(ctx context.Context, params gen.GetNetRealizableValueRunParams) (gen.GetNetRealizableValueRunRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := loadNRVRun(ctx, tx, params.ID, false)
	out, err := e.oneRun(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.GetNetRealizableValueRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

// PostNetRealizableValueRun implements POST
// /v1/net-realizable-value-runs/{id}:post (V373 slice 2).
func (e *Endpoints) PostNetRealizableValueRun(ctx context.Context, params gen.PostNetRealizableValueRunParams) (gen.PostNetRealizableValueRunRes, error) {
	r, err := e.PostNRV(ctx, params.ID, etag.IfMatch(params.IfMatch))
	out, err := e.oneRun(ctx, r, err)
	if err != nil {
		return nil, err
	}
	return &gen.PostNetRealizableValueRunOKHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out}, nil
}

var nrvRunSort = pagination.Sort{Default: "created_at", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListNetRealizableValueRuns implements GET /v1/net-realizable-value-runs:
// the runs of the companies the caller may act in, the latest first,
// filtered by company and key date.
func (e *Endpoints) ListNetRealizableValueRuns(ctx context.Context, params gen.ListNetRealizableValueRunsParams) (gen.ListNetRealizableValueRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	company, day := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[time.Time](params.KeyDate)
	ks, err := e.Pages.Keyset(nrvRunSort, fmt.Sprintf("listNetRealizableValueRuns|%s|%s", company, apitypes.OptDate(day).Value.Format(time.DateOnly)),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("inventory: page of write-down runs: %w", err)
	}
	a, err := access(ctx)
	if err != nil {
		return nil, err
	}
	query, args := ks.SQL(`SELECT * FROM (`+nrvRunSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4::date IS NULL OR r.key_date = $4)) x WHERE true`, []any{a.All, a.IDs, company, day})
	rows, _ := tx.Query(ctx, query, args...)
	rs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NRVRun, error) { return scanNRVRun(r) })
	if err != nil {
		return nil, fmt.Errorf("inventory: list write-down runs: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, rs, func(r NRVRun) (string, uuid.UUID) { return pagination.Instant(r.CreatedAt), r.ID },
		func(page []NRVRun) (runRefs, error) { return e.runRefs(ctx, page) }, runAPI)
	if err != nil {
		return nil, err
	}
	return &gen.NetRealizableValueRunPage{Items: items, NextPageToken: next}, nil
}

var nrvLineSort = pagination.Sort{Default: "line_no", Fields: []pagination.Field{{Name: "line_no", Column: "line_no", Type: "integer"}}}

// ListNetRealizableValueRunLines implements GET
// /v1/net-realizable-value-runs/{id}/lines: a run's lines in their order,
// filtered to those written down or not. A line is keyed by its
// valuation, once in a run.
func (e *Endpoints) ListNetRealizableValueRunLines(ctx context.Context, params gen.ListNetRealizableValueRunLinesParams) (gen.ListNetRealizableValueRunLinesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	run, err := loadNRVRun(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	down := apitypes.Ptr[bool](params.WrittenDown)
	ks, err := e.Pages.Keyset(nrvLineSort, fmt.Sprintf("listNetRealizableValueRunLines|%s|%v", run.ID, params.WrittenDown),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("inventory: page of write-down run lines: %w", err)
	}
	query, args := ks.SQL(`SELECT * FROM (SELECT l.valuation_id AS id, l.line_no, l.material_id, l.plant_id, l.valuation_class, l.price_unit,
			trim_scale(l.quantity)::text AS quantity, l.carrying_value, l.net_realizable_value_id, l.price, l.net_realizable_value, l.write_down
		FROM inventory.nrv_run_line l WHERE l.run_id = $1 AND ($2::boolean IS NULL OR (l.write_down > 0) = $2)) x WHERE true`, []any{run.ID, down})
	rows, _ := tx.Query(ctx, query, args...)
	ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NRVLine, error) {
		var l NRVLine
		err := r.Scan(&l.ValuationID, &l.LineNo, &l.MaterialID, &l.PlantID, &l.ValuationClass, &l.PriceUnit, &l.Quantity, &l.CarryingValue, &l.ValueID,
			&l.Price, &l.Value, &l.WriteDown)
		return l, errs.Wrapf(err, "scan write-down run line")
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: list the lines of write-down run %s: %w", run.ID, err)
	}
	items, next, err := apitypes.PageWith(ks, ls, func(l NRVLine) (string, uuid.UUID) { return fmt.Sprint(l.LineNo), l.ValuationID },
		func(page []NRVLine) (refs, error) {
			var ms, units []uuid.UUID
			for _, l := range page {
				ms, units = append(ms, l.MaterialID), append(units, l.PlantID)
			}
			return e.read(ctx, ms, units, nil, nil)
		}, func(l NRVLine, r refs) gen.NetRealizableValueRunLine { return lineAPI(run, l, r) })
	if err != nil {
		return nil, err
	}
	return &gen.NetRealizableValueRunLinePage{Items: items, NextPageToken: next}, nil
}

// lineAPI is a run's line as the API gives it.
func lineAPI(run NRVRun, l NRVLine, r refs) gen.NetRealizableValueRunLine {
	m := r.materials[l.MaterialID]
	amount := func(v money.Minor) gen.Money { return apitypes.Money(v, run.Currency, run.Exponent) }
	out := gen.NetRealizableValueRunLine{LineNo: l.LineNo, ValuationID: l.ValuationID, MaterialID: l.MaterialID, MaterialNumber: m.Number,
		MaterialDescription: m.Description, PlantID: l.PlantID, PlantCode: r.units[l.PlantID].Code, ValuationClass: l.ValuationClass,
		Quantity: gen.Quantity{Value: l.Quantity, Unit: m.BaseUnit}, CarryingValue: amount(l.CarryingValue), NetRealizableValueID: apitypes.OptUUID(l.ValueID),
		PriceUnit: l.PriceUnit, WriteDown: amount(l.WriteDown)}
	if l.Price != nil {
		out.Price, out.NetRealizableValue = gen.NewOptMoney(amount(*l.Price)), gen.NewOptMoney(amount(*l.Value))
	}
	return out
}
