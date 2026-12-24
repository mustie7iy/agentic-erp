package sales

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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A credit block lifted by a payment (V064; ADR-0066, As built V064).
// An incoming payment applied to a customer's open items lowers its
// exposure; the customer's orders blocked for credit in the company are
// then checked again, the longest blocked first, as a change checks a
// blocked order (blockedCheck, V063), and each that now fits within the
// limit has its block lifted, until one does not: a younger order never
// takes the room an older one waits for. Receivables publishes
// IncomingPaymentApplied through its outbox (ADR-0007); the relay puts it
// on the bus, and this consumer reads it there, at least once, without
// sales importing receivables. Two things make a second reading change
// nothing: the event's id is recorded in sales.inbox in the transaction
// that lifts the blocks, and only an order still blocked is checked.

// BlockReleaseConsumer is the durable JetStream consumer the blocks are
// lifted with; replicas share it, so each event reaches one of them.
const BlockReleaseConsumer = "sales-credit-releases"

// paymentApplied is the event type the consumer acts on.
const paymentApplied = "com.example.erp.receivables.incoming_payment_applied.v1"

// PaymentContexts are the public names of the contexts whose streams the
// consumer reads.
func PaymentContexts() []string { return []string{"receivables"} }

// ReleaseActor is the principal of the checks the consumer makes, in
// every tenant: the system's, since the person who applied the payment
// did not ask for them and need not hold the permission to release a
// block.
var ReleaseActor = uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:agentic-erp:sales-credit-release"))

// CreditReleases turns receivables' IncomingPaymentApplied events into
// lifted credit blocks.
type CreditReleases struct {
	Endpoints *Endpoints
	Pool      *database.Pool
	AppRole   string // the tenant-scoped role: the blocks are lifted under the event's tenant
	Log       *slog.Logger
	Begin     database.BeginFunc // nil means Pool.Begin; tests inject failures
	Now       func() time.Time   // stamps the audit records; nil: the wall clock
}

// payment is an IncomingPaymentApplied event as the consumer reads it:
// its tenant and id, the payment by id and number, its company and each
// customer whose items it paid, the payer first, once.
type payment struct {
	tenant, id, payment, legalEntity uuid.UUID
	number                           string
	customers                        []uuid.UUID
}

// Handle lifts the credit blocks an IncomingPaymentApplied event's
// payment makes room for. Another event is skipped. A malformed event, or
// one whose subject names another tenant than its tenantid, is refused
// and logged: reading it again cannot change the answer, so it is
// acknowledged (nil). A customer whose blocked order cannot be checked (a
// refusal of its valuation, such as a tax code or a rate gone) is logged
// and its orders from that one on are left blocked for a person, the
// other customers' checked all the same. An error is a database failure:
// nothing is kept, and the event is read again.
func (c *CreditReleases) Handle(ctx context.Context, m outbox.Message) error {
	if m.Header["ce-type"] != paymentApplied {
		return nil
	}
	ev, err := parsePayment(m)
	if err != nil {
		c.Log.WarnContext(ctx, "sales credit releases refused an event", "subject", m.Subject, "ce_id", m.Header["ce-id"], "error", err)
		return nil
	}
	job := uow.Job{Begin: c.begin, Scope: database.Scope{Role: c.AppRole, TenantID: ev.tenant}, Now: c.Now,
		Name: "sales: credit blocks after incoming payment " + ev.payment.String()}
	releaser := reqctx.Principal{ID: ReleaseActor, Kind: reqctx.KindSystem, TenantID: ev.tenant}
	var tx pgx.Tx // the job's transaction, which the unit of work's context also holds
	err = job.As(ctx, func(ctx context.Context, begun pgx.Tx) (reqctx.Principal, bool, error) {
		tx = begun
		first, err := claimPayment(ctx, tx, ev)
		return releaser, first, err
	}, func(ctx context.Context) error { return c.release(ctx, tx, releaser, ev) })
	if err != nil {
		return fmt.Errorf("sales: credit blocks after incoming payment %s (event %s): %w", ev.payment, ev.id, err)
	}
	return nil
}

func (c *CreditReleases) begin(ctx context.Context, s database.Scope) (pgx.Tx, error) {
	return database.BeginOr(ctx, c.Pool, c.Begin, s)
}

