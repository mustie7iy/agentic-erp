package collections

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
	"github.com/mustie7iy/agentic-erp/internal/platform/worker"
)

// MailServers is the tenant's mail server (V071): integration's active
// connector of the kind email (integration.Mail), read in the
// transaction and opened, its password resolved under the tenant's own
// namespace, with none open.
type MailServers interface {
	Server(ctx context.Context, tx pgx.Tx) (smtpclient.Settings, bool, error)
	Open(ctx context.Context, tenant uuid.UUID, s smtpclient.Settings) (smtpclient.Server, error)
}

// MailerActor is the principal of the dunning mailer's changes, in every
// tenant.
var MailerActor = uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:agentic-erp:dunning-mailer"))

// Mailer sends the dunning e-mails SendRun queued (V071, PO 2026-12-21),
// as integration's WMS exchange sends its messages (ADR-0082 As built
// S2q): a round finds the tenants with e-mails due; per e-mail it claims
// it in one short transaction of its tenant (FOR UPDATE SKIP LOCKED, so
// replicas share the queue) and reads the mail server, submits it with no
// transaction open, and records the outcome in a second transaction,
// guarded by the row version its claim wrote (ADR-0008). A failed attempt
// is tried again after mailBackoff; the server's refusal (a 5xx reply) or
// the last attempt's failure leaves it failed, never dropped: sending the
// run again queues it anew. A claim whose outcome never came lapses and is
// claimed again; its Message-ID is the e-mail's, the same each attempt, so
// a server or a reader can tell a copy. An e-mail of a run cancelled
// before it went is withdrawn. Each outcome is audited; no event.
type Mailer struct {
	Pool       *database.Pool
	AppRole    string // erp_app: claims and records in the tenant's scope
	WorkerRole string // erp_worker: finds the tenants with e-mails due
	Mail       MailServers
	// Send submits a message; nil: smtpclient.Send.
	Send     func(ctx context.Context, s smtpclient.Server, m smtpclient.Message) error
	Interval time.Duration // idle wait between rounds; default 2s
	Log      *slog.Logger  // where failed attempts are reported; nil: not reported
	Now      func() time.Time
	// Begin starts transactions; nil means Pool.Begin. Tests replace it to
	// inject database failures.
	Begin database.BeginFunc
}

// mailBackoff is the wait after each failed attempt, as the WMS exchange
// waits: 1, 5 and 15 minutes, 1 and 4 hours; the sixth attempt's failure
// is final.
var mailBackoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour}

var maxMailAttempts = len(mailBackoff) + 1

// mailLease is how long a claim lasts before it lapses: a password read
// and a submission, each within smtpclient.DialTimeout and mailCallTimeout.
const mailLease = 3 * mailCallTimeout

// mailCallTimeout bounds one submission.
const mailCallTimeout = 30 * time.Second

// mailFinishBound is how long recording an outcome may take once the
// worker's context has ended.
const mailFinishBound = 10 * time.Second

// The codes a failed attempt records.
const (
	mailRefused        = "collections.mail_refused"         // a 5xx reply: final
	mailSignInRefused  = "collections.mail_sign_in_refused" // a 5xx reply to the sign-in or the sender: final, the connector's to put right
	mailDeferred       = "collections.mail_deferred"        // a 4xx reply
	mailUnreachable    = "collections.mail_unreachable"     // no connection, TLS refused, timed out
	mailInsecure       = "collections.mail_insecure"        // the server offered no STARTTLS
	mailNoServer       = "collections.no_mail_server"       // no active email connector now
	mailOutcomeUnknown = "collections.mail_outcome_unknown" // the last attempt's claim lapsed
)

// mailClaim is an e-mail claimed for sending.
type mailClaim struct {
	tenant, id, run, notice uuid.UUID
	customerNumber          string
	recipient, subject      string
	body                    string
	attempt                 int
	version                 int32
	server                  smtpclient.Settings
}

func (m *Mailer) begin(ctx context.Context, s database.Scope) (pgx.Tx, error) {
	return database.BeginOr(ctx, m.Pool, m.Begin, s)
}

func (m *Mailer) job(tenant uuid.UUID, step string) uow.Job {
	return uow.Job{Begin: m.begin, Scope: database.Scope{Role: m.AppRole, TenantID: tenant}, Name: "collections: " + step, Now: m.Now}
}

func mailerActor(tenant uuid.UUID) reqctx.Principal {
	return reqctx.Principal{ID: MailerActor, Kind: reqctx.KindSystem, TenantID: tenant}
}

// dueTenants returns the tenants with e-mails due.
func (m *Mailer) dueTenants(ctx context.Context) ([]uuid.UUID, error) {
	tenants, err := database.Tenants(ctx, m.Pool, m.Begin, m.WorkerRole,
		`SELECT DISTINCT tenant_id FROM collections.dunning_email WHERE status = 'pending' AND next_attempt_at <= $1 AND tenant_id IN `+database.ActiveTenants,
		clock.Now(m.Now))
	if err != nil {
		return nil, fmt.Errorf("collections: list the tenants with dunning e-mails due: %w", err)
	}
	return tenants, nil
}

