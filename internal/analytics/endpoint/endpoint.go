// Package endpoint serves the semantic layer in erp-server
// (runAnalyticsQuery, ADR-0044): a query names governed metrics,
// dimensions and filters, never SQL, and is answered from the analytical
// store when the tenant's store is current (store.Source), else from the
// database, with the answer's lineage. The database path reads the API
// itself as the caller (analytics.Source over an in-process transport), so
// a person or agent sees in analytics exactly what the API lets them read.
package endpoint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/analytics/store"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Companies names legal entities by id: their company codes, which the
// semantic layer's company dimension holds (tenancy.Directory).
type Companies interface {
	CompanyCode(ctx context.Context, id uuid.UUID) (code string, ok bool, err error)
}

// Endpoints is the analytics context's part of the generated Handler.
type Endpoints struct {
	// Configs reads the configuration versions whose analytics sections
	// are the governed semantic model (ADR-0044, T55g).
	Configs   Configs
	Companies Companies
	// Reader asks erp-analytics for a plan's groups; nil: no reader is
	// configured and every query is answered from the database.
	Reader store.Querier
	// Loopback reads the API in-process as the caller
	// (httpapi.Loopback): the database path.
	Loopback http.RoundTripper
	// Cash reads the cash actuals and the snapshots' lines as the caller,
	// the database path of cash_actuals and cash_snapshots (the cash
	// context, wired by the composition root).
	Cash analytics.Cash
	// Fallbacks bounds the database answers running at once: each holds
	// its request's transaction while it reads the API in transactions of
	// its own. Beyond it a query is 503 analytics.busy. Default 2.
	Fallbacks int
	// Pages signs the drill-through's page tokens (04 §4.5).
	Pages *pagination.Codec
	Log   *slog.Logger
	Now   func() time.Time

	slots chan struct{}
}

// RunAnalyticsQuery implements gen.Handler: the result as JSON, or as an
// Excel workbook (format=xlsx, T95d); a format the contract does not list
// is 422 request.validation_failed.
func (e *Endpoints) RunAnalyticsQuery(ctx context.Context, req *gen.AnalyticsQuery, params gen.RunAnalyticsQueryParams) (gen.RunAnalyticsQueryRes, error) {
	format := params.Format.Value
	if format != "" && format != "json" && format != "xlsx" {
		return nil, problem.Invalid("request.validation_failed", "format", "json or xlsx")
	}
	m, version, err := e.model(ctx, req.ConfigVersion.Or(0))
	if err != nil {
		return nil, err
	}
	res, err := e.answer(ctx, m, fromAPI(req), req.Companies, req.AsOf.Or(time.Time{}))
	if err != nil {
		return nil, err
	}
	res.ConfigVersion = version
	if format == "xlsx" {
		if res.Truncated {
			return nil, errTruncated()
		}
		var b bytes.Buffer
		// A bytes.Buffer never fails a write, so neither does the workbook.
		_ = analytics.WriteXLSX(&b, analytics.SheetQuery, res)
		return &gen.RunAnalyticsQueryOKApplicationVndOpenxmlformatsOfficedocumentSpreadsheetmlSheetHeaders{
			Response: gen.RunAnalyticsQueryOKApplicationVndOpenxmlformatsOfficedocumentSpreadsheetmlSheet{Data: &b}}, nil
	}
	return &gen.AnalyticsResultHeaders{Response: toAPI(res)}, nil
}

// errTruncated refuses a workbook of a result cut at the rows a query
// answers: the workbook holds its rows alone and could not say so.
func errTruncated() error {
	return problem.Unprocessable("analytics.result_truncated",
		"The result was cut at the rows a query answers; a workbook could not say so. Narrow the query or give it a limit.")
}

