package receivables

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The allowance for expected credit losses on trade receivables (V020;
// ADR-0063 As built V020): the product owner decided on 2026-12-21 for
// IFRS 9's simplified approach with a provision matrix. A company's matrix
// holds a loss rate per aging bucket, for every customer and optionally
// per group of customers; the tenant sets every rate, none is shipped. A
// proposal derives rates from the company's own write-offs
// (creditloss_proposal.go) for a person to accept or change, and a run
// computes the allowance on a key date (creditloss_run.go).
//
// The matrix is one row per company, changed one version at a time; its
// groups and their customers are written at each version and never
// changed, so a version stays readable after the next. Locks: a change
// reads the matrix row FOR UPDATE (ADR-0008); groups are only inserted.

// lossRateDecimals are the places of a loss rate in percent, as dunning
// interest's (config.InterestRateDecimals); maxLossRate is 100% in those
// units.
const (
	lossRateDecimals = 3
	maxLossRate      = 100_000
)

// LossGroup is a group of customers with loss rates of their own, at a
// version of its company's matrix; Rates are percent with three places,
// one per bucket.
type LossGroup struct {
	Code      string
	Name      string
	Rates     []string
	Customers []uuid.UUID
}

// LossMatrix is a company's provision matrix at its current version: the
// overdue buckets' last days, the rate per bucket of customers in no
// group (not due, each overdue bucket, past the last day) and the groups
// by code.
type LossMatrix struct {
	LegalEntityID uuid.UUID
	Days          []int32
	Rates         []string
	Groups        []LossGroup
	Version       int32
	CreatedAt     time.Time
	CreatedBy     uuid.UUID
	UpdatedAt     time.Time
	UpdatedBy     uuid.UUID
}

// groupOf maps each customer in a group to its group.
func (m LossMatrix) groupOf() map[uuid.UUID]*LossGroup {
	out := map[uuid.UUID]*LossGroup{}
	for i := range m.Groups {
		for _, c := range m.Groups[i].Customers {
			out[c] = &m.Groups[i]
		}
	}
	return out
}

// LossMatrixInput is a matrix as a client sets it up; nil Days for the
// aging's default buckets.
type LossMatrixInput struct {
	LegalEntityID uuid.UUID
	Days          []int32
	Rates         []string
	Groups        []LossGroup
}

// LossMatrixChange is a matrix's change as a merge patch gives it: a nil
// field is left as it is; Groups replaces the groups when set, an empty
// list leaving every customer to Rates.
type LossMatrixChange struct {
	Days   []int32
	Rates  []string
	Groups *[]LossGroup
}

// lossBuckets is how many buckets a matrix of the days has: not due, one
// per overdue day and one past the last (ledger.AgingBucket's 0 to
// len(days)+1).
func lossBuckets(days []int32) int { return len(days) + 2 }

// CreateLossMatrix sets up a company's matrix at version 1, once (409
// receivables.credit_loss_matrix_exists for a second), and publishes
// CreditLossMatrixChanged with its audit record.
func (e *Endpoints) CreateLossMatrix(ctx context.Context, in LossMatrixInput) (LossMatrix, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return LossMatrix{}, err
	}
	le, err := e.lossCompany(ctx, in.LegalEntityID)
	if err != nil {
		return LossMatrix{}, err
	}
	m := LossMatrix{LegalEntityID: le.ID, Days: in.Days, Rates: in.Rates, Groups: in.Groups, Version: 1}
	if m.Days == nil {
		m.Days, _ = ledger.AgingDays(nil) // the default always ascends
	}
	if err := e.validMatrix(ctx, &m); err != nil {
		return LossMatrix{}, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_matrix (tenant_id, legal_entity_id, aging_days, rates, created_by, updated_by)
		VALUES ($1, $2, $3, $4::numeric[], $5, $5) ON CONFLICT (tenant_id, legal_entity_id) DO NOTHING`, p.TenantID, le.ID, m.Days, m.Rates, p.ID)
	if err != nil {
		return LossMatrix{}, fmt.Errorf("receivables: set up the credit loss matrix of company %s: %w", le.Code, err)
	}
	if tag.RowsAffected() == 0 {
		return LossMatrix{}, problem.Conflict("receivables.credit_loss_matrix_exists", "Company "+le.Code+
			" has a provision matrix already; change it (PATCH /v1/credit-loss-matrices/"+le.ID.String()+").")
	}
	return e.writtenMatrix(ctx, tx, p.TenantID, le, m, "receivables.credit_loss_matrix.create")
}

// UpdateLossMatrix changes a company's matrix at the version the client
// read, writing it again at the next version with its groups, and
// publishes CreditLossMatrixChanged with its audit record.
func (e *Endpoints) UpdateLossMatrix(ctx context.Context, legalEntity uuid.UUID, ifMatch func(int32) error, ch LossMatrixChange) (LossMatrix, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return LossMatrix{}, err
	}
	m, le, err := e.matrixOf(ctx, tx, legalEntity, true)
	if err != nil {
		return LossMatrix{}, err
	}
	if err := ifMatch(m.Version); err != nil {
		return LossMatrix{}, err
	}
	if ch.Days != nil {
		m.Days = ch.Days
	}
	if ch.Rates != nil {
		m.Rates = ch.Rates
	}
	if ch.Groups != nil {
		m.Groups = *ch.Groups
	}
	m.Version++
	if err := e.validMatrix(ctx, &m); err != nil {
		return LossMatrix{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.credit_loss_matrix SET aging_days = $2, rates = $3::numeric[], version = $4, updated_by = $5
		WHERE legal_entity_id = $1`, le.ID, m.Days, m.Rates, m.Version, p.ID); err != nil {
		return LossMatrix{}, fmt.Errorf("receivables: change the credit loss matrix of company %s: %w", le.Code, err)
	}
	return e.writtenMatrix(ctx, tx, p.TenantID, le, m, "receivables.credit_loss_matrix.update")
}