func (m *Mailer) queue() worker.Queue {
	return worker.Queue{Name: "dunning mailer", Tenants: m.dueTenants, One: m.sendOne}
}

// SendOnce sends every due e-mail and returns how many it handled.
func (m *Mailer) SendOnce(ctx context.Context) (int, error) { return m.queue().RunOnce(ctx) }

// Run sends until ctx ends; errors are logged and retried after the
// interval.
func (m *Mailer) Run(ctx context.Context) {
	worker.Loop(ctx, m.Interval, 2*time.Second, m.queue().Round, m.Log, "dunning mailer failed")
}

// sendOne handles the tenant's next due e-mail and reports whether there
// was one: claimed and sent, or settled without a submission.
func (m *Mailer) sendOne(ctx context.Context, tenant uuid.UUID) (bool, error) {
	var c *mailClaim
	did := false
	if err := m.job(tenant, "claim a dunning e-mail").Tx(ctx, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		var err error
		c, did, err = m.claim(ctx, tx, tenant)
		return did, err
	}); err != nil || c == nil {
		return did, err
	}
	sendErr := m.submit(ctx, c)
	// The server may have the message: its outcome is recorded even when
	// the worker is stopping, within a bound.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailFinishBound)
	defer cancel()
	return true, m.job(tenant, "record a dunning e-mail's send").Tx(fctx, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		return m.finish(ctx, tx, c, sendErr)
	})
}

// claim locks the tenant's next due e-mail and claims it for a
// submission, once the mail server is read; an e-mail of a cancelled run
// is withdrawn, and no mail server now is a failed attempt.
func (m *Mailer) claim(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (*mailClaim, bool, error) {
	now := clock.Now(m.Now)
	c := &mailClaim{tenant: tenant}
	var runStatus string
	err := tx.QueryRow(ctx, `SELECT e.id, e.dunning_run_id, e.dunning_notice_id, e.customer_number, e.recipient, e.subject, e.body, e.attempts, r.status
		FROM collections.dunning_email e JOIN collections.dunning_run r ON r.id = e.dunning_run_id
		WHERE e.status = 'pending' AND e.next_attempt_at <= $1 ORDER BY e.next_attempt_at, e.id LIMIT 1 FOR UPDATE OF e SKIP LOCKED`, now).
		Scan(&c.id, &c.run, &c.notice, &c.customerNumber, &c.recipient, &c.subject, &c.body, &c.attempt, &runStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("collections: claim a dunning e-mail: %w", err)
	}
	settled := false
	err = uow.Act(ctx, tx, mailerActor(tenant), m.Now, func(ctx context.Context) error {
		switch {
		case runStatus != Confirmed:
			settled = true
			return withdraw(ctx, tx, c)
		case c.attempt >= maxMailAttempts: // the last attempt's claim lapsed
			c.attempt, settled = maxMailAttempts, true
			return failMail(ctx, tx, c, mailOutcomeUnknown)
		}
		c.attempt++
		s, ok, err := m.Mail.Server(ctx, tx)
		if err != nil || !ok {
			settled = true
			return m.retry(ctx, tx, c, noServer(err), now)
		}
		c.server = s
		return tx.QueryRow(ctx, `UPDATE collections.dunning_email SET attempts = $2, next_attempt_at = $3, version = version + 1 WHERE id = $1
			RETURNING version`, c.id, c.attempt, now.Add(mailLease)).Scan(&c.version)
	})
	if err != nil || settled {
		return nil, true, err
	}
	return c, true, nil
}

// noServer is the error of an attempt without a usable mail server: none
// active (collections.no_mail_server), or the one there refused as it is.
func noServer(err error) error {
	if err == nil {
		return problem.Conflict(mailNoServer, "The tenant has no active mail server.")
	}
	return err
}

// submit opens the server and submits the claimed e-mail, within its
// bound.
func (m *Mailer) submit(ctx context.Context, c *mailClaim) error {
	s, err := m.Mail.Open(ctx, c.tenant, c.server)
	if err != nil {
		return err
	}
	send := m.Send
	if send == nil {
		send = smtpclient.Send
	}
	ctx, cancel := context.WithTimeout(ctx, mailCallTimeout)
	defer cancel()
	_, domain, _ := strings.Cut(c.server.From, "@") // a validated address: it has one
	return send(ctx, s, smtpclient.Message{ID: c.id.String() + "@" + domain, From: c.server.From, FromName: c.server.FromName, To: c.recipient,
		Subject: c.subject, Body: c.body, Date: clock.Now(m.Now)})
}

// finish records the submission's outcome, if the claim still holds.
func (m *Mailer) finish(ctx context.Context, tx pgx.Tx, c *mailClaim, sendErr error) (bool, error) {
	var version int32
	if err := tx.QueryRow(ctx, `SELECT version FROM collections.dunning_email WHERE id = $1 FOR UPDATE`, c.id).Scan(&version); err != nil {
		return false, fmt.Errorf("collections: read dunning e-mail %s after its send: %w", c.id, err)
	}
	if version != c.version {
		return false, nil
	}
	err := uow.Act(ctx, tx, mailerActor(c.tenant), m.Now, func(ctx context.Context) error {
		if sendErr != nil {
			return m.retry(ctx, tx, c, sendErr, clock.Now(m.Now))
		}
		if _, err := tx.Exec(ctx, `UPDATE collections.dunning_email SET status = 'sent', sent_at = $2, next_attempt_at = NULL, last_error = NULL,
			version = version + 1 WHERE id = $1`, c.id, clock.Now(m.Now)); err != nil {
			return fmt.Errorf("collections: mark dunning e-mail %s sent: %w", c.id, err)
		}
		return audit.Record(ctx, "collections.dunning_email.send", "collections.dunning_email", c.id, c.details(map[string]any{
			"connector_name": c.server.Connector, "attempts": c.attempt}))
	})
	return err == nil, err
}

// mailCode is the code an attempt's failure is recorded with, and whether
// it is final: the server's 5xx reply is, which another attempt would
// meet again. A refused sign-in or sender is told apart from a refused
// recipient: the connector is put right, not the customer's address.
func mailCode(err error) (string, bool) {
	var refused *smtpclient.Error
	switch {
	case errors.As(err, &refused) && refused.Permanent && (refused.Step == smtpclient.StepSignIn || refused.Step == smtpclient.StepMailFrom):
		return mailSignInRefused, true
	case errors.As(err, &refused) && refused.Permanent:
		return mailRefused, true
	case errors.As(err, &refused):
		return mailDeferred, false
	case errors.Is(err, smtpclient.ErrInsecure):
		return mailInsecure, false
	}
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Code, false
	}
	return mailUnreachable, false
}

