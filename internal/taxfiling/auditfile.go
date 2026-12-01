package taxfiling

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The FTA VAT Audit File (T65g; ADR-0061 §10-§12 and As built T65g): a
// person asks for the file of an FTA registration and a period; the
// request queues it with its Operation in the request's transaction and
// the AuditFileWriter builds it (faf.go, faf_build.go), writes it once to
// object storage and records it ready, or failed with the problem that
// stopped it.

// KindAuditFile is the kind of an audit file's Operation.
const KindAuditFile = "tax.audit_file"

// Statuses of an audit file.
const (
	AuditFileQueued = "queued"
	AuditFileReady  = "ready"
	AuditFileFailed = "failed"
)

// ftaAuthority is the authority whose registrations have an audit file:
// the UAE's Federal Tax Authority.
const ftaAuthority = "FTA"

// maxAuditDays is the most days a file's period ends after its first: the
// longest fiscal year, 53 weeks, as the database checks it.
const maxAuditDays = 370

// AuditFile is a generated or queued audit file: what it covers, its
// status, its Operation, and once ready its file's hash, size and counts.
type AuditFile struct {
	ID               uuid.UUID
	RegistrationID   uuid.UUID
	RegistrationCode string
	LegalEntities    []uuid.UUID // the registration's companies, registrant first
	From, To         time.Time
	FormatVersion    string
	Status           string
	OperationID      uuid.UUID
	ObjectKey        *string
	SHA256           []byte
	Size             *int64
	PurchaseLines    *int32
	SupplyLines      *int32
	LedgerLines      *int32
	FailureCode      *string
	ReadyAt          *time.Time
	RequestedBy      uuid.UUID
	CreatedAt        time.Time
	Version          int32
}

// auditFileSelect reads files with their registration's code and
// companies, registrant first, by subqueries, so that a listing's keyset
// (f's created_at and id) names its own columns.
const auditFileSelect = `SELECT f.id, f.registration_id,
		(SELECT r.code FROM tax.registration r WHERE r.tenant_id = f.tenant_id AND r.id = f.registration_id),
		(SELECT r.legal_entity_id || r.group_member_ids FROM tax.registration r WHERE r.tenant_id = f.tenant_id AND r.id = f.registration_id),
		f.period_from, f.period_to, f.format_version, f.status, f.operation_id, f.object_key, f.sha256, f.size_bytes, f.purchase_lines,
		f.supply_lines, f.ledger_lines, f.failure_code, f.ready_at, f.requested_by, f.created_at, f.version
	FROM tax.audit_file f`

func scanAuditFile(row pgx.Row) (AuditFile, error) {
	var f AuditFile
	err := row.Scan(&f.ID, &f.RegistrationID, &f.RegistrationCode, &f.LegalEntities, &f.From, &f.To, &f.FormatVersion, &f.Status, &f.OperationID,
		&f.ObjectKey, &f.SHA256, &f.Size, &f.PurchaseLines, &f.SupplyLines, &f.LedgerLines, &f.FailureCode, &f.ReadyAt, &f.RequestedBy,
		&f.CreatedAt, &f.Version)
	return f, errs.Wrapf(err, "scan tax audit file")
}

// auditFilePath is an audit file's path, its Operation's resource.
func auditFilePath(id uuid.UUID) string { return "/v1/tax-audit-files/" + id.String() }

// auditFileKey is where an audit file's bytes are kept, written once:
// under its id and their SHA-256, so the key names exactly the bytes the
// file records.
func auditFileKey(tenant, id uuid.UUID, sum [32]byte) string {
	return blobstore.Key(tenant, blobstore.KindTaxAuditFiles, id.String()+"."+hex.EncodeToString(sum[:])+".csv")
}

func auditFileNotFound() error { return problem.NotFoundOf("tax audit file") }

// noObjects is the answer while the server has no object storage.
func noObjects() error {
	return problem.Unavailable("Object storage is not configured on this server; audit files cannot be written or read.", 0)
}