// writtenMatrix writes the matrix's groups at its version, reads it back
// and records the change.
func (e *Endpoints) writtenMatrix(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, le tenancy.Entity, m LossMatrix, action string) (LossMatrix, error) {
	if err := insertLossGroups(ctx, tx, tenant, m); err != nil {
		return LossMatrix{}, fmt.Errorf("receivables: groups of the credit loss matrix of company %s: %w", le.Code, err)
	}
	written, ok, err := readLossMatrix(ctx, tx, le.ID, false)
	if err != nil || !ok { // the row was written in this transaction
		return LossMatrix{}, errors.Join(err, errors.New("receivables: the credit loss matrix written is not there"))
	}
	return written, recordMatrix(ctx, action, written, le.Code)
}

// lossCompany is a company the caller may act in, else 422
// request.reference_not_found naming legal_entity_id.
func (e *Endpoints) lossCompany(ctx context.Context, id uuid.UUID) (tenancy.Entity, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("receivables: company access for the credit loss matrix: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, id, "legal_entity_id")
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("receivables: company of the credit loss matrix: %w", err)
	}
	return le, nil
}

// GetLossMatrix returns a company's matrix: one of a company the caller
// may not act in, or none, is not found (404).
func (e *Endpoints) GetLossMatrix(ctx context.Context, legalEntity uuid.UUID) (LossMatrix, tenancy.Entity, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return LossMatrix{}, tenancy.Entity{}, err
	}
	return e.matrixOf(ctx, tx, legalEntity, false)
}

// matrixOf reads a company's matrix, forUpdate under its row lock, with
// company access: not found (404) for a company the caller may not act in
// or one without a matrix.
func (e *Endpoints) matrixOf(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID, forUpdate bool) (LossMatrix, tenancy.Entity, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return LossMatrix{}, tenancy.Entity{}, fmt.Errorf("receivables: company access for the credit loss matrix: %w", err)
	}
	if !access.Allows(legalEntity) {
		return LossMatrix{}, tenancy.Entity{}, problem.NotFoundOf("credit loss matrix")
	}
	m, ok, err := readLossMatrix(ctx, tx, legalEntity, forUpdate)
	if err != nil {
		return LossMatrix{}, tenancy.Entity{}, err
	}
	if !ok {
		return LossMatrix{}, tenancy.Entity{}, problem.NotFoundOf("credit loss matrix")
	}
	le, _, err := e.LegalEntities.Entity(ctx, legalEntity) // a matrix's company exists
	if err != nil {
		return LossMatrix{}, tenancy.Entity{}, fmt.Errorf("receivables: company of the credit loss matrix %s: %w", legalEntity, err)
	}
	return m, le, nil
}

