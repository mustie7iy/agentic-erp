package sales_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

const paymentApplied = "com.example.erp.receivables.incoming_payment_applied.v1"

// releases is the credit release consumer as the server wires it, logging
// to log.
func releases(t *testing.T, log *pgtest.SyncBuffer) *sales.CreditReleases {
	t.Helper()
	return &sales.CreditReleases{Endpoints: endpoints(t, time.Now()), Pool: pgtest.Pool(t), AppRole: "erp_app",
		Log: slog.New(slog.NewTextHandler(log, nil))}
}

// paid is an IncomingPaymentApplied bus event of company 2000 as the relay
// publishes receivables' outbox row: a new event id, the payment numbered
// number, the payer first and every customer it paid in customers.
func (e env) paid(t *testing.T, number string, payer uuid.UUID, others ...uuid.UUID) outbox.Message {
	t.Helper()
	customers := []map[string]any{{"customer_id": payer, "customer_number": "-", "amount": map[string]string{"amount": "1.00", "currency": "EUR"}}}
	for _, o := range others {
		customers = append(customers, map[string]any{"customer_id": o, "customer_number": "-", "amount": map[string]string{"amount": "1.00", "currency": "EUR"}})
	}
	data, err := json.Marshal(map[string]any{"incoming_payment_id": uuid.New(), "document_number": number, "legal_entity_id": e.DE,
		"legal_entity_code": "2000", "customer_id": payer, "customer_number": "-", "customers": customers})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	return outbox.Message{ID: id, Subject: "erp.test.receivables." + e.Tenant.ID.String() + ".incoming_payment_applied", Data: data,
		Header: map[string]string{"ce-specversion": "1.0", "ce-id": id.String(), "ce-source": "/erp/test/receivables", "ce-type": paymentApplied,
			"ce-time": "2026-11-20T08:00:00Z", "ce-datacontenttype": "application/json", "ce-tenantid": e.Tenant.ID.String(),
			"ce-actorid": e.Tenant.Human.ID.String(), "Content-Type": "application/json"}}
}

// republished is the event published again under another id.
func republished(m outbox.Message) outbox.Message {
	id := uuid.Must(uuid.NewV7())
	h := map[string]string{}
	for k, v := range m.Header {
		h[k] = v
	}
	h["ce-id"] = id.String()
	return outbox.Message{ID: id, Subject: m.Subject, Data: m.Data, Header: h}
}

// handled reads the event with the consumer, which must acknowledge it.
func handled(t *testing.T, c *sales.CreditReleases, m outbox.Message) {
	t.Helper()
	if err := c.Handle(context.Background(), m); err != nil {
		t.Fatalf("the event: got %v, want nil (acknowledged)", err)
	}
}

// blocks words the orders' credit blocks and versions, "block/version"
// each, in the order given.
func (e env) blocks(t *testing.T, orders ...string) string {
	t.Helper()
	out := make([]string, len(orders))
	for i, id := range orders {
		var block string
		var version int
		pgtest.Scan(t, `SELECT credit_block, version FROM sales.sales_order WHERE id = $1`, []any{id}, &block, &version)
		out[i] = fmt.Sprintf("%s/%d", block, version)
	}
	return strings.Join(out, " ")
}

// releasesRead counts the events the consumer recorded as read.
func (e env) releasesRead(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM sales.inbox WHERE tenant_id = $1 AND consumer = $2`, []any{e.Tenant.ID, sales.BlockReleaseConsumer}, &n)
	return n
}

// lifts counts the audit records of checks after a payment, by the
// system's principal, of the order.
func (e env) lifts(t *testing.T, order string) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action = 'sales.sales_order.check_credit'
		AND actor_id = $3 AND actor_kind = 'system' AND detail -> 'credit_check' ->> 'occasion' = 'payment'`,
		[]any{e.Tenant.ID, order, sales.ReleaseActor}, &n)
	return n
}

