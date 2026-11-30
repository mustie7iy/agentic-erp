package taxfiling

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
	"github.com/mustie7iy/agentic-erp/internal/platform/worker"
)

// Requesters tells whether the person who asked for an audit file may
// still act (identity context, identity.Actors): one blocked or
// deprovisioned since is refused with a business problem (PO 2026-11-03).
type Requesters interface {
	MayAct(ctx context.Context, tx pgx.Tx, id uuid.UUID) error
}

// AuditFileWriter writes the audit files queued, as the records context's
// archiver writes archiving runs (ADR-0079 §6, T99b; ADR-0061 As built
// T65g: a worker of every replica, with or without the workflow engine,
// writes what goes to object storage): a round finds the tenants with
// queued files, then, per file, claims it in a transaction of its tenant
// (FOR UPDATE SKIP LOCKED, so replicas share the queue), checks that its
// Operation was not cancelled and that its requester may still act,
// builds the file, writes it to object storage under the file's id and
// records it ready, all in that transaction. The object's key names the
// file and the bytes' hash, so a round run again after a commit whose
// acknowledgement was lost finds the file still queued, builds it again
// and finds the same bytes under the same key (or, the books changed
// meanwhile, writes its own beside the unrecorded ones); either way the
// file records the bytes it names and is recorded and published once. A
// business problem fails the file and its Operation; the store not
// answering leaves it queued for the next round.
type AuditFileWriter struct {
	Endpoints  *Endpoints
	Requesters Requesters
	Pool       *database.Pool
	AppRole    string        // erp_app: claims and writes in the tenant's scope
	WorkerRole string        // erp_worker: finds the tenants with queued files
	Interval   time.Duration // idle wait between rounds; default 5s
	Log        *slog.Logger  // where failed rounds are reported; nil: not reported
	// Begin starts transactions; nil means Pool.Begin. Tests replace it to
	// inject database failures.
	Begin database.BeginFunc
}

// AuditFileWriterActor is the principal of the writer's changes, in every
// tenant; who asked for a file is kept on it.
var AuditFileWriterActor = uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:agentic-erp:tax-audit-file-writer"))

func (w *AuditFileWriter) begin(ctx context.Context, s database.Scope) (pgx.Tx, error) {
	return database.BeginActive(ctx, w.Pool, w.Begin, s)
}

// tenants returns the tenants with queued files.
func (w *AuditFileWriter) tenants(ctx context.Context) ([]uuid.UUID, error) {
	tenants, err := database.Tenants(ctx, w.Pool, w.Begin, w.WorkerRole,
		`SELECT DISTINCT tenant_id FROM tax.audit_file WHERE status = 'queued' AND tenant_id IN `+database.ActiveTenants)
	if err != nil {
		return nil, fmt.Errorf("taxfiling: list the tenants with queued audit files: %w", err)
	}
	return tenants, nil
}

func (w *AuditFileWriter) queue() worker.Queue {
	return worker.Queue{Name: "tax audit file writer", Tenants: w.tenants, One: w.one}
}

// RunOnce writes every queued file and returns how many it settled. A
// tenant whose file fails on the machinery is left for the next round;
// the others go on.
func (w *AuditFileWriter) RunOnce(ctx context.Context) (int, error) { return w.queue().RunOnce(ctx) }

// Run writes files until ctx ends; errors are logged and retried after
// the interval.
func (w *AuditFileWriter) Run(ctx context.Context) {
	worker.Loop(ctx, w.Interval, 5*time.Second, w.queue().Round, w.Log, "tax audit file writing failed")
}

// one settles the tenant's next queued file and reports whether there was
// one.
func (w *AuditFileWriter) one(ctx context.Context, tenant uuid.UUID) (bool, error) {
	did := false
	err := uow.Job{Begin: w.begin, Scope: database.Scope{Role: w.AppRole, TenantID: tenant}, Name: "taxfiling: audit file", Now: w.Endpoints.Now}.Tx(ctx,
		func(ctx context.Context, tx pgx.Tx) (bool, error) {
			f, err := scanAuditFile(tx.QueryRow(ctx, auditFileSelect+` WHERE f.status = 'queued' ORDER BY f.created_at, f.id LIMIT 1 FOR UPDATE SKIP LOCKED`))
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, fmt.Errorf("taxfiling: claim an audit file: %w", err)
			}
			did = true
			actor := reqctx.Principal{ID: AuditFileWriterActor, Kind: reqctx.KindSystem, TenantID: tenant}
			ctx = authz.ActingFor(ctx, f.LegalEntities...)
			return true, uow.Act(ctx, tx, actor, w.Endpoints.Now, func(ctx context.Context) error { return w.settle(ctx, tx, f, w.write(ctx, tx, tenant, f)) })
		})
	return did, err
}