// readLossMatrix reads a company's matrix at its current version with its
// groups by code, their customers in no order; ok is false without one.
func readLossMatrix(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID, forUpdate bool) (LossMatrix, bool, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	var m LossMatrix
	err := tx.QueryRow(ctx, `SELECT legal_entity_id, aging_days, rates::text[], version, created_at, created_by, updated_at, updated_by
		FROM receivables.credit_loss_matrix WHERE legal_entity_id = $1`+lock, legalEntity).
		Scan(&m.LegalEntityID, &m.Days, &m.Rates, &m.Version, &m.CreatedAt, &m.CreatedBy, &m.UpdatedAt, &m.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return LossMatrix{}, false, nil
	}
	if err != nil {
		return LossMatrix{}, false, fmt.Errorf("receivables: read the credit loss matrix of %s: %w", legalEntity, err)
	}
	rows, _ := tx.Query(ctx, `SELECT g.code, g.name, g.rates::text[],
			coalesce((SELECT array_agg(c.customer_id) FROM receivables.credit_loss_group_customer c WHERE c.tenant_id = g.tenant_id
				AND c.legal_entity_id = g.legal_entity_id AND c.matrix_version = g.matrix_version AND c.group_code = g.code), '{}')
		FROM receivables.credit_loss_group g WHERE g.legal_entity_id = $1 AND g.matrix_version = $2 ORDER BY g.code`, legalEntity, m.Version)
	m.Groups, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LossGroup, error) {
		var g LossGroup
		return g, r.Scan(&g.Code, &g.Name, &g.Rates, &g.Customers)
	})
	if err != nil {
		return LossMatrix{}, false, fmt.Errorf("receivables: read the groups of the credit loss matrix of %s: %w", legalEntity, err)
	}
	return m, true, nil
}

// insertLossGroups writes the matrix's groups and their customers at its
// version.
func insertLossGroups(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, m LossMatrix) error {
	var groups []string
	var ids []uuid.UUID
	for _, g := range m.Groups {
		if _, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_group (tenant_id, legal_entity_id, matrix_version, code, name, rates)
			VALUES ($1, $2, $3, $4, $5, $6::numeric[])`, tenant, m.LegalEntityID, m.Version, g.Code, g.Name, g.Rates); err != nil {
			return fmt.Errorf("group %s: %w", g.Code, err)
		}
		for _, c := range g.Customers {
			ids, groups = append(ids, c), append(groups, g.Code)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_group_customer (tenant_id, legal_entity_id, matrix_version, customer_id, group_code)
		SELECT $1, $2, $3, c, g FROM unnest($4::uuid[], $5::text[]) AS t(c, g)`, tenant, m.LegalEntityID, m.Version, ids, groups)
	if err != nil {
		return fmt.Errorf("customers: %w", err)
	}
	return nil
}