// TestCreditReleasedByPayment (V064 acceptance; ADR-0066, As built V064):
// an incoming payment's event checks the customer's blocked orders again,
// the longest blocked first: the oldest, now within the limit, is lifted,
// audited by the system naming the payment and published as
// SalesOrderChanged; the next, over the limit, stops the run, so a younger
// one that would fit stays blocked behind it. The event read twice, or
// published again, changes nothing more; a later payment lifts the rest.
func TestCreditReleasedByPayment(t *testing.T) {
	e := setup(t)
	buyer := e.buyer(t, "BP70000090", "100.00")
	first := e.placed(t, buyer, e.item(line{price: "95.00"}))["id"].(string)
	oldest := e.confirmedAt(t, noonIn(-3), buyer, e.item(line{price: "30.00"}))
	large := e.confirmedAt(t, noonIn(-2), buyer, e.item(line{price: "80.00"}))
	young := e.confirmedAt(t, noonIn(-1), buyer, e.item(line{price: "10.00"}))
	if got := e.blocks(t, first, oldest, large, young); got != "none/2 blocked/2 blocked/2 blocked/2" {
		t.Fatalf("the orders before the payment: got %s, want the first within the limit and the three others blocked", got)
	}
	e.Must(200, "POST", cancelling(first), `{"reason": "Paid for and collected elsewhere"}`, `"2"`)
	changed := len(e.events(t, "sales_order_changed", "sales_order_id", oldest))
	var log pgtest.SyncBuffer
	c := releases(t, &log)
	m := e.paid(t, "IP-1", buyer)
	for range 2 {
		handled(t, c, m)
	}
	if got := e.blocks(t, oldest, large, young); got != "none/3 blocked/2 blocked/2" {
		t.Errorf("after the payment: got %s, want the oldest lifted (30.00 within 100.00), 80.00 over the room left and the youngest behind it", got)
	}
	if n := e.lifts(t, oldest); n != 1 {
		t.Errorf("audit records of the lift: got %d, want 1", n)
	}
	var detail map[string]any
	pgtest.Scan(t, `SELECT detail FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action = 'sales.sales_order.check_credit'`,
		[]any{e.Tenant.ID, oldest}, &detail)
	fields(t, detail, map[string]any{"credit_block": "none", "credit_block_before": "blocked", "incoming_payment_number": "IP-1"})
	check, _ := detail["credit_check"].(map[string]any)
	fields(t, check, map[string]any{"occasion": "payment", "block_kept": false, "has_limit": true})
	if a, _ := check["amount"].(map[string]any); a["amount"] != "30.00" {
		t.Errorf("the amount checked: got %v, want 30.00, what is open of the order", a["amount"])
	}
	if ev := e.events(t, "sales_order_changed", "sales_order_id", oldest); len(ev) != changed+1 || ev[len(ev)-1]["credit_block"] != "none" {
		t.Errorf("SalesOrderChanged of the oldest: got %v, want one more, the lift's, credit_block none", ev)
	}
	for _, id := range []string{large, young} {
		if n := e.lifts(t, id); n != 0 {
			t.Errorf("audit records of order %s, left blocked: got %d, want none", id, n)
		}
		if ev := e.events(t, "sales_order_credit_blocked", "sales_order_id", id); len(ev) != 1 {
			t.Errorf("SalesOrderCreditBlocked of order %s: got %d, want 1, its confirmation's", id, len(ev))
		}
	}
	if n := e.releasesRead(t); n != 1 {
		t.Errorf("events recorded in the inbox: got %d, want 1", n)
	}
	t.Run("the event published again", func(t *testing.T) {
		handled(t, c, republished(m))
		if got := e.blocks(t, oldest, large, young); got != "none/3 blocked/2 blocked/2" {
			t.Errorf("got %s, want nothing changed", got)
		}
		if n := e.lifts(t, oldest); n != 1 {
			t.Errorf("audit records of the lift: got %d, want 1", n)
		}
	})
	t.Run("a later payment", func(t *testing.T) {
		e.Must(200, "POST", cancelling(oldest), `{"reason": "Paid for and collected elsewhere"}`, `"3"`)
		handled(t, c, e.paid(t, "IP-2", buyer))
		if got := e.blocks(t, large, young); got != "none/3 none/3" {
			t.Errorf("got %s, want both lifted: 80.00 and then 10.00 within 100.00", got)
		}
		if log.String() != "" {
			t.Errorf("logged %q, want nothing", log.String())
		}
	})
}

