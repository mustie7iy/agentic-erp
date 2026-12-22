package collections

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The statuses of a notice's e-mail (V071): EmailPending, queued or being
// sent; EmailSent, the tenant's mail server took it; EmailFailed, the
// server refused it or its last attempt failed; EmailWithdrawn, its run
// was cancelled before it went; EmailNoAddress, the customer has no
// dunning address in the company, so nothing was queued.
const (
	EmailPending   = "pending"
	EmailSent      = "sent"
	EmailFailed    = "failed"
	EmailWithdrawn = "withdrawn"
	EmailNoAddress = "no_address"
)

// Email is a notice of a run as an e-mail: a row of
// collections.dunning_email, or, with Status EmailNoAddress and no ID, a
// notice not queued for want of an address.
type Email struct {
	ID             *uuid.UUID
	NoticeID       uuid.UUID
	CustomerID     uuid.UUID
	CustomerNumber string
	Level          int32
	Status         string
	Recipient      string
	Language       string
	Attempts       int32
	NextAttemptAt  *time.Time
	LastError      *string
	SentAt         *time.Time
}

// Sent is what a send did: the e-mails it queued, those it queued again
// (failed before), and the run's notices counted by e-mail status after it
// (no_address for a notice never queued).
type Sent struct {
	Queued, Requeued int32
	ByStatus         map[string]int32
}

// SendRun e-mails the notices of a confirmed run to their customers over
// the tenant's mail server (V071, PO 2026-12-21): each notice whose
// customer has a dunning address in the company is written out as
// getDunningLetter writes it and queued, in the request's transaction,
// for the exchange (Mailer) to send after the commit. A notice queued or
// sent already is left as it is, so sending a run again queues only what
// was not; a failed one is queued again, to the customer's address and in
// the letter as they are now. A run that is not confirmed is refused (409
// collections.invalid_status); so is a tenant without an active mail
// server (409 collections.no_mail_server). The run is read under its row
// lock, so two sends and a cancellation wait for each other. Each queued
// e-mail is audited; no event is published.
func (e *Endpoints) SendRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Sent, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Sent{}, err
	}
	run, err := GetRun(ctx, id)
	if err != nil {
		return Sent{}, err
	}
	if err := lockConfirmed(ctx, tx, id, ifMatch); err != nil {
		return Sent{}, err
	}
	if _, ok, err := e.Mail.Server(ctx, tx); err != nil {
		return Sent{}, fmt.Errorf("collections: the mail server for dunning run %s: %w", id, err)
	} else if !ok {
		return Sent{}, problem.Conflict("collections.no_mail_server", "The tenant has no active mail server: an integration connector of the kind email "+
			"(createConnector) sends dunning letters.")
	}
	notices, err := proposal(ctx, tx, id)
	if err != nil {
		return Sent{}, err
	}
	q, err := e.toQueue(ctx, tx, run, notices)
	if err != nil {
		return Sent{}, err
	}
	now, out := clock.Now(e.Now), Sent{}
	for _, m := range q {
		if err := queue(ctx, tx, p, run, m, now); err != nil {
			return Sent{}, err
		}
		if m.failed != nil {
			out.Requeued++
		} else {
			out.Queued++
		}
	}
	out.ByStatus, err = emailCounts(ctx, tx, run.ID)
	return out, err
}

// emailCounts are the run's notices counted by e-mail status.
func emailCounts(ctx context.Context, tx pgx.Tx, run uuid.UUID) (map[string]int32, error) {
	rows, _ := tx.Query(ctx, `SELECT COALESCE(e.status, 'no_address'), count(*)::int
		FROM collections.dunning_notice n LEFT JOIN collections.dunning_email e ON e.dunning_notice_id = n.id
		WHERE n.dunning_run_id = $1 GROUP BY 1`, run)
	out := map[string]int32{}
	var status string
	var n int32
	if _, err := pgx.ForEachRow(rows, []any{&status, &n}, func() error { out[status] = n; return nil }); err != nil {
		return nil, fmt.Errorf("collections: count the e-mails of dunning run %s: %w", run, err)
	}
	return out, nil
}

// lockConfirmed reads the run under its row lock, refusing it at another
// version than the caller read (412) or not confirmed (409). Sending
// changes nothing of the run, so its version stays: the same If-Match
// sends it again.
func lockConfirmed(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error) error {
	var status string
	var version int32
	if err := tx.QueryRow(ctx, `SELECT status, version FROM collections.dunning_run WHERE id = $1 FOR UPDATE`, id).Scan(&status, &version); err != nil {
		return fmt.Errorf("collections: lock dunning run %s to send it: %w", id, err)
	}
	if err := ifMatch(version); err != nil {
		return err
	}
	if status != Confirmed {
		return problem.Conflict("collections.invalid_status", "The dunning run is not confirmed: only a confirmed run's notices are sent.")
	}
	return nil
}

// queued is a notice to queue: its letter, its address, and the e-mail it
// has already (failed) if any.
type queued struct {
	Letter
	recipient string
	failed    *uuid.UUID
}

// toQueue are the notices to queue: those with an address and no e-mail,
// or a failed one.
func (e *Endpoints) toQueue(ctx context.Context, tx pgx.Tx, run Run, notices []Notice) ([]queued, error) {
	had, err := emailStatuses(ctx, tx, run.ID)
	if err != nil {
		return nil, err
	}
	var open []Notice
	for _, n := range notices {
		if s, ok := had[n.ID]; !ok || s.status == EmailFailed {
			open = append(open, n)
		}
	}
	if len(open) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(open))
	for i, n := range open {
		ids[i] = n.CustomerID
	}
	to, err := recipientsOf(ctx, tx, run.LegalEntityID, ids)
	if err != nil {
		return nil, err
	}
	letters, err := e.letters(ctx, run, open)
	if err != nil {
		return nil, err
	}
	var out []queued
	for i, n := range open {
		if addr, ok := to[n.CustomerID]; ok {
			q := queued{Letter: letters[i], recipient: addr}
			if s, ok := had[n.ID]; ok {
				q.failed = &s.id
			}
			out = append(out, q)
		}
	}
	return out, nil
}