// release checks again the blocked orders of each customer the payment
// paid, in its company (releaseWithin), logging a customer whose checks a
// refusal stopped. The customers are taken by id, an order that means
// nothing for the rule, so two payments of the same customers lock them
// in the same order and never wait for each other in a circle. A company
// no longer there leaves nothing to check.
func (c *CreditReleases) release(ctx context.Context, tx pgx.Tx, p reqctx.Principal, ev payment) error {
	le, ok, err := c.Endpoints.LegalEntities.Entity(ctx, ev.legalEntity)
	if err != nil {
		return fmt.Errorf("sales: company of incoming payment %s: %w", ev.payment, err)
	}
	if !ok {
		return nil
	}
	customers := slices.Clone(ev.customers)
	slices.SortFunc(customers, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, customer := range customers {
		refusal, err := c.Endpoints.releaseWithin(ctx, tx, p, le, customer, ev)
		if err != nil {
			return err
		}
		if refusal != nil {
			c.Log.WarnContext(ctx, "credit blocks left after a payment", "incoming_payment_id", ev.payment, "customer_id", customer,
				"code", refusal.Code, "detail", refusal.Detail)
		}
	}
	return nil
}

// parsePayment reads an IncomingPaymentApplied bus event: its tenant (the
// subject's, which must be its tenantid), its id, the payment by id and
// number, its company and the customers whose items it paid, the payer
// first (T75h), each once.
func parsePayment(m outbox.Message) (payment, error) {
	var ev payment
	var err error
	if ev.tenant, err = m.Tenant("receivables"); err != nil {
		return ev, err
	}
	if ev.id, err = uuid.Parse(m.Header["ce-id"]); err != nil {
		return ev, fmt.Errorf("id: %w", err)
	}
	var data struct {
		Payment     uuid.UUID `json:"incoming_payment_id"`
		Number      string    `json:"document_number"`
		LegalEntity uuid.UUID `json:"legal_entity_id"`
		Customer    uuid.UUID `json:"customer_id"`
		Customers   []struct {
			ID uuid.UUID `json:"customer_id"`
		} `json:"customers"`
	}
	if err := json.Unmarshal(m.Data, &data); err != nil {
		return ev, fmt.Errorf("data: %w", err)
	}
	ev.payment, ev.number, ev.legalEntity, ev.customers = data.Payment, data.Number, data.LegalEntity, []uuid.UUID{data.Customer}
	for _, c := range data.Customers {
		if !slices.Contains(ev.customers, c.ID) {
			ev.customers = append(ev.customers, c.ID)
		}
	}
	return ev, nil
}

// claimPayment records the event in the context's inbox (ADR-0007) and
// says whether this is its first reading; the record commits with what
// the reading does, so an event is acted on once.
func claimPayment(ctx context.Context, tx pgx.Tx, ev payment) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO sales.inbox (tenant_id, consumer, event_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		ev.tenant, BlockReleaseConsumer, ev.id)
	if err != nil {
		return false, fmt.Errorf("record event %s in the inbox: %w", ev.id, err)
	}
	return tag.RowsAffected() == 1, nil
}

// releaseWithin checks the orders blocked for credit in the company that
// the customer pays for (its own, unless they name another payer, and
// those naming it as their payer; V251 billing) again, the longest blocked first (the worklist's order, by id
// at the same instant), each as a change checks a blocked order
// (blockedCheck): one within the limit has its block lifted and counts in
// the exposure the next is checked against; the first one over it stops
// the run, which leaves it and every younger one as they are, written
// nothing. The orders are locked first, all in that order, and the
// customer's limit only then, by the first check: the order a change or a
// delivery takes them in, so the two never wait for each other in a
// circle. A refusal of a check (4xx) stops the run too and is returned,
// the orders lifted before it staying lifted; an error is the database's.
func (e *Endpoints) releaseWithin(ctx context.Context, tx pgx.Tx, p reqctx.Principal, le tenancy.Entity, customer uuid.UUID,
	ev payment) (*problem.Problem, error) {
	rows, _ := tx.Query(ctx, `SELECT id FROM sales.sales_order WHERE legal_entity_id = $1 AND coalesce(payer_id, customer_id) = $2
		AND status = 'confirmed' AND credit_block = 'blocked' ORDER BY credit_blocked_at, id FOR UPDATE`, le.ID, customer)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("sales: orders of customer %s blocked for credit: %w", customer, err)
	}
	for _, id := range ids {
		o, err := loadOrder(ctx, tx, id, false) // locked above
		if err != nil {
			return nil, err
		}
		c, err := e.blockedCheck(ctx, tx, o, o.Items, le, onPayment)
		if why := refused(err); why != nil {
			return why, nil
		}
		if err != nil || c.block == Blocked {
			return nil, err
		}
		names, err := e.Partners.Names(ctx, []uuid.UUID{o.CustomerID}) // the order's customer, whom its event names: the payer may be another
		if err != nil {
			return nil, fmt.Errorf("sales: customer %s of blocked order %s: %w", o.CustomerID, o.DocumentNumber, err)
		}
		if err := lift(ctx, tx, p, o, le, names[o.CustomerID].Number, &c, ev); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// refused is the refusal err is, nil for none: a problem the check gave
// (4xx, not to be retried), never one a database error stands for, which
// leaves the transaction failed and is the run's error.
func refused(err error) *problem.Problem {
	var why *problem.Problem
	var pg *pgconn.PgError
	if !errors.As(err, &why) || why.Status >= http.StatusInternalServerError || why.RetryAfter > 0 || errors.As(err, &pg) {
		return nil
	}
	return why
}

// lift lifts the block of the order, locked and checked within the limit
// (c), as a change that brings a blocked order within it does (V063):
// `none`, its record cleared by the database's rule, audited as
// sales.sales_order.check_credit naming the payment and published as
// SalesOrderChanged.
func lift(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, le tenancy.Entity, customerNumber string, c *checked, ev payment) error {
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET credit_block = $2, version = version + 1, updated_by = $3 WHERE id = $1 AND credit_block = $4`,
		o.ID, NoBlock, p.ID, Blocked); err != nil {
		return fmt.Errorf("sales: lift the credit block of sales order %s: %w", o.ID, err)
	}
	after, err := loadOrder(ctx, tx, o.ID, false)
	if err != nil {
		return err
	}
	return recordOrder(ctx, "sales.sales_order.check_credit", after, le, customerNumber, &o.Status, c,
		map[string]any{"credit_block_before": Blocked, "incoming_payment_id": ev.payment, "incoming_payment_number": ev.number})
}