// TestCreditReleaseSkipsAndRefuses: another event is skipped; a malformed
// event, or one whose subject names another tenant, is refused and
// logged; a payment of a company that is not there, or of a customer
// without a blocked order, is recorded as read and changes nothing; a
// customer whose blocked order cannot be valued is logged and left, the
// payment's other customer checked all the same. All are acknowledged.
func TestCreditReleaseSkipsAndRefuses(t *testing.T) {
	e := setup(t)
	buyer := e.buyer(t, "BP70000091", "100.00")
	other := e.buyer(t, "BP70000092", "100.00")
	taxed := e.blockedOrderOf(t, buyer, e.item(line{price: "120.00", code: "A1"}))
	within := e.placed(t, other, e.item(line{price: "95.00"}))["id"].(string)
	plain := e.blockedOrderOf(t, other, e.item(line{price: "30.00"}))
	stranger := uuid.New()
	for _, tc := range []struct {
		name   string
		change func(*outbox.Message)
		logged string // what the log says; empty: nothing
		read   int    // events recorded in the inbox
	}{
		{"another event", func(m *outbox.Message) { m.Header["ce-type"] = "com.example.erp.receivables.incoming_payment_reset.v1" }, "", 0},
		{"subject of another form", func(m *outbox.Message) { m.Subject = "erp.test." + e.Tenant.ID.String() }, "refused", 0},
		{"another context's stream", func(m *outbox.Message) { m.Subject = strings.Replace(m.Subject, ".receivables.", ".sales.", 1) }, "refused", 0},
		{"another tenant", func(m *outbox.Message) {
			m.Subject = strings.Replace(m.Subject, e.Tenant.ID.String(), stranger.String(), 1)
		}, "refused", 0},
		{"id not a uuid", func(m *outbox.Message) { m.Header["ce-id"] = "e-1" }, "refused", 0},
		{"data not json", func(m *outbox.Message) { m.Data = []byte("{") }, "refused", 0},
		{"a company that is not there", func(m *outbox.Message) {
			m.Data = []byte(`{"incoming_payment_id": "` + uuid.NewString() + `", "legal_entity_id": "` + uuid.NewString() + `", "customer_id": "` + other.String() + `"}`)
		}, "", 1},
		{"a customer without a blocked order", func(m *outbox.Message) {
			m.Data = []byte(`{"incoming_payment_id": "` + uuid.NewString() + `", "legal_entity_id": "` + e.DE.String() + `", "customer_id": "` + e.customer.String() + `"}`)
		}, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log pgtest.SyncBuffer
			before := e.releasesRead(t)
			m := e.paid(t, "IP-9", other)
			tc.change(&m)
			handled(t, releases(t, &log), m)
			if got := e.blocks(t, taxed, plain); got != "blocked/2 blocked/2" {
				t.Errorf("the blocked orders: got %s, want both blocked still", got)
			}
			if tc.logged == "" && log.String() != "" {
				t.Errorf("logged %q, want nothing", log.String())
			}
			if !strings.Contains(log.String(), tc.logged) {
				t.Errorf("logged %q, want it to say %q", log.String(), tc.logged)
			}
			if n := e.releasesRead(t) - before; n != tc.read {
				t.Errorf("events recorded in the inbox: got %d, want %d", n, tc.read)
			}
		})
	}
	t.Run("an order whose value cannot be calculated", func(t *testing.T) {
		// A third customer's older order fits and is lifted; its younger one, taxed with A1, cannot be valued.
		mixed := e.buyer(t, "BP70000094", "100.00")
		room := e.placed(t, mixed, e.item(line{price: "95.00"}))["id"].(string)
		older := e.confirmedAt(t, noonIn(-2), mixed, e.item(line{price: "30.00"}))
		younger := e.confirmedAt(t, noonIn(-1), mixed, e.item(line{price: "10.00", code: "A1"}))
		var log pgtest.SyncBuffer
		c := releases(t, &log)
		c.Endpoints.Accounts = codes{Accounts: c.Endpoints.Accounts} // tax code A1 is no longer one
		e.Must(200, "POST", cancelling(within), `{"reason": "Paid for and collected elsewhere"}`, `"2"`)
		e.Must(200, "POST", cancelling(room), `{"reason": "Paid for and collected elsewhere"}`, `"2"`)
		handled(t, c, e.paid(t, "IP-10", buyer, other, mixed))
		if got := e.blocks(t, taxed, plain); got != "blocked/2 none/3" {
			t.Errorf("got %s, want the taxed order left blocked and the other customer's lifted", got)
		}
		if got := e.blocks(t, older, younger); got != "none/3 blocked/2" {
			t.Errorf("the third customer's orders: got %s, want the older lifted before the refusal and the younger left", got)
		}
		if !strings.Contains(log.String(), "credit blocks left after a payment") || !strings.Contains(log.String(), "sales.unknown_tax_code") {
			t.Errorf("logged %q, want the order left with the refusal's code", log.String())
		}
	})
}

