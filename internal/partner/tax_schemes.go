package partner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The tax number schemes: what a partner's tax number is given under, the
// tenant's own reference data (ADR-0088; product owner 2026-12-30). Every
// tenant starts with the product owner's ten (seedTaxNumberSchemes); its
// administrators add, change and deactivate them, and none is deleted.
// Their content is unsigned: no tax adviser has confirmed it.

// What a number that does not match its scheme's pattern is: refused, or
// recorded with a warning.
const (
	mismatchError   = "error"
	mismatchWarning = "warning"
)

// taxScheme is a row of partner.tax_number_scheme.
type taxScheme struct {
	ID                   uuid.UUID
	Code, Country        string
	Region               string // "": the country issues the number
	Name                 string
	Default              bool
	Pattern              string // "": none
	OnMismatch           string
	Active               bool
	Version              int32
	CreatedAt, UpdatedAt time.Time
	CreatedBy, UpdatedBy uuid.UUID
}

const taxSchemeColumns = `id, code, country_code, coalesce(region, ''), name, is_default, coalesce(pattern, ''), on_mismatch, is_active, version,
	created_at, updated_at, created_by, updated_by`

// The statements writing a scheme, each returning it (writeTaxScheme).
const (
	insertTaxSchemeSQL = `INSERT INTO partner.tax_number_scheme (tenant_id, id, code, country_code, region, name, is_default, pattern, on_mismatch, created_by, updated_by)
		VALUES ($1, $2, $3, $4, nullif($5, ''), $6, $7, nullif($8, ''), $9, $10, $10)`
	updateTaxSchemeSQL = `UPDATE partner.tax_number_scheme SET region = nullif($2, ''), name = $3, is_default = $4, pattern = nullif($5, ''), on_mismatch = $6,
			is_active = $7, version = version + 1, updated_by = $8
		WHERE id = $1`
)

func scanTaxScheme(row pgx.Row) (taxScheme, error) {
	var s taxScheme
	err := row.Scan(&s.ID, &s.Code, &s.Country, &s.Region, &s.Name, &s.Default, &s.Pattern, &s.OnMismatch, &s.Active, &s.Version,
		&s.CreatedAt, &s.UpdatedAt, &s.CreatedBy, &s.UpdatedBy)
	return s, errs.Wrapf(err, "scan tax number scheme")
}

func init() {
	problem.RegisterConstraint("tax_number_scheme_code_once", func() *problem.Problem {
		return problem.Conflict("partner.tax_scheme_taken", "A tax number scheme with this code exists, active or not.")
	})
	problem.RegisterConstraint("tax_number_scheme_one_default", func() *problem.Problem {
		return problem.Conflict("partner.tax_scheme_default_taken", "Another active scheme of the country is its default; take the default from it first.")
	})
}

// SeedTaxNumberSchemes gives a new tenant the ten schemes every tenant
// starts with, in the name of actor: the statement is migration 000712's
// partner.seed_tax_number_schemes, the one place they are listed.
func SeedTaxNumberSchemes(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT partner.seed_tax_number_schemes($1, $2)`, tenant, actor); err != nil {
		return fmt.Errorf("partner: seed the tax number schemes of tenant %s: %w", tenant, err)
	}
	return nil
}

var taxSchemeSort = pagination.Sort{Default: "code", Fields: []pagination.Field{{Name: "code", Column: `code COLLATE "C"`, Type: "text"}}}

// ListTaxNumberSchemes implements GET /v1/tax-number-schemes.
func (e *Endpoints) ListTaxNumberSchemes(ctx context.Context, params gen.ListTaxNumberSchemesParams) (gen.ListTaxNumberSchemesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	active := ""
	if params.IsActive.Set {
		active = strconv.FormatBool(params.IsActive.Value)
	}
	ks, err := e.Pages.Keyset(taxSchemeSort, "listTaxNumberSchemes|"+params.CountryCode.Value+"|"+active, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT `+taxSchemeColumns+` FROM partner.tax_number_scheme WHERE ($1 = '' OR country_code = $1) AND ($2 = '' OR is_active = ($2 = 'true'))`,
		[]any{params.CountryCode.Value, active})
	rows, _ := tx.Query(ctx, q, args...)
	schemes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (taxScheme, error) { return scanTaxScheme(r) })
	if err != nil {
		return nil, fmt.Errorf("partner: list tax number schemes: %w", err)
	}
	items, next := apitypes.PageOf(ks, schemes, func(s taxScheme) (string, uuid.UUID) { return s.Code, s.ID }, taxSchemeAPI)
	return &gen.TaxNumberSchemePage{Items: items, NextPageToken: next}, nil
}