type emailStatus struct {
	id     uuid.UUID
	status string
}

// emailStatuses are the run's e-mails' ids and statuses by notice.
func emailStatuses(ctx context.Context, tx pgx.Tx, run uuid.UUID) (map[uuid.UUID]emailStatus, error) {
	rows, _ := tx.Query(ctx, `SELECT dunning_notice_id, id, status FROM collections.dunning_email WHERE dunning_run_id = $1`, run)
	out := map[uuid.UUID]emailStatus{}
	var notice uuid.UUID
	var s emailStatus
	if _, err := pgx.ForEachRow(rows, []any{&notice, &s.id, &s.status}, func() error {
		out[notice] = s
		return nil
	}); err != nil {
		return nil, fmt.Errorf("collections: the e-mails of dunning run %s: %w", run, err)
	}
	return out, nil
}

// queue writes the notice's e-mail, due now: a new row, or a failed one
// queued again from no attempt. Its audit record names the run, the
// notice and the customer, not the address or the text.
func queue(ctx context.Context, tx pgx.Tx, p reqctx.Principal, run Run, q queued, now time.Time) error {
	id, action := uuid.Must(uuid.NewV7()), "collections.dunning_email.queue"
	if q.failed != nil {
		id, action = *q.failed, "collections.dunning_email.requeue"
		if _, err := tx.Exec(ctx, `UPDATE collections.dunning_email SET status = 'pending', attempts = 0, next_attempt_at = $2, last_error = NULL,
				recipient = $3, language = $4, subject = $5, body = $6, version = version + 1, updated_by = $7
			WHERE id = $1 AND status = 'failed'`, id, now, q.recipient, q.Language, q.Subject, q.Body, p.ID); err != nil {
			return fmt.Errorf("collections: queue the e-mail of dunning notice %s again: %w", q.NoticeID, err)
		}
	} else if _, err := tx.Exec(ctx, `INSERT INTO collections.dunning_email (tenant_id, id, dunning_run_id, dunning_notice_id, legal_entity_id,
			customer_id, customer_number, recipient, language, subject, body, status, next_attempt_at, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'pending', $12, $13, $13)`, p.TenantID, id, run.ID, q.NoticeID, run.LegalEntityID,
		q.CustomerID, q.CustomerNumber, q.recipient, q.Language, q.Subject, q.Body, now, p.ID); err != nil {
		return fmt.Errorf("collections: queue the e-mail of dunning notice %s: %w", q.NoticeID, err)
	}
	return audit.Record(ctx, action, "collections.dunning_email", id, map[string]any{"dunning_run_id": run.ID, "dunning_notice_id": q.NoticeID,
		"customer_number": q.CustomerNumber, "level": q.Level, "language": q.Language, "source": q.Source})
}

// EmailFilter narrows a run's e-mails: by status, customer and level;
// nil: any.
type EmailFilter struct {
	Status     *string
	CustomerID *uuid.UUID
	Level      *int32
}

var emailSort = pagination.Sort{Default: "customer_number", Fields: []pagination.Field{
	{Name: "customer_number", Column: "customer_number", Type: "text"},
}}

// runEmails are a page of the run's notices as e-mails, by customer
// number then notice: each notice's e-mail, or no_address for one never
// queued.
func runEmails(ctx context.Context, tx pgx.Tx, run uuid.UUID, f EmailFilter, ks *pagination.Keyset) ([]Email, error) {
	q, args := ks.SQL(`SELECT email_id, id, customer_id, customer_number, level, status, recipient, language, attempts, next_attempt_at, last_error, sent_at
		FROM (SELECT e.id AS email_id, n.id, n.customer_id, n.customer_number, n.level, COALESCE(e.status, 'no_address') AS status,
				COALESCE(e.recipient, '') AS recipient, COALESCE(e.language, '') AS language, COALESCE(e.attempts, 0) AS attempts,
				e.next_attempt_at, e.last_error, e.sent_at
			FROM collections.dunning_notice n LEFT JOIN collections.dunning_email e ON e.dunning_notice_id = n.id
			WHERE n.dunning_run_id = $1) m
		WHERE ($2::text IS NULL OR status = $2) AND ($3::uuid IS NULL OR customer_id = $3) AND ($4::int IS NULL OR level = $4)`,
		[]any{run, f.Status, f.CustomerID, f.Level})
	rows, _ := tx.Query(ctx, q, args...)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Email, error) {
		var m Email
		err := r.Scan(&m.ID, &m.NoticeID, &m.CustomerID, &m.CustomerNumber, &m.Level, &m.Status, &m.Recipient, &m.Language, &m.Attempts,
			&m.NextAttemptAt, &m.LastError, &m.SentAt)
		return m, errs.Wrapf(err, "scan dunning e-mail")
	})
	if err != nil {
		return nil, fmt.Errorf("collections: the e-mails of dunning run %s: %w", run, err)
	}
	return out, nil
}

// RunEmails are a page of the notices of a run of a company the caller
// may act in as e-mails.
func RunEmails(ctx context.Context, id uuid.UUID, f EmailFilter, ks *pagination.Keyset) ([]Email, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := GetRun(ctx, id); err != nil {
		return nil, err
	}
	return runEmails(ctx, tx, id, f, ks)
}