// settle fails the file and its Operation on a business problem (one
// below 500), which another round would meet again; any other error is
// the machinery's, returned so that the file stays queued. The Operation
// of a file cancelled is cancelled already.
func (w *AuditFileWriter) settle(ctx context.Context, tx pgx.Tx, f AuditFile, err error) error {
	var p *problem.Problem
	if err == nil || !errors.As(err, &p) || p.Status >= http.StatusInternalServerError {
		return err
	}
	if w.Log != nil {
		w.Log.WarnContext(ctx, "tax audit file failed", "tax_audit_file", f.ID, "code", p.Code, "detail", p.Detail)
	}
	if _, err := tx.Exec(ctx, `UPDATE tax.audit_file SET status = 'failed', failure_code = $2, version = version + 1 WHERE id = $1`, f.ID, p.Code); err != nil {
		return fmt.Errorf("taxfiling: fail audit file %s: %w", f.ID, err)
	}
	if p.Code != codeAuditFileCancelled {
		if _, err := operations.Fail(ctx, f.OperationID, p); err != nil {
			return fmt.Errorf("taxfiling: fail the operation of audit file %s: %w", f.ID, err)
		}
	}
	return audit.Record(ctx, "tax.audit_file.fail", "tax.audit_file", f.ID, map[string]any{"registration_id": f.RegistrationID,
		"registration_code": f.RegistrationCode, "code": p.Code, "operation_id": f.OperationID, "requested_by": f.RequestedBy})
}

const codeAuditFileCancelled = "tax.audit_file_cancelled"

// write builds the file and records it ready: once its Operation is not
// cancelled (read under its lock, so a cancellation cannot slip in before
// the Operation is finished) and its requester may still act.
func (w *AuditFileWriter) write(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, f AuditFile) error {
	cancelled, err := operations.IsCancelled(ctx, f.OperationID, true)
	if err != nil {
		return fmt.Errorf("taxfiling: operation of audit file %s: %w", f.ID, err)
	}
	if cancelled {
		return problem.New(http.StatusUnprocessableEntity, codeAuditFileCancelled, "Audit file cancelled",
			"The audit file's operation was cancelled before the file was written.")
	}
	if err := w.Requesters.MayAct(ctx, tx, f.RequestedBy); err != nil {
		return fmt.Errorf("taxfiling: requester of audit file %s: %w", f.ID, err)
	}
	e := w.Endpoints
	s, err := e.auditScope(ctx, f)
	if err != nil {
		return err
	}
	tables, counts, err := e.fafTables(ctx, s)
	if err != nil {
		return err
	}
	built, err := fafWrite(tables)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(built)
	key := auditFileKey(tenant, f.ID, sum)
	if err := e.keep(ctx, key, built); err != nil {
		return err
	}
	codes := make([]string, len(s.entities))
	for i, id := range s.entities {
		codes[i] = s.companies[id]
	}
	return w.complete(ctx, tx, f, key, built, counts, codes)
}