// answer runs q under m as the caller, over the companies asked for
// within the caller's (nil: all of those), with data as of asOf or later.
func (e *Endpoints) answer(ctx context.Context, m *analytics.Model, q analytics.Query, companies []string, asOf time.Time) (*analytics.Result, error) {
	if err := analytics.Validate(m, q); err != nil {
		return nil, invalid(err)
	}
	p, err := e.principal(ctx, companies)
	if err != nil {
		return nil, err
	}
	if q, err = e.day(ctx, m, q, p); err != nil {
		return nil, err
	}
	datasets, err := e.datasets(ctx, m, q)
	if err != nil {
		return nil, err
	}
	release, err := e.slot()
	if err != nil {
		return nil, err
	}
	defer release()
	db := e.database(m, datasets, q)
	src := store.Source{Reader: e.Reader, Database: db, Datasets: datasets, Requires: db.Permissions(), Now: e.Now, Log: e.Log}
	facts, err := src.Facts(ctx, m, p, q, asOf)
	if err != nil {
		return nil, apiError(err)
	}
	res, err := analytics.Execute(m, facts, p, q)
	if err != nil {
		return nil, invalid(err)
	}
	return res, nil
}

// GetAnalyticsModel implements gen.Handler: the model queries are
// answered under, which agents and the CLI describe metrics from.
func (e *Endpoints) GetAnalyticsModel(ctx context.Context, params gen.GetAnalyticsModelParams) (gen.GetAnalyticsModelRes, error) {
	m, version, err := e.model(ctx, params.ConfigVersion.Or(0))
	if err != nil {
		return nil, err
	}
	// The section's types are strings, numbers, slices and maps of them,
	// which marshal without fail into an object, which reads back.
	b, _ := json.Marshal(m.Analytics)
	var model gen.AnalyticsModelModel
	_ = json.Unmarshal(b, &model)
	return &gen.AnalyticsModel{ConfigVersion: version, Model: model}, nil
}

// invalid is a query the semantic layer refuses: 422.
func invalid(err error) error {
	return problem.Unprocessable("analytics.invalid_query", err.Error())
}

// apiError passes on the status of an API read the database path was
// refused (a permission the query's data needs, for example).
func apiError(err error) error {
	var api *apitools.Error
	if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 {
		return problem.New(api.Status, api.Code, http.StatusText(api.Status), api.Detail)
	}
	return err
}

// slot takes one of the database answers' slots for the query, or answers
// 503 when they are all taken. A store answer takes one too: whether the
// store answers is known only once the query runs.
func (e *Endpoints) slot() (func(), error) {
	select {
	case e.slots <- struct{}{}:
		return func() { <-e.slots }, nil
	default:
		busy := problem.New(http.StatusServiceUnavailable, "analytics.busy", "Service unavailable", "Analytics queries are at their limit on this server; retry shortly.")
		busy.RetryAfter = 1
		return nil, busy
	}
}

// Init sizes the fallback slots; erp-server calls it once when wiring.
func (e *Endpoints) Init() *Endpoints {
	n := e.Fallbacks
	if n <= 0 {
		n = 2
	}
	e.slots = make(chan struct{}, n)
	return e
}

// database is the database path of q under m: the semantic layer's facts
// read through the API in-process, as the caller, the centers too when q
// or its metrics name their names or nodes, and the materials when they
// name the spend lines' material groups.
func (e *Endpoints) database(m *analytics.Model, datasets []string, q analytics.Query) analytics.Source {
	return analytics.Source{API: e.loopback(), Datasets: datasets, Cash: e.Cash, Centers: analytics.NamesCenters(m, q), Groups: analytics.NamesMaterialGroups(m, q)}
}

// loopback reads the API in-process as the caller.
func (e *Endpoints) loopback() *apitools.Client {
	return &apitools.Client{BaseURL: "http://loopback", HTTP: &http.Client{Transport: e.Loopback}}
}