// blockedOrderOf confirms an order of the item for the customer, over its
// limit, and returns it blocked.
func (e env) blockedOrderOf(t *testing.T, customer uuid.UUID, item string) string {
	t.Helper()
	id := e.placed(t, customer, item)["id"].(string)
	if got := e.blocks(t, id); got != "blocked/2" {
		t.Fatalf("the order: got %s, want blocked/2", got)
	}
	return id
}

// TestCreditReleaseDatabaseFailures: the begin, every statement and the
// commit failing is an error and leaves nothing, so the event is read
// again; read again without a failure, it lifts the block.
func TestCreditReleaseDatabaseFailures(t *testing.T) {
	e := setup(t)
	buyer := e.buyer(t, "BP70000093", "100.00")
	first := e.placed(t, buyer, e.item(line{price: "95.00"}))["id"].(string)
	order := e.confirmedAt(t, noonIn(-1), buyer, e.item(line{price: "30.00"}))
	e.Must(200, "POST", cancelling(first), `{"reason": "Paid for and collected elsewhere"}`, `"2"`)
	m := e.paid(t, "IP-1", buyer)
	pool := pgtest.Pool(t)
	failing := func(fail func(pgx.Tx) (pgx.Tx, error)) *sales.CreditReleases {
		return &sales.CreditReleases{Endpoints: endpoints(t, time.Now()), Pool: pool, AppRole: "erp_app", Log: slog.New(slog.DiscardHandler),
			Begin: func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
				tx, err := pool.Begin(ctx, s)
				if err != nil {
					return nil, err
				}
				used, ferr := fail(tx)
				if ferr != nil {
					_ = tx.Rollback(ctx) // the injected begin failure ends the real transaction too
				}
				return used, ferr
			}}
	}
	nothing := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, pgtest.ErrInjected) {
			t.Fatalf("got %v, want the injected failure", err)
		}
		if got := e.blocks(t, order); got != "blocked/2" {
			t.Errorf("the order: got %s, want blocked/2", got)
		}
		if n := e.releasesRead(t); n != 0 {
			t.Errorf("events recorded in the inbox: got %d, want none", n)
		}
	}
	t.Run("begin", func(t *testing.T) {
		nothing(t, failing(func(pgx.Tx) (pgx.Tx, error) { return nil, pgtest.ErrInjected }).Handle(context.Background(), m))
	})
	t.Run("commit", func(t *testing.T) {
		nothing(t, failing(func(tx pgx.Tx) (pgx.Tx, error) { return &pgtest.FailingTx{Tx: tx, FailCommit: true}, nil }).Handle(context.Background(), m))
	})
	t.Run("each statement", func(t *testing.T) {
		statements := 0
		for n := 1; n < 200; n++ {
			err := failing(func(tx pgx.Tx) (pgx.Tx, error) { return &pgtest.FailingTx{Tx: tx, FailAt: n}, nil }).Handle(context.Background(), m)
			if err == nil {
				break // statement n was never reached: the reading ran through, and the checks below start from there
			}
			statements = n
			nothing(t, err)
		}
		// The actor, the inbox, the company, the blocked orders, the order and its items, the valuation, the limit,
		// the exposure, the customer's name, the lift, the order again, the audit record and its events.
		if statements < 12 {
			t.Errorf("statements failed in turn: got %d, want at least 12", statements)
		}
		if got := e.blocks(t, order); got != "none/3" {
			t.Errorf("the order once read through: got %s, want none/3", got)
		}
	})
}

// TestPaymentContexts: the consumer reads the receivables context's
// stream.
func TestPaymentContexts(t *testing.T) {
	if got := sales.PaymentContexts(); len(got) != 1 || got[0] != "receivables" {
		t.Errorf("contexts: got %v, want receivables alone", got)
	}
}
