package records

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Legal holds (ADR-0079 §13, V494): a records administrator keeps a
// business partner, or a company's fiscal year, from deletion and
// archiving while an audit, a dispute or litigation needs it as it is.
// While a hold is active the Deleter skips the partner (SkipLegalHold) and
// an archiving run of the year is refused, or fails at the Archiver. A
// hold is placed and released by people, each change audited; nothing
// else changes. Placing a hold locks the work that would act on what it
// covers (the partner's pending deletion subjects, the year's queued
// archiving runs), which the Deleter and the Archiver hold while they act,
// so nothing is blanked or archived after a hold commits. A leaving
// tenant's erasure is refused while any hold stands (A007, TenantHolds).

// The scopes of a legal hold: what it covers.
const (
	HoldBusinessPartner = "business_partner"
	HoldFiscalYear      = "fiscal_year"
)

// The statuses of a legal hold.
const (
	HoldActive   = "active"
	HoldReleased = "released"
)

// SkipLegalHold is why the Deleter skips a subject an active legal hold
// covers, beside the partner context's reasons.
const SkipLegalHold = "legal_hold"

// holdLock is the tenant's advisory lock (database.LockTenant) between
// placing a legal hold, which takes it shared (holds placed at once do not
// wait for each other), and counting the holds before the tenant's
// offboarding (A010) or its erasure (A007), which takes it exclusively
// (TenantHolds.Active).
const holdLock = "records.legal_hold"

// TenantHolds is the read the control plane makes before it offboards a
// tenant (A010) and the erasure of a leaving tenant makes before it
// deletes anything (A007), through the port offboarding.Holds (ADR-0021,
// ADR-0079 §13): both are refused while any hold stands.
type TenantHolds struct{}

// Active counts the tenant's active legal holds in tx, a transaction of
// the application role in the tenant's scope, so row-level security keeps
// the count to that tenant. It first takes the tenant's hold lock
// exclusively, held until tx ends: a hold being placed commits first and
// is counted, and none is placed until the erasure commits or rolls back.
func (TenantHolds) Active(ctx context.Context, tx pgx.Tx) (int, error) {
	if err := database.LockTenant(ctx, tx, holdLock); err != nil {
		return 0, fmt.Errorf("records: lock the legal holds: %w", err)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM records.legal_hold WHERE released_at IS NULL`).Scan(&n); err != nil {
		return 0, fmt.Errorf("records: count the active legal holds: %w", err)
	}
	return n, nil
}

// Hold is a row of records.legal_hold: a business partner (PartnerID,
// with its number when the hold was placed) or a company's fiscal year
// (LegalEntityID, FiscalYear), held for Reason until released.
type Hold struct {
	ID            uuid.UUID
	Scope         string
	PartnerID     *uuid.UUID
	PartnerNumber *string
	LegalEntityID *uuid.UUID
	FiscalYear    *int16
	Reason        string
	ReleasedAt    *time.Time
	ReleasedBy    *uuid.UUID
	ReleaseReason *string
	Version       int32
	CreatedAt     time.Time
	CreatedBy     uuid.UUID
	UpdatedAt     time.Time
	UpdatedBy     uuid.UUID
}

// Status is HoldReleased for a released hold, HoldActive otherwise.
func (h Hold) Status() string {
	if h.ReleasedAt != nil {
		return HoldReleased
	}
	return HoldActive
}

// visibleTo tells whether the caller may see the hold: a partner's is the
// whole tenant's, so it needs access to all companies; a fiscal year's
// needs access to its company.
func (h Hold) visibleTo(access authz.Access) bool {
	if h.Scope == HoldBusinessPartner {
		return access.All
	}
	return access.Allows(*h.LegalEntityID)
}

const holdSelect = `SELECT id, scope, partner_id, partner_number, legal_entity_id, fiscal_year, reason, released_at, released_by, release_reason,
		version, created_at, created_by, updated_at, updated_by
	FROM records.legal_hold`

func scanHold(row pgx.Row) (Hold, error) {
	var h Hold
	err := row.Scan(&h.ID, &h.Scope, &h.PartnerID, &h.PartnerNumber, &h.LegalEntityID, &h.FiscalYear, &h.Reason, &h.ReleasedAt, &h.ReleasedBy,
		&h.ReleaseReason, &h.Version, &h.CreatedAt, &h.CreatedBy, &h.UpdatedAt, &h.UpdatedBy)
	return h, errs.Wrapf(err, "records: scan legal hold")
}

func holdNotFound() error { return problem.NotFoundOf("legal hold") }

// readHold reads a hold the caller may see, under its row lock when
// forUpdate (ADR-0008); one the caller may not see is not found, so ids
// cannot be probed.
func readHold(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Hold, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Hold{}, fmt.Errorf("records: company access for legal hold %s: %w", id, err)
	}
	q := holdSelect + ` WHERE id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	h, err := scanHold(tx.QueryRow(ctx, q, id))
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !h.visibleTo(access)):
		return Hold{}, holdNotFound()
	case err != nil:
		return Hold{}, fmt.Errorf("records: read legal hold %s: %w", id, err)
	}
	return h, nil
}