// RequestAuditFile queues the audit file of a registration the caller
// sees, covering only companies they may act in, an FTA registration, for
// the period from..to (dates, both included; one day to 371 days), with
// its Operation. Audited.
func (e *Endpoints) RequestAuditFile(ctx context.Context, registration uuid.UUID, from, to time.Time) (operations.Operation, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return operations.Operation{}, err
	}
	if to.Before(from) || to.Sub(from) > maxAuditDays*24*time.Hour {
		return operations.Operation{}, problem.Unprocessable("request.validation_failed", "The request is not valid: the period's last day is not "+
			"before its first and at most 370 days after it.", problem.FieldError{Field: "to", Code: "out_of_range", Message: "from <= to <= from + 370 days"})
	}
	if e.Objects == nil {
		return operations.Operation{}, noObjects()
	}
	r, err := e.auditRegistration(ctx, registration)
	if err != nil {
		return operations.Operation{}, err
	}
	id := uuid.Must(uuid.NewV7())
	op, err := operations.StartFor(ctx, KindAuditFile, map[string]any{"registration_id": r.ID, "from": from.Format(time.DateOnly),
		"to": to.Format(time.DateOnly)}, auditFilePath(id))
	if err != nil {
		return operations.Operation{}, fmt.Errorf("taxfiling: operation of audit file of %s: %w", r.Code, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tax.audit_file (tenant_id, id, registration_id, period_from, period_to, operation_id, requested_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, p.TenantID, id, r.ID, from, to, op.ID, p.ID); err != nil {
		return operations.Operation{}, fmt.Errorf("taxfiling: queue audit file of %s: %w", r.Code, err)
	}
	return op, audit.Record(ctx, "tax.audit_file.request", "tax.audit_file", id, map[string]any{"registration_id": r.ID,
		"registration_code": r.Code, "from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly), "operation_id": op.ID})
}

// auditRegistration is a registration the caller sees (as
// listTaxRegistrations shows it), covering only companies they may act
// in (403 tax.registration_companies), whose authority is the FTA (422
// tax.audit_file_not_fta).
func (e *Endpoints) auditRegistration(ctx context.Context, id uuid.UUID) (Registration, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Registration{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Registration{}, err
	}
	rows, _ := tx.Query(ctx, registrationSelect+` WHERE `+visible+` AND id = $3`, access.All, access.IDs, id)
	r, err := pgx.CollectExactlyOneRow(rows, scanRegistration)
	if errors.Is(err, pgx.ErrNoRows) {
		return Registration{}, problem.ReferenceNotFound("registration_id", "tax registration", "a registration listTaxRegistrations shows")
	}
	if err != nil {
		return Registration{}, fmt.Errorf("taxfiling: tax registration %s: %w", id, err)
	}
	if slices.ContainsFunc(append([]uuid.UUID{r.LegalEntityID}, r.Members...), func(le uuid.UUID) bool { return !access.Allows(le) }) {
		return Registration{}, problem.Forbidden("tax.registration_companies",
			"An audit file of registration "+r.Code+" reads every company it covers, and the caller may not act in all of them.")
	}
	if r.Authority != ftaAuthority {
		return Registration{}, problem.Unprocessable("tax.audit_file_not_fta", "Registration "+r.Code+" is with "+r.Authority+
			"; the FTA VAT Audit File is a UAE registration's (authority FTA).", problem.FieldError{Field: "registration_id", Code: "not_fta",
			Message: "an FTA registration"})
	}
	return r, nil
}

// AuditFile is an audit file whose every company the caller may act in;
// any other is not found.
func (e *Endpoints) AuditFile(ctx context.Context, id uuid.UUID) (AuditFile, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return AuditFile{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return AuditFile{}, err
	}
	f, err := scanAuditFile(tx.QueryRow(ctx, auditFileSelect+` WHERE f.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !allowsAll(access, f.LegalEntities)) {
		return AuditFile{}, auditFileNotFound()
	}
	if err != nil {
		return AuditFile{}, fmt.Errorf("taxfiling: tax audit file %s: %w", id, err)
	}
	return f, nil
}

func allowsAll(access authz.Access, entities []uuid.UUID) bool {
	return !slices.ContainsFunc(entities, func(le uuid.UUID) bool { return !access.Allows(le) })
}

// AuditFilesQuery filters the audit files listed: a registration's, and
// by status.
type AuditFilesQuery struct {
	Registration uuid.UUID
	Status       string
	Page         pagination.Request
}

var auditFileSort = pagination.Sort{Default: "created_at", DefaultDesc: true, Fields: []pagination.Field{
	{Name: "created_at", Column: "f.created_at", Type: "timestamptz"},
}}

// AuditFiles lists a page of a registration's audit files, newest first,
// and the next page's token ("" on the last): of a registration the
// caller sees covering only companies they may act in, as
// RequestAuditFile asks for one.
func (e *Endpoints) AuditFiles(ctx context.Context, q AuditFilesQuery) ([]AuditFile, string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, "", err
	}
	ks, err := e.Pages.Keyset(auditFileSort, fmt.Sprintf("listTaxAuditFiles|%s|%s", q.Registration, q.Status), q.Page)
	if err != nil {
		return nil, "", err
	}
	if _, err := e.auditRegistration(ctx, q.Registration); err != nil {
		return nil, "", err
	}
	query, args := ks.SQL(auditFileSelect+` WHERE f.registration_id = $1 AND ($2 = '' OR f.status = $2)`, []any{q.Registration, q.Status})
	rows, _ := tx.Query(ctx, query, args...)
	fs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AuditFile, error) { return scanAuditFile(r) })
	if err != nil {
		return nil, "", fmt.Errorf("taxfiling: list tax audit files: %w", err)
	}
	fs, next := pagination.Page(ks, fs, func(f AuditFile) (string, uuid.UUID) { return pagination.Instant(f.CreatedAt), f.ID })
	return fs, next, nil
}

// AuditFileContent is a ready audit file's bytes as the store holds them,
// once their SHA-256 is the one recorded (409 tax.audit_file_changed
// otherwise); a file not ready has none (409 tax.audit_file_not_ready).
func (e *Endpoints) AuditFileContent(ctx context.Context, id uuid.UUID) (AuditFile, []byte, error) {
	f, err := e.AuditFile(ctx, id)
	if err != nil {
		return AuditFile{}, nil, err
	}
	if f.Status != AuditFileReady {
		return AuditFile{}, nil, problem.Conflict("tax.audit_file_not_ready", "Tax audit file "+id.String()+" is "+f.Status+"; only a ready file has content.")
	}
	if e.Objects == nil {
		return AuditFile{}, nil, noObjects()
	}
	content, _, err := e.Objects.Get(ctx, *f.ObjectKey)
	if err != nil {
		return AuditFile{}, nil, problem.Unavailable("The file store did not return the audit file; try again.", 30).WithCause(err)
	}
	if sum := sha256.Sum256(content); !bytes.Equal(sum[:], f.SHA256) {
		return AuditFile{}, nil, auditFileChanged(*f.ObjectKey)
	}
	return f, content, nil
}

// auditFileChanged refuses stored bytes that are not the file's.
func auditFileChanged(key string) *problem.Problem {
	return problem.Conflict("tax.audit_file_changed", "The file store holds other bytes than the audit file's under "+key+"; they are not used.")
}