// auditScope is what the file covers: the registration's companies,
// which must all keep their books in AED (tax.audit_file_aed_unknown
// otherwise: the file's amounts are AED's, Appendix 5), the registrant's
// name, the registration's number in clear (Appendix 5's TRN), the
// period, and the registrant's date today in its time zone
// (FAFCreationDate).
func (e *Endpoints) auditScope(ctx context.Context, f AuditFile) (fafScope, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return fafScope{}, err
	}
	s := fafScope{code: f.RegistrationCode, entities: f.LegalEntities, companies: map[uuid.UUID]string{}, from: f.From, to: f.To, product: e.Product}
	var sealed []byte
	if err := tx.QueryRow(ctx, `SELECT number_cipher FROM tax.registration WHERE id = $1`, f.RegistrationID).Scan(&sealed); err != nil {
		return fafScope{}, fmt.Errorf("taxfiling: number of registration %s: %w", s.code, err)
	}
	if s.trn, err = e.Keys.Open(ctx, p.TenantID, sealed); err != nil {
		return fafScope{}, fmt.Errorf("taxfiling: open the number of registration %s: %w", s.code, err)
	}
	var registrant string
	for i, id := range s.entities {
		le, ok, err := e.LegalEntities.Entity(ctx, id)
		if err != nil {
			return fafScope{}, err
		}
		if !ok { // legal entities are never deleted, and Setup names only existing ones
			return fafScope{}, fmt.Errorf("taxfiling: no legal entity %s for tax registration %s", id, s.code)
		}
		if le.LocalCurrency != accountingInAED {
			return fafScope{}, aedUnknown(fmt.Sprintf("Company %s of registration %s keeps its books in %s; the FTA VAT Audit File's amounts are AED's.",
				le.Code, s.code, le.LocalCurrency))
		}
		s.companies[id] = le.Code
		if i == 0 {
			s.name, registrant = le.Name, le.Code
		}
	}
	day, err := config.DocumentDay(ctx, e.Settings, registrant, clock.Now(e.Now))
	if err != nil {
		return fafScope{}, fmt.Errorf("taxfiling: audit file of %s: %w", s.code, err)
	}
	s.createdOn = day.Date
	return s, nil
}

// keep writes the file under its key. A key that holds bytes already
// holds these (the key names their hash): an earlier round's, whose
// transaction was lost.
func (e *Endpoints) keep(ctx context.Context, key string, content []byte) error {
	err := e.Objects.Put(ctx, key, content, blobstore.PutOptions{ContentType: "text/csv"})
	if err == nil || errors.Is(err, blobstore.ErrExists) {
		return nil
	}
	return problem.Unavailable("The file store did not take the audit file; the writer tries again.", 30).WithCause(err)
}

// complete records the file ready with its hash, size and counts,
// succeeds its Operation, audits it and publishes TaxAuditFileGenerated:
// ids, the companies' codes, the period, the figures; no name and no TRN
// (ADR-0061 §12).
func (w *AuditFileWriter) complete(ctx context.Context, tx pgx.Tx, f AuditFile, key string, content []byte, c fafCounts, companies []string) error {
	sum := sha256.Sum256(content)
	if _, err := tx.Exec(ctx, `UPDATE tax.audit_file SET status = 'ready', object_key = $2, sha256 = $3, size_bytes = $4, purchase_lines = $5,
		supply_lines = $6, ledger_lines = $7, ready_at = $8, version = version + 1 WHERE id = $1`,
		f.ID, key, sum[:], len(content), c.purchases, c.supplies, c.ledger, clock.Now(w.Endpoints.Now)); err != nil {
		return fmt.Errorf("taxfiling: complete audit file %s: %w", f.ID, err)
	}
	figures := map[string]any{"purchase_lines": c.purchases, "supply_lines": c.supplies, "ledger_lines": c.ledger}
	if _, err := operations.Succeed(ctx, f.OperationID, auditFilePath(f.ID), figures); err != nil {
		return fmt.Errorf("taxfiling: succeed the operation of audit file %s: %w", f.ID, err)
	}
	payload := map[string]any{"tax_audit_file_id": f.ID, "registration_id": f.RegistrationID, "registration_code": f.RegistrationCode,
		"legal_entity_ids": f.LegalEntities, "company_codes": companies, "period_from": f.From.Format(time.DateOnly), "period_to": f.To.Format(time.DateOnly),
		"format_version": f.FormatVersion, "sha256": hex.EncodeToString(sum[:]), "size_bytes": len(content), "purchase_lines": c.purchases,
		"supply_lines": c.supplies, "ledger_lines": c.ledger, "operation_id": f.OperationID, "requested_by": f.RequestedBy}
	return audit.Record(ctx, "tax.audit_file.generate", "tax.audit_file", f.ID, payload,
		outbox.Event{Context: "tax", Name: "tax_audit_file_generated", AggregateType: "tax.audit_file", AggregateID: f.ID, Payload: payload})
}