// GetHold is a legal hold the caller may see.
func (e *Endpoints) GetHold(ctx context.Context, id uuid.UUID) (Hold, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Hold{}, err
	}
	return readHold(ctx, tx, id, false)
}

// HoldInput is a legal hold as a client places it: its scope and the
// fields that scope names, and the reason.
type HoldInput struct {
	Scope         string
	PartnerID     *uuid.UUID
	LegalEntityID *uuid.UUID
	FiscalYear    *int16
	Reason        string
}

// target refuses a hold that does not name exactly the fields of its
// scope.
func (in HoldInput) target() error {
	partner := in.PartnerID != nil
	year := in.LegalEntityID != nil && in.FiscalYear != nil
	none := in.LegalEntityID == nil && in.FiscalYear == nil
	if (in.Scope == HoldBusinessPartner && partner && none) || (in.Scope == HoldFiscalYear && year && !partner) {
		return nil
	}
	return problem.Unprocessable("request.validation_failed", "The request is not valid: a hold of a business partner names partner_id alone, "+
		"and a hold of a fiscal year legal_entity_id and fiscal_year alone.",
		problem.FieldError{Field: "scope", Code: "invalid", Message: "business_partner with partner_id, or fiscal_year with legal_entity_id and fiscal_year"})
}

// PlaceHold places a legal hold (ADR-0079 §13): on a business partner of
// the tenant, by a caller with access to all companies, or on a fiscal
// year set up for a company the caller may act in. It takes the tenant's
// hold lock shared before it writes, so the tenant's offboarding or
// erasure counting its holds (TenantHolds) waits for the hold and counts
// it, and once it has the lock refuses a tenant offboarded meanwhile
// (notOffboarded); and it locks
// the work that would act on what the hold covers before it is audited,
// so a deletion step or an archiving run settling it now finishes first
// and none starts after the hold commits without seeing it.
func (e *Endpoints) PlaceHold(ctx context.Context, in HoldInput) (Hold, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Hold{}, err
	}
	if err := problem.RequireText("reason", in.Reason); err != nil {
		return Hold{}, err
	}
	if err := in.target(); err != nil {
		return Hold{}, err
	}
	var number *string
	if in.Scope == HoldBusinessPartner {
		if number, err = e.heldPartner(ctx, *in.PartnerID); err != nil {
			return Hold{}, err
		}
	} else if err := e.heldYear(ctx, *in.LegalEntityID, *in.FiscalYear); err != nil {
		return Hold{}, err
	}
	if err := database.LockTenantShared(ctx, tx, holdLock); err != nil {
		return Hold{}, fmt.Errorf("records: place a legal hold: %w", err)
	}
	if err := notOffboarded(ctx, tx, p.TenantID); err != nil {
		return Hold{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO records.legal_hold (tenant_id, id, scope, partner_id, partner_number, legal_entity_id, fiscal_year, reason,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`,
		p.TenantID, id, in.Scope, in.PartnerID, number, in.LegalEntityID, in.FiscalYear, in.Reason, p.ID); err != nil {
		return Hold{}, fmt.Errorf("records: place a legal hold: %w", err)
	}
	h, err := readHold(ctx, tx, id, false)
	if err != nil {
		return Hold{}, err
	}
	if err := lockCovered(ctx, tx, h); err != nil {
		return Hold{}, err
	}
	return h, recordHold(ctx, "records.legal_hold.place", h, map[string]any{"reason": h.Reason})
}

// notOffboarded refuses a hold of a tenant offboarded while the request
// waited for the hold lock: the offboarding counted the holds before this
// one (controlplane, A010), and once the tenant is offboarded its requests
// are refused at the door, so this hold could never be released and would
// stop the tenant's erasure for good. It is refused as the door refuses
// (403 tenancy.tenant_inactive). A suspension meanwhile does not refuse it,
// as it does not refuse any request already past the door: a suspended
// tenant is resumed before it releases its holds.
func notOffboarded(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	t, err := tenancy.GetTenant(ctx, tx, tenant, false)
	if err != nil {
		return fmt.Errorf("records: place a legal hold: %w", err)
	}
	if t.Status == "offboarded" {
		return problem.Forbidden("tenancy.tenant_inactive", "The tenant is offboarded.")
	}
	return nil
}

// heldPartner is the number of the partner a hold names, a business
// partner of the tenant, to a caller with access to all companies.
func (e *Endpoints) heldPartner(ctx context.Context, partner uuid.UUID) (*string, error) {
	if err := allCompanies(ctx, "a legal hold of a business partner"); err != nil {
		return nil, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{partner})
	if err != nil {
		return nil, fmt.Errorf("records: business partner %s of a legal hold: %w", partner, err)
	}
	named, ok := names[partner]
	if !ok {
		return nil, problem.ReferenceNotFound("partner_id", "business partner", "a business partner of the tenant")
	}
	return &named.Number, nil
}

// heldYear refuses a company the caller may not act in, and a fiscal year
// not set up for it: a hold of a year that is not there would hold
// nothing while its reason says otherwise.
func (e *Endpoints) heldYear(ctx context.Context, legalEntity uuid.UUID, year int16) error {
	access, err := authz.Companies(ctx)
	if err != nil {
		return fmt.Errorf("records: company access for a legal hold: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, legalEntity, "legal_entity_id")
	if err != nil {
		return fmt.Errorf("records: company of a legal hold: %w", err)
	}
	years, err := e.Calendar.Years(ctx, le.ID)
	if err != nil {
		return fmt.Errorf("records: fiscal years of company %s: %w", le.Code, err)
	}
	if !slices.ContainsFunc(years, func(y ledger.FiscalYearSpan) bool { return y.FiscalYear == year }) {
		return problem.Invalid("request.validation_failed", "fiscal_year", fmt.Sprintf("a fiscal year set up for company %s", le.Code))
	}
	return nil
}

// lockCovered locks the work that would act on what the hold covers: the
// partner's pending subjects of deletion runs, or the year's queued
// archiving runs. The Deleter holds a subject, and the Archiver a run,
// FOR UPDATE while it acts and reads the holds after taking the lock, so
// of a hold and either one the later sees the earlier. Neither of them
// waits for a hold, so the order cannot deadlock.
func lockCovered(ctx context.Context, tx pgx.Tx, h Hold) error {
	var rows pgx.Rows
	if h.Scope == HoldBusinessPartner {
		rows, _ = tx.Query(ctx, `SELECT run_id FROM records.deletion_run_subject WHERE partner_id = $1 AND status = 'pending' ORDER BY run_id FOR UPDATE`, *h.PartnerID)
	} else {
		rows, _ = tx.Query(ctx, `SELECT id FROM records.archiving_run WHERE legal_entity_id = $1 AND fiscal_year = $2 AND status = 'queued' ORDER BY id FOR UPDATE`,
			*h.LegalEntityID, *h.FiscalYear)
	}
	if _, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
		return fmt.Errorf("records: lock what legal hold %s covers: %w", h.ID, err)
	}
	return nil
}

// ReleaseHold releases an active hold once, with the caller's version of
// it (ADR-0008) and a reason: the hold is read under its row lock, its
// version compared, a released one refused (409
// records.legal_hold_released), and the update guarded by its being
// active.
func (e *Endpoints) ReleaseHold(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Hold, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Hold{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return Hold{}, err
	}
	h, err := readHold(ctx, tx, id, true)
	if err != nil {
		return Hold{}, err
	}
	if err := ifMatch(h.Version); err != nil {
		return Hold{}, err
	}
	if h.ReleasedAt != nil {
		return Hold{}, problem.Conflict("records.legal_hold_released", "The legal hold is released already; a hold is released once.")
	}
	if _, err := tx.Exec(ctx, `UPDATE records.legal_hold SET released_at = now(), released_by = $2, release_reason = $3, version = version + 1, updated_by = $2
		WHERE id = $1 AND released_at IS NULL`, id, p.ID, reason); err != nil {
		return Hold{}, fmt.Errorf("records: release legal hold %s: %w", id, err)
	}
	if h, err = readHold(ctx, tx, id, false); err != nil {
		return Hold{}, err
	}
	return h, recordHold(ctx, "records.legal_hold.release", h, map[string]any{"reason": reason})
}

// recordHold adds the audit record of a change of a hold (detail: what
// the change set) with what it covers (ADR-0011). A hold publishes no
// event: it changes nothing outside the context, and the runs it stops
// say so on their own records.
func recordHold(ctx context.Context, action string, h Hold, detail map[string]any) error {
	detail["scope"], detail["status"] = h.Scope, h.Status()
	if h.Scope == HoldBusinessPartner {
		detail["partner_id"], detail["partner_number"] = *h.PartnerID, *h.PartnerNumber
	} else {
		detail["legal_entity_id"], detail["fiscal_year"] = *h.LegalEntityID, *h.FiscalYear
	}
	return audit.Record(ctx, action, "records.legal_hold", h.ID, detail)
}

// partnerHold is the earliest active hold of the partner, if any.
func partnerHold(ctx context.Context, tx pgx.Tx, partner uuid.UUID) (*uuid.UUID, error) {
	return firstHold(ctx, tx, `scope = 'business_partner' AND partner_id = $1`, partner)
}

// yearHold is the earliest active hold of the company's fiscal year, if
// any.
func yearHold(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID, year int16) (*uuid.UUID, error) {
	return firstHold(ctx, tx, `scope = 'fiscal_year' AND legal_entity_id = $1 AND fiscal_year = $2`, legalEntity, year)
}

func firstHold(ctx context.Context, tx pgx.Tx, where string, args ...any) (*uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM records.legal_hold WHERE released_at IS NULL AND `+where+` ORDER BY created_at, id LIMIT 1`, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("records: active legal holds: %w", err)
	}
	return &id, nil
}

// yearHeld refuses archiving a company's fiscal year an active hold
// covers, naming the hold.
func yearHeld(ctx context.Context, tx pgx.Tx, company string, legalEntity uuid.UUID, year int16) error {
	hold, err := yearHold(ctx, tx, legalEntity, year)
	if err != nil || hold == nil {
		return err
	}
	return problem.Conflict("records.legal_hold", fmt.Sprintf("Fiscal year %d of company %s is under legal hold %s; it is not archived until every "+
		"hold of it is released (GET /v1/legal-holds).", year, company, hold))
}

// heldPartners are the partners an active hold covers.
func heldPartners(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]bool, error) {
	rows, _ := tx.Query(ctx, `SELECT DISTINCT partner_id FROM records.legal_hold WHERE released_at IS NULL AND scope = 'business_partner'`)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("records: partners under legal hold: %w", err)
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// heldYears are the company's fiscal years an active hold covers.
func heldYears(ctx context.Context, tx pgx.Tx, le tenancy.Entity) ([]int16, error) {
	rows, _ := tx.Query(ctx, `SELECT DISTINCT fiscal_year FROM records.legal_hold WHERE released_at IS NULL AND scope = 'fiscal_year' AND legal_entity_id = $1`, le.ID)
	years, err := pgx.CollectRows(rows, pgx.RowTo[int16])
	if err != nil {
		return nil, fmt.Errorf("records: legal holds of company %s: %w", le.Code, err)
	}
	return years, nil
}