// GetTaxNumberScheme implements GET /v1/tax-number-schemes/{id}.
func (e *Endpoints) GetTaxNumberScheme(ctx context.Context, params gen.GetTaxNumberSchemeParams) (gen.GetTaxNumberSchemeRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	s, err := loadTaxScheme(ctx, tx, params.ID, "")
	if err != nil {
		return nil, err
	}
	return &gen.GetTaxNumberSchemeOKHeaders{ETag: gen.NewOptString(etag.Format(s.Version)), Response: taxSchemeAPI(s)}, nil
}

// loadTaxScheme reads a scheme, with the row lock given ("" or FOR UPDATE).
func loadTaxScheme(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock string) (taxScheme, error) {
	s, err := scanTaxScheme(tx.QueryRow(ctx, `SELECT `+taxSchemeColumns+` FROM partner.tax_number_scheme WHERE id = $1 `+lock, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return taxScheme{}, problem.NotFoundOf("tax number scheme")
	}
	if err != nil {
		return taxScheme{}, fmt.Errorf("partner: read tax number scheme %s: %w", id, err)
	}
	return s, nil
}

// CreateTaxNumberScheme implements POST /v1/tax-number-schemes.
func (e *Endpoints) CreateTaxNumberScheme(ctx context.Context, req *gen.TaxNumberSchemeCreate, _ gen.CreateTaxNumberSchemeParams) (gen.CreateTaxNumberSchemeRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	s := taxScheme{Code: req.Code, Country: req.CountryCode, Region: req.Region.Value, Name: strings.TrimSpace(req.Name), Default: req.IsDefault.Value,
		Pattern: req.Pattern.Value, OnMismatch: req.OnMismatch.Or(mismatchError)}
	if !strings.HasPrefix(s.Code, s.Country+"_") {
		return nil, problem.Invalid("partner.tax_scheme_country_mismatch", "code", "The code starts with the country's: "+s.Country+"_.")
	}
	if err := checkCountries(ctx, tx, []string{"country_code"}, []string{s.Country}); err != nil {
		return nil, err
	}
	if err := checkTaxScheme(s); err != nil {
		return nil, err
	}
	out, err := writeTaxScheme(ctx, tx, "create", s.Code, func(s taxScheme) map[string]any { return taxSchemeDetail(s) },
		insertTaxSchemeSQL, p.TenantID, uuid.Must(uuid.NewV7()), s.Code, s.Country, s.Region, s.Name, s.Default, s.Pattern, s.OnMismatch, p.ID)
	if err != nil {
		return nil, err
	}
	return &gen.TaxNumberSchemeHeaders{ETag: gen.NewOptString(etag.Format(out.Version)), Location: gen.NewOptString("/v1/tax-number-schemes/" + out.ID.String()),
		Response: taxSchemeAPI(out)}, nil
}

// UpdateTaxNumberScheme implements PATCH /v1/tax-number-schemes/{id}.
func (e *Endpoints) UpdateTaxNumberScheme(ctx context.Context, req *gen.TaxNumberSchemeUpdate, params gen.UpdateTaxNumberSchemeParams) (gen.UpdateTaxNumberSchemeRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	was, err := loadTaxScheme(ctx, tx, params.ID, "FOR UPDATE")
	if err != nil {
		return nil, err
	}
	if err := etag.Check(params.IfMatch, was.Version); err != nil {
		return nil, err
	}
	to := was
	to.Name, to.Default, to.OnMismatch = strings.TrimSpace(req.Name.Or(was.Name)), req.IsDefault.Or(was.Default), req.OnMismatch.Or(was.OnMismatch)
	to.Region, to.Pattern, to.Active = patchedText(req.Region, was.Region), patchedText(req.Pattern, was.Pattern), req.IsActive.Or(was.Active)
	if to == was {
		return nil, problem.Invalid("partner.nothing_to_change", "name", "The change changes nothing of tax number scheme "+was.Code+".")
	}
	if err := checkTaxScheme(to); err != nil {
		return nil, err
	}
	s, err := writeTaxScheme(ctx, tx, "update", was.Code, func(s taxScheme) map[string]any {
		return map[string]any{"code": s.Code, "before": taxSchemeDetail(was), "after": taxSchemeDetail(s)}
	}, updateTaxSchemeSQL, was.ID, to.Region, to.Name, to.Default, to.Pattern, to.OnMismatch, to.Active, p.ID)
	if err != nil {
		return nil, err
	}
	return &gen.UpdateTaxNumberSchemeOKHeaders{ETag: gen.NewOptString(etag.Format(s.Version)), Response: taxSchemeAPI(s)}, nil
}

// patchedText is a nullable text of a merge patch over what was: "" for a
// null, was when it is absent.
func patchedText(v gen.OptNilString, was string) string {
	switch {
	case !v.Set:
		return was
	case v.Null:
		return ""
	}
	return v.Value
}

// checkTaxScheme requires a name, a mismatch setting that is known and a
// pattern that compiles.
func checkTaxScheme(s taxScheme) error {
	if s.Name == "" {
		return problem.Invalid("request.validation_failed", "name", "a name is required")
	}
	if !slices.Contains([]string{mismatchError, mismatchWarning}, s.OnMismatch) {
		return problem.Invalid("partner.unknown_mismatch_setting", "on_mismatch", "error or warning")
	}
	if _, err := compilePattern(s.Pattern); err != nil {
		return problem.Invalid("partner.invalid_tax_scheme_pattern", "pattern", "The pattern is no regular expression: "+err.Error()+".")
	}
	return nil
}

// writeTaxScheme runs the statement writing the scheme code, which returns
// it, records its audit and publishes TaxNumberSchemeChanged.
func writeTaxScheme(ctx context.Context, tx pgx.Tx, action, code string, detail func(taxScheme) map[string]any, sql string, args ...any) (taxScheme, error) {
	s, err := scanTaxScheme(tx.QueryRow(ctx, sql+` RETURNING `+taxSchemeColumns, args...))
	if err == nil {
		err = audit.Record(ctx, "partner.tax_number_scheme."+action, "partner.tax_number_scheme", s.ID, detail(s), taxSchemeChanged(s))
	}
	if err != nil {
		return taxScheme{}, fmt.Errorf("partner: %s tax number scheme %s: %w", action, code, err)
	}
	return s, nil
}

// taxSchemeDetail is a scheme as its audit names it.
func taxSchemeDetail(s taxScheme) map[string]any {
	return map[string]any{"code": s.Code, "country_code": s.Country, "region": textOrNull(s.Region), "name": s.Name, "is_default": s.Default,
		"pattern": textOrNull(s.Pattern), "on_mismatch": s.OnMismatch, "is_active": s.Active}
}

// taxSchemeChanged is TaxNumberSchemeChanged of the scheme as it is.
func taxSchemeChanged(s taxScheme) outbox.Event {
	payload := taxSchemeDetail(s)
	payload["tax_number_scheme_id"], payload["version"] = s.ID, s.Version
	return event("tax_number_scheme_changed", s.ID, "partner.tax_number_scheme", payload)
}

func textOrNull(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// taxSchemeAPI is a scheme as the API gives it.
func taxSchemeAPI(s taxScheme) gen.TaxNumberScheme {
	return gen.TaxNumberScheme{ID: s.ID, Code: s.Code, CountryCode: s.Country, Region: apitypes.OptText(s.Region), Name: s.Name, IsDefault: s.Default,
		Pattern: apitypes.OptText(s.Pattern), OnMismatch: s.OnMismatch, IsActive: s.Active, Version: s.Version, CreatedAt: s.CreatedAt, CreatedBy: s.CreatedBy,
		UpdatedAt: s.UpdatedAt, UpdatedBy: s.UpdatedBy}
}

// unlisted is a partner with its tax numbers whose scheme is not in the
// tenant's list.
type unlisted struct {
	id                    uuid.UUID
	number, name, country string
	blocked               bool
	taxes                 []TaxIdentifier
}

var unlistedSort = pagination.Sort{Default: "number", Fields: []pagination.Field{{Name: "number", Column: "number", Type: "text"}}}

// ListUnlistedTaxNumbers implements GET /v1/unlisted-tax-numbers. A partner
// whose personal data was deleted is left out: its number is gone and
// nothing is left to review.
func (e *Endpoints) ListUnlistedTaxNumbers(ctx context.Context, params gen.ListUnlistedTaxNumbersParams) (gen.ListUnlistedTaxNumbersRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(unlistedSort, "listUnlistedTaxNumbers|"+params.Scheme.Value, apitypes.Page(gen.OptString{}, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT p.id, p.number, p.name, p.country_code, p.personal_data_blocked_at IS NOT NULL, u.taxes
		FROM (SELECT t.tenant_id, t.partner_id, json_agg(json_build_object('scheme', t.scheme, 'value_last4', t.value_last4) ORDER BY t.scheme) AS taxes
			FROM partner.tax_identifier t
			WHERE ($1 = '' OR t.scheme = $1) AND NOT EXISTS (SELECT FROM partner.tax_number_scheme s WHERE s.tenant_id = t.tenant_id AND s.code = t.scheme)
			GROUP BY t.tenant_id, t.partner_id) u
		JOIN partner.business_partner p ON p.tenant_id = u.tenant_id AND p.id = u.partner_id
		WHERE p.personal_data_deleted_at IS NULL`, []any{params.Scheme.Value})
	rows, _ := tx.Query(ctx, q, args...)
	blocked := false
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (unlisted, error) {
		var u unlisted
		err := r.Scan(&u.id, &u.number, &u.name, &u.country, &u.blocked, &u.taxes)
		blocked = blocked || u.blocked
		return u, errs.Wrapf(err, "scan unlisted tax numbers")
	})
	if err != nil {
		return nil, fmt.Errorf("partner: list unlisted tax numbers: %w", err)
	}
	full, err := readsBlocked(ctx, blocked)
	if err != nil {
		return nil, err
	}
	items, next := apitypes.PageOf(ks, list, func(u unlisted) (string, uuid.UUID) { return u.number, u.id }, func(u unlisted) gen.UnlistedTaxNumbers {
		p := Partner{Name: u.name, TaxIdentifiers: u.taxes}
		if u.blocked && !full {
			p = masked(p)
		}
		out := gen.UnlistedTaxNumbers{PartnerID: u.id, PartnerNumber: u.number, PartnerName: p.Name, PartnerCountryCode: u.country}
		for _, t := range p.TaxIdentifiers {
			out.TaxIdentifiers = append(out.TaxIdentifiers, taxIdentifierAPI(t))
		}
		return out
	})
	return &gen.UnlistedTaxNumbersPage{Items: items, NextPageToken: next}, nil
}