// validMatrix checks a matrix as it would be written and puts its rates
// in their canonical form (three places): its days ascending (422
// receivables.invalid_aging_days), a rate per bucket from 0 to 100, for
// customers in no group and for each group (422
// receivables.invalid_loss_rate naming the list or the rate), no group
// code or customer twice (422 receivables.duplicate_loss_group naming
// it) and every customer a business partner (422
// request.reference_not_found naming it).
func (e *Endpoints) validMatrix(ctx context.Context, m *LossMatrix) error {
	for i := 1; i < len(m.Days); i++ {
		if m.Days[i] <= m.Days[i-1] {
			return problem.Invalid("receivables.invalid_aging_days", "aging_days", "The buckets' last days ascend: each after the one before.")
		}
	}
	var err error
	if m.Rates, err = lossRates("rates", m.Rates, m.Days); err != nil {
		return err
	}
	codes, seen := map[string]bool{}, map[uuid.UUID]bool{}
	var all []uuid.UUID
	for i := range m.Groups {
		g, field := &m.Groups[i], fmt.Sprintf("groups[%d]", i)
		if codes[g.Code] {
			return problem.Invalid("receivables.duplicate_loss_group", field+".code", "Group "+g.Code+" is given twice.")
		}
		codes[g.Code] = true
		if g.Rates, err = lossRates(field+".rates", g.Rates, m.Days); err != nil {
			return err
		}
		for j, c := range g.Customers {
			if seen[c] {
				return problem.Invalid("receivables.duplicate_loss_group", fmt.Sprintf("%s.customer_ids[%d]", field, j),
					"Customer "+c.String()+" is in one group at most.")
			}
			seen[c] = true
			all = append(all, c)
		}
	}
	return e.knownCustomers(ctx, m.Groups, all)
}

// knownCustomers refuses a group's customer id that names no business
// partner (422 request.reference_not_found naming it).
func (e *Endpoints) knownCustomers(ctx context.Context, groups []LossGroup, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return fmt.Errorf("receivables: customers of the credit loss groups: %w", err)
	}
	for i, g := range groups {
		for j, c := range g.Customers {
			if _, ok := names[c]; !ok {
				return problem.ReferenceNotFound(fmt.Sprintf("groups[%d].customer_ids[%d]", i, j), "business partner", "No customer with this id.")
			}
		}
	}
	return nil
}

// lossRates checks a rate list against the buckets of the days, a rate per
// bucket, each 0 to 100 with at most three places, and returns them with
// three places (422 receivables.invalid_loss_rate naming the list or the
// rate).
func lossRates(field string, rates []string, days []int32) ([]string, error) {
	if len(rates) != lossBuckets(days) {
		return nil, problem.Invalid("receivables.invalid_loss_rate", field, fmt.Sprintf(
			"One rate per bucket: %d for %d overdue buckets' days (not due, each overdue bucket and past the last day), not %d.",
			lossBuckets(days), len(days), len(rates)))
	}
	out := make([]string, len(rates))
	for i, r := range rates {
		v, err := money.ParseDecimal(r, lossRateDecimals)
		if err != nil || v < 0 || v > maxLossRate {
			return nil, problem.Invalid("receivables.invalid_loss_rate", fmt.Sprintf("%s[%d]", field, i),
				"A loss rate in percent from 0 to 100 with at most three places.")
		}
		out[i] = rateText(v)
	}
	return out, nil
}

// rateText is a rate in thousandths of a percent as a percent with three
// places ("1.500").
func rateText(v money.Minor) string { return v.Plain(lossRateDecimals) }

// recordMatrix adds the audit record of a matrix's set-up or change and
// publishes CreditLossMatrixChanged in the same transaction (ADR-0007,
// ADR-0011): the buckets and rates, and per group its rates and how many
// customers it holds, never naming them.
func recordMatrix(ctx context.Context, action string, m LossMatrix, company string) error {
	groups := make([]map[string]any, len(m.Groups))
	for i, g := range m.Groups {
		groups[i] = map[string]any{"code": g.Code, "rates": g.Rates, "customer_count": len(g.Customers)}
	}
	payload := map[string]any{"legal_entity_id": m.LegalEntityID, "legal_entity_code": company, "aging_days": m.Days, "rates": m.Rates,
		"groups": groups, "version": m.Version}
	if err := audit.Record(ctx, action, "receivables.credit_loss_matrix", m.LegalEntityID, payload,
		outbox.Event{Context: "receivables", Name: "credit_loss_matrix_changed", AggregateType: "receivables.credit_loss_matrix",
			AggregateID: m.LegalEntityID, Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of the credit loss matrix of %s: %w", action, company, err)
	}
	return nil
}