// day refuses a key date after today (ADR-0044 As built V549): the stock
// of a day to come is not known, and a figure of it would change as its
// movements are posted. A query that counts a look-back period and names
// no key date ends it today (Query.Today, ADR-0044 As built V553). Today
// is the company's date when the query is of one company, else UTC's
// (apitools.Days.OfCompanies), as the stock's other runs of no one company
// take it.
func (e *Endpoints) day(ctx context.Context, m *analytics.Model, q analytics.Query, p analytics.Principal) (analytics.Query, error) {
	window := analytics.QueryReadsWindow(m, q)
	if q.KeyDate == "" && !window {
		return q, nil
	}
	today, err := apitools.Days{API: e.loopback(), Now: e.Now}.OfCompanies(ctx, p.Companies)
	if err != nil {
		return q, apiError(err)
	}
	if q.KeyDate > today {
		return q, invalid(fmt.Errorf("key date %s is after today, %s: the stock of a day to come is not known", q.KeyDate, today))
	}
	if window {
		q.Today = today
	}
	return q, nil
}

// principal is the caller's company scope: the codes of the companies it
// may read, narrowed to those asked for; nil: every company.
func (e *Endpoints) principal(ctx context.Context, asked []string) (analytics.Principal, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return analytics.Principal{}, err
	}
	return e.principalOf(ctx, access, asked)
}

// principalOf is principal for company access already read.
func (e *Endpoints) principalOf(ctx context.Context, access authz.Access, asked []string) (analytics.Principal, error) {
	p := analytics.Principal{ID: "request"}
	if !access.All {
		p.Companies = []string{}
		for _, id := range access.IDs {
			code, ok, err := e.Companies.CompanyCode(ctx, id)
			if err != nil {
				return p, fmt.Errorf("analytics: company of legal entity %s: %w", id, err)
			}
			if ok {
				p.Companies = append(p.Companies, code)
			}
		}
	}
	if asked != nil {
		narrowed := []string{}
		for _, c := range asked {
			if p.Companies == nil || slices.Contains(p.Companies, c) {
				narrowed = append(narrowed, c)
			}
		}
		p.Companies = narrowed
	}
	return p, nil
}

// neededDatasets are the fact datasets the query's metrics read, each
// with the permission that reads it, in FactDatasets' order.
func neededDatasets(m *analytics.Model, q analytics.Query) []analytics.FactDataset {
	needed := map[string]bool{}
	for _, name := range q.Measures {
		for _, base := range m.BaseMetrics(name) {
			needed[m.Metric(base).Source] = true
		}
	}
	var out []analytics.FactDataset
	for _, f := range analytics.FactDatasets {
		if needed[f.Dataset] {
			out = append(out, f)
		}
	}
	return out
}

// Permissions are the permissions a run of q under m reads its data with,
// as the store asks of a reader (analytics.Source.Permissions): those of
// its datasets, the organization's and the names' it shows. A kept result
// is read only by whoever holds them (ADR-0076 §7).
func (e *Endpoints) Permissions(m *analytics.Model, q analytics.Query) []string {
	datasets := []string{} // none is none: a nil list would build them all
	for _, f := range neededDatasets(m, q) {
		if !slices.Contains(datasets, f.Dataset) {
			datasets = append(datasets, f.Dataset)
		}
	}
	return e.database(m, datasets, q).Permissions()
}

// datasets are the fact datasets the query's metrics read. A dataset the
// caller's permissions do not read, or may not use for a
// segregation-of-duties rule, refuses the query as the API would refuse
// that read, whichever path answers; one the query does not need is read
// by neither.
func (e *Endpoints) datasets(ctx context.Context, m *analytics.Model, q analytics.Query) ([]string, error) {
	perms, err := authz.Permissions(ctx)
	if err != nil {
		return nil, err
	}
	out, read := []string{}, []string{}
	for _, f := range neededDatasets(m, q) {
		if !perms[f.Permission] {
			return nil, problem.Forbidden("identity.permission_missing", "This query reads "+f.Dataset+", which requires the permission "+f.Permission+".")
		}
		// A dataset read with two permissions is named once for each.
		if !slices.Contains(out, f.Dataset) {
			out = append(out, f.Dataset)
		}
		read = append(read, f.Permission)
	}
	// A permission held but barred by a segregation-of-duties rule refuses
	// the query as the API refuses that read (ADR-0010 As built 2026-11-02).
	if err := authz.Require(ctx, read...); err != nil {
		return nil, err
	}
	return out, nil
}