// logged is what the log keeps of a failed attempt: a server's refusal by
// its step and reply code alone, since its text often repeats the
// customer's address, which erasure cannot reach in a log; any other
// failure (the connection, TLS, the connector) names no customer.
func logged(cause error) []any {
	var refused *smtpclient.Error
	if errors.As(cause, &refused) {
		return []any{"step", refused.Step, "reply", refused.Code}
	}
	return []any{"error", cause}
}

// retry queues the e-mail for its next attempt after a failed one, or
// fails it: on the server's refusal and after the last attempt. A server
// that cannot be used now (none active, its password not resolving) is a
// failed attempt like an outage: its administrator may put it right
// within the attempts' hours.
func (m *Mailer) retry(ctx context.Context, tx pgx.Tx, c *mailClaim, cause error, now time.Time) error {
	code, final := mailCode(cause)
	if m.Log != nil {
		m.Log.WarnContext(ctx, "dunning e-mail attempt failed", append([]any{"dunning_email", c.id, "attempt", c.attempt, "code", code}, logged(cause)...)...)
	}
	if final || c.attempt >= maxMailAttempts {
		return failMail(ctx, tx, c, code)
	}
	next := now.Add(mailBackoff[c.attempt-1])
	if _, err := tx.Exec(ctx, `UPDATE collections.dunning_email SET attempts = $2, next_attempt_at = $3, last_error = $4, version = version + 1
		WHERE id = $1`, c.id, c.attempt, next, code); err != nil {
		return fmt.Errorf("collections: queue dunning e-mail %s for its next attempt: %w", c.id, err)
	}
	return audit.Record(ctx, "collections.dunning_email.retry", "collections.dunning_email", c.id, c.details(map[string]any{"attempts": c.attempt,
		"next_attempt_at": next, "code": code}))
}

// failMail ends the e-mail: failed, with the code.
func failMail(ctx context.Context, tx pgx.Tx, c *mailClaim, code string) error {
	if _, err := tx.Exec(ctx, `UPDATE collections.dunning_email SET status = 'failed', attempts = $2, next_attempt_at = NULL, last_error = $3,
		version = version + 1 WHERE id = $1`, c.id, c.attempt, code); err != nil {
		return fmt.Errorf("collections: fail dunning e-mail %s: %w", c.id, err)
	}
	return audit.Record(ctx, "collections.dunning_email.fail", "collections.dunning_email", c.id, c.details(map[string]any{"attempts": c.attempt,
		"code": code}))
}

// withdraw ends the e-mail of a cancelled run before it went.
func withdraw(ctx context.Context, tx pgx.Tx, c *mailClaim) error {
	if _, err := tx.Exec(ctx, `UPDATE collections.dunning_email SET status = 'withdrawn', next_attempt_at = NULL, version = version + 1 WHERE id = $1`,
		c.id); err != nil {
		return fmt.Errorf("collections: withdraw dunning e-mail %s: %w", c.id, err)
	}
	return audit.Record(ctx, "collections.dunning_email.withdraw", "collections.dunning_email", c.id, c.details(map[string]any{"attempts": c.attempt}))
}

// details are an audit record's details of the claimed e-mail: its run,
// notice and customer, never its address or text.
func (c *mailClaim) details(more map[string]any) map[string]any {
	more["dunning_run_id"], more["dunning_notice_id"], more["customer_number"] = c.run, c.notice, c.customerNumber
	return more
}
