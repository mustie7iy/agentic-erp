package audit_test

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func actor(ten pgtest.Tenant) reqctx.Principal {
	return reqctx.Principal{ID: ten.Human.ID, Kind: ten.Human.Kind, TenantID: ten.ID}
}

func asApp(t *testing.T, pool *database.Pool, tenant uuid.UUID, fn func(context.Context, pgx.Tx) error) error {
	t.Helper()
	return pool.InTx(context.Background(), database.Scope{Role: "erp_app", TenantID: tenant}, fn)
}

func verify(t *testing.T, pool *database.Pool, tenant uuid.UUID) audit.Result {
	t.Helper()
	var res audit.Result
	if err := asApp(t, pool, tenant, func(ctx context.Context, tx pgx.Tx) (err error) {
		res, err = audit.Verify(ctx, tx, tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestBufferedEntriesExtendTheChain(t *testing.T) {
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	res := verify(t, pool, ten.ID)
	if res.Checked != 0 {
		t.Errorf("empty chain: Checked = %d, want 0", res.Checked)
	}
	if res.BrokenAt != 0 {
		t.Errorf("empty chain: BrokenAt = %d, want 0", res.BrokenAt)
	}
	obj := uuid.New()
	for i := 0; i < 3; i++ {
		err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
			ctx, buf := audit.WithBuffer(ctx)
			if err := audit.Add(ctx, audit.Entry{Action: "platform.operation.cancel", ObjectType: "platform.operation", ObjectID: obj, Outcome: "succeeded",
				Detail: map[string]any{"from": "running", "n": 1.5, "big": 1e21, "nested": map[string]any{"b": 2, "a": []any{true, nil}}}}); err != nil {
				t.Fatal(err)
			}
			if err := audit.Add(ctx, audit.Entry{Action: "platform.request.summary", ObjectType: "platform.request", Outcome: "succeeded"}); err != nil {
				t.Fatal(err)
			}
			if buf.Len() != 2 {
				t.Fatal("buffer")
			}
			if err := buf.Flush(ctx, tx, actor(ten), "trace-1", time.Now()); err != nil {
				return err
			}
			if buf.Len() != 0 {
				t.Fatal("buffer not emptied")
			}
			return buf.Flush(ctx, tx, actor(ten), "", time.Now()) // nothing left: no-op
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	res = verify(t, pool, ten.ID)
	if res.Checked != 6 {
		t.Errorf("chain: Checked = %d, want 6", res.Checked)
	}
	if res.BrokenAt != 0 {
		t.Errorf("chain: BrokenAt = %d, want 0", res.BrokenAt)
	}
}

func TestTamperingIsDetected(t *testing.T) {
	pool := pgtest.Pool(t)
	write := func(ten pgtest.Tenant, n int) {
		for i := 0; i < n; i++ {
			if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
				return audit.Write(ctx, tx, actor(ten), "", time.Now(), audit.Entry{Action: "x.y", ObjectType: "x", Outcome: "succeeded", Detail: map[string]any{"i": i}})
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Triggers forbid changes; a superuser disabling them is what the chain guards against.
	tamper := func(sql string, args ...any) {
		c := pgtest.Admin(t)
		ctx := context.Background()
		if _, err := c.Exec(ctx, "SET session_replication_role = replica"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	edited := pgtest.NewTenant(t)
	write(edited, 4)
	tamper(`UPDATE audit.audit_event SET detail = '{"i": 99}' WHERE tenant_id = $1 AND seq = 2`, edited.ID)
	if res := verify(t, pool, edited.ID); res.BrokenAt != 2 {
		t.Fatalf("edited event: %+v", res)
	}

	ranged := func(tenant uuid.UUID, from, to int64) audit.Result {
		t.Helper()
		var res audit.Result
		if err := asApp(t, pool, tenant, func(ctx context.Context, tx pgx.Tx) (err error) {
			res, err = audit.VerifyRange(ctx, tx, tenant, from, to)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return res
	}
	// A range starts from its first event's stored predecessor.
	res := ranged(edited.ID, 3, 0)
	if res.BrokenAt != 0 {
		t.Errorf("range after the edit: BrokenAt = %d, want 0", res.BrokenAt)
	}
	if res.Checked != 2 {
		t.Errorf("range after the edit: Checked = %d, want 2", res.Checked)
	}
	if res.LastSeq != 4 {
		t.Errorf("range after the edit: LastSeq = %d, want 4", res.LastSeq)
	}
	if res := ranged(edited.ID, 1, 2); res.BrokenAt != 2 {
		t.Fatalf("range with the edit: %+v", res)
	}

	truncated := pgtest.NewTenant(t)
	write(truncated, 3)
	tamper(`DELETE FROM audit.audit_event WHERE tenant_id = $1 AND seq = 3`, truncated.ID)
	res = verify(t, pool, truncated.ID)
	if res.BrokenAt != 3 {
		t.Errorf("deleted last event: BrokenAt = %d, want 3", res.BrokenAt)
	}
	if res.Checked != 2 {
		t.Errorf("deleted last event: Checked = %d, want 2", res.Checked)
	}
	res = ranged(truncated.ID, 1, 2)
	if res.BrokenAt != 0 {
		t.Errorf("range before the deletion: BrokenAt = %d, want 0", res.BrokenAt)
	}
	if res.LastSeq != 2 {
		t.Errorf("range before the deletion: LastSeq = %d, want 2", res.LastSeq)
	}
	if res := ranged(truncated.ID, 2, 3); res.BrokenAt != 3 {
		t.Fatalf("range over the deletion: %+v", res)
	}

	gap := pgtest.NewTenant(t)
	write(gap, 3)
	tamper(`DELETE FROM audit.audit_event WHERE tenant_id = $1 AND seq = 2`, gap.ID)
	if res := verify(t, pool, gap.ID); res.BrokenAt != 3 {
		t.Fatalf("deleted middle event: %+v", res)
	}

	wiped := pgtest.NewTenant(t)
	write(wiped, 2)
	tamper(`DELETE FROM audit.audit_event WHERE tenant_id = $1`, wiped.ID)
	if res := verify(t, pool, wiped.ID); res.BrokenAt != 1 {
		t.Fatalf("deleted all events: %+v", res)
	}

	rehashed := pgtest.NewTenant(t)
	write(rehashed, 2)
	tamper(`UPDATE audit.chain_head SET hash = decode(repeat('ab', 32), 'hex') WHERE tenant_id = $1`, rehashed.ID)
	if res := verify(t, pool, rehashed.ID); res.BrokenAt != 3 {
		t.Fatalf("forged head: %+v", res)
	}
}

func TestConcurrentWritersKeepOneChain(t *testing.T) {
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
				return audit.Write(ctx, tx, actor(ten), "", time.Now(), audit.Entry{Action: "x.y", ObjectType: "x", Outcome: "succeeded"})
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	res := verify(t, pool, ten.ID)
	if res.Checked != 8 {
		t.Errorf("Checked = %d, want 8", res.Checked)
	}
	if res.BrokenAt != 0 {
		t.Errorf("BrokenAt = %d, want 0", res.BrokenAt)
	}
}

func TestErrors(t *testing.T) {
	if err := audit.Add(context.Background(), audit.Entry{}); !errors.Is(err, audit.ErrNoBuffer) {
		t.Fatal(err)
	}
	pool := pgtest.Pool(t)
	ten, other := pgtest.NewTenant(t), pgtest.NewTenant(t)
	entry := audit.Entry{Action: "x.y", ObjectType: "x", Outcome: "succeeded"}
	// Writing into another tenant's chain is refused by row-level security.
	if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		return audit.Write(ctx, tx, actor(other), "", time.Now(), entry)
	}); err == nil {
		t.Fatal("cross-tenant write accepted")
	}
	// Personal data in a detail is refused at write time (ADR-0026).
	for name, detail := range map[string]map[string]any{
		"key":           {"iban": "x"},
		"nested key":    {"bank": map[string]any{"Holder_Name": "A"}},
		"iban value":    {"account": "DE89 3704 0044 0532 0130 00"},
		"email value":   {"contact": "a.person@example.com"},
		"in a list":     {"items": []any{map[string]any{"ok": 1}, map[string]any{"email": "x"}}},
		"value in list": {"refs": []any{"GB29NWBK60161331926819"}},
	} {
		t.Run(name, func(t *testing.T) {
			if field, found := audit.Personal(detail); !found || field == "" {
				t.Errorf("Personal(%v) = %q, %v; want a field, true", detail, field, found)
			}
			pgtest.CheckErr(t, asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
				return audit.Write(ctx, tx, actor(ten), "", time.Now(), audit.Entry{Action: "x.y", ObjectType: "x", Outcome: "ok", Detail: detail})
			}), "personal data")
		})
	}
	if field, found := audit.Personal(map[string]any{"supplier_id": "0192a000-0000-7000-8000-000000000301", "amount": "12.00", "status": "parked", "number": "BP90000003", "note": "paid @ once"}); found {
		t.Errorf("identifiers flagged: %s", field)
	}
	// Detail that is not JSON, and actions the table rejects.
	if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		return audit.Write(ctx, tx, actor(ten), "", time.Now(), audit.Entry{Action: "x.y", ObjectType: "x", Outcome: "ok", Detail: map[string]any{"c": make(chan int)}})
	}); err == nil {
		t.Fatal("unencodable detail accepted")
	}
	if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		return audit.Write(ctx, tx, actor(ten), "", time.Now(), audit.Entry{Action: "Not An Action", ObjectType: "x", Outcome: "ok"})
	}); err == nil {
		t.Fatal("invalid action accepted")
	}
	// A failure advancing the head is reported (fault injected with a trigger).
	pgtest.Exec(t, `CREATE OR REPLACE FUNCTION public.fail_head() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.seq > 0 AND NEW.tenant_id = current_setting('test.fail_tenant', true)::uuid THEN RAISE EXCEPTION 'injected'; END IF; RETURN NEW; END $$`)
	pgtest.Exec(t, `CREATE TRIGGER fail_head BEFORE UPDATE ON audit.chain_head FOR EACH ROW EXECUTE FUNCTION public.fail_head()`)
	t.Cleanup(func() { pgtest.Exec(t, `DROP TRIGGER fail_head ON audit.chain_head`) })
	if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		// Checked so the injected trigger, not a failed set_config, is what fails the write.
		if _, err := tx.Exec(ctx, "SELECT set_config('test.fail_tenant', $1, true)", ten.ID.String()); err != nil {
			t.Fatal(err)
		}
		return audit.Write(ctx, tx, actor(ten), "", time.Now(), entry)
	}); err == nil {
		t.Fatal("head failure not reported")
	}
	// Verification on a broken transaction reports the error.
	tx, err := pool.Begin(context.Background(), database.Scope{Role: "erp_app", TenantID: ten.ID})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	tx.Rollback(context.Background())
	if _, err := audit.Verify(context.Background(), tx, ten.ID); err == nil {
		t.Fatal("closed transaction accepted")
	}
}

// TestRecord: the events go to the outbox and the entry to the buffer, in
// the request's transaction; an event outside a request is refused before
// anything is audited.
func TestRecord(t *testing.T) {
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	id := uuid.New()
	t.Run("in a request", func(t *testing.T) {
		err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
			ctx, buf := audit.WithBuffer(reqctx.WithPrincipal(reqctx.WithTx(ctx, tx), actor(ten)))
			err := audit.Record(ctx, "platform.operation.cancel", "platform.operation", id, map[string]any{"n": 1},
				outbox.Event{Context: "platform", Name: "operation_completed", AggregateType: "platform.operation", AggregateID: id, Payload: map[string]any{}})
			if err != nil {
				return err
			}
			if buf.Len() != 1 {
				t.Errorf("buffered entries: got %d, want 1", buf.Len())
			}
			var events int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM platform.outbox WHERE aggregate_id = $1`, id).Scan(&events); err != nil {
				return err
			}
			if events != 1 {
				t.Errorf("outbox rows: got %d, want 1", events)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("outside a request", func(t *testing.T) {
		ctx, buf := audit.WithBuffer(context.Background())
		err := audit.Record(ctx, "platform.operation.cancel", "platform.operation", id, nil, outbox.Event{Context: "platform", Name: "operation_completed"})
		if !errors.Is(err, outbox.ErrOutsideRequest) {
			t.Errorf("got %v, want outbox.ErrOutsideRequest", err)
		}
		if buf.Len() != 0 {
			t.Errorf("buffered entries: got %d, want none", buf.Len())
		}
	})
}

// TestAuthenticated: once a step-up operation recorded how the person
// authenticated, every entry the request adds carries it beside its own
// detail, the entries added before do not, and the caller's map is left
// as it was; refusals are not entries of the change and carry none.
func TestAuthenticated(t *testing.T) {
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	facts := map[string]any{"auth_time": "2026-12-15T09:59:00Z", "amr": []string{"pwd", "mfa"}}
	err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		ctx, buf := audit.WithBuffer(reqctx.WithPrincipal(reqctx.WithTx(ctx, tx), actor(ten)))
		before, own := uuid.New(), map[string]any{"reason": "r"}
		if err := audit.Add(ctx, audit.Entry{Action: "identity.principal.block", ObjectType: "identity.principal", ObjectID: before}); err != nil {
			return err
		}
		if err := audit.Authenticated(ctx, facts); err != nil {
			return err
		}
		after, bare, refused := uuid.New(), uuid.New(), uuid.New()
		for id, detail := range map[uuid.UUID]map[string]any{after: own, bare: nil} {
			if err := audit.Add(ctx, audit.Entry{Action: "identity.principal.block", ObjectType: "identity.principal", ObjectID: id, Detail: detail}); err != nil {
				return err
			}
		}
		if err := audit.Refuse(ctx, audit.Entry{Action: "identity.principal.block", ObjectType: "identity.principal", ObjectID: refused}); err != nil {
			return err
		}
		if _, changed := own[audit.AuthenticationDetail]; changed {
			t.Error("the caller's detail: got the authentication added to it, want it left as it was")
		}
		if err := buf.Flush(ctx, tx, actor(ten), "", time.Now()); err != nil {
			return err
		}
		for _, c := range []struct {
			name string
			id   uuid.UUID
			want bool
		}{{"before", before, false}, {"after", after, true}, {"without a detail", bare, true}, {"a refusal", refused, false}} {
			var carries, kept bool
			if err := tx.QueryRow(ctx, `SELECT detail ? 'authentication', coalesce(detail->>'reason' = 'r', false) FROM audit.audit_event WHERE object_id = $1`, c.id).Scan(&carries, &kept); err != nil {
				return err
			}
			if carries != c.want {
				t.Errorf("%s: authentication in the detail: got %v, want %v", c.name, carries, c.want)
			}
			if c.id == after && !kept {
				t.Errorf("%s: got the entry's own detail dropped, want it kept", c.name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := audit.Authenticated(context.Background(), facts); !errors.Is(err, audit.ErrNoBuffer) {
		t.Errorf("outside a unit of work: got %v, want %v", err, audit.ErrNoBuffer)
	}
}

// TestRefusals: a refusal outlives the request's work: FlushRefusals
// writes it alone. Discard drops it with the work it discards.
func TestRefusals(t *testing.T) {
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		ctx, buf := audit.WithBuffer(reqctx.WithPrincipal(reqctx.WithTx(ctx, tx), actor(ten)))
		work := audit.Entry{Action: "test.thing.create", ObjectType: "test.thing", Outcome: "succeeded"}
		refusal := audit.Entry{Action: "test.thing.create", ObjectType: "test.thing", Outcome: "refused", Detail: map[string]any{"source": "rule"}}
		if err := audit.Add(ctx, work); err != nil {
			return err
		}
		if err := audit.Refuse(ctx, refusal); err != nil {
			return err
		}
		audit.Discard(ctx)
		if buf.Len() != 0 {
			t.Errorf("after discard: got %d entries, want none", buf.Len())
		}
		if err := audit.Add(ctx, work); err != nil {
			return err
		}
		if err := audit.Refuse(ctx, refusal); err != nil {
			return err
		}
		if err := buf.FlushRefusals(ctx, tx, actor(ten), "", time.Now()); err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, `SELECT outcome FROM audit.audit_event WHERE tenant_id = $1 AND action = 'test.thing.create'`, ten.ID)
		outcomes, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(outcomes) != 1 || outcomes[0] != "refused" {
			t.Errorf("written: got %v, want the refusal alone", outcomes)
		}
		if buf.Len() != 0 {
			t.Errorf("after the flush: got %d entries, want none", buf.Len())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := audit.Refuse(context.Background(), audit.Entry{}); !errors.Is(err, audit.ErrNoBuffer) {
		t.Errorf("outside a unit of work: got %v, want %v", err, audit.ErrNoBuffer)
	}
}

// TestDiscardFrom: entries buffered since a mark are dropped and those
// before it stand; outside a unit of work there is nothing to mark.
func TestDiscardFrom(t *testing.T) {
	if got := audit.Mark(context.Background()); got != 0 {
		t.Errorf("mark outside a unit of work: got %d, want 0", got)
	}
	audit.DiscardFrom(context.Background(), 0)
	ctx, buf := audit.WithBuffer(context.Background())
	add := func() {
		if err := audit.Add(ctx, audit.Entry{Action: "platform.operation.cancel"}); err != nil {
			t.Fatal(err)
		}
	}
	add()
	mark := audit.Mark(ctx)
	add()
	add()
	audit.DiscardFrom(ctx, mark)
	if buf.Len() != 1 {
		t.Errorf("entries after discarding from the mark: got %d, want 1", buf.Len())
	}
	audit.DiscardFrom(ctx, 5)
	if buf.Len() != 1 {
		t.Errorf("entries after discarding from a later mark: got %d, want 1", buf.Len())
	}
	// A refusal made after the mark stays: the work was refused, not
	// rehearsed (Discard drops it, TestRefusals).
	mark = audit.Mark(ctx)
	if err := audit.Refuse(ctx, audit.Entry{Action: "platform.operation.cancel", Outcome: "refused"}); err != nil {
		t.Fatal(err)
	}
	add()
	audit.DiscardFrom(ctx, mark)
	if buf.Len() != 2 {
		t.Errorf("entries and refusals after discarding from the mark: got %d, want 2 (the entry before it and the refusal)", buf.Len())
	}
}

// TestObjectTypeOf: the action without its verb; an action without one is
// its own type.
func TestObjectTypeOf(t *testing.T) {
	for action, want := range map[string]string{"payments.payment_run.release": "payments.payment_run", "summary": "summary"} {
		t.Run(action, func(t *testing.T) {
			if got := audit.ObjectTypeOf(action); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// TestClientAddress: an entry records where its request came from, and an
// entry of work no request made records nowhere. The address is outside
// the hash chain: the erasure blanking it leaves the chain intact
// (ADR-0026).
func TestClientAddress(t *testing.T) {
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	from := netip.MustParseAddr("203.0.113.24")
	for _, ctx := range []context.Context{reqctx.WithClientAddress(context.Background(), from), context.Background()} {
		if err := asApp(t, pool, ten.ID, func(_ context.Context, tx pgx.Tx) error {
			return audit.Write(ctx, tx, actor(ten), "", time.Now(), audit.Entry{Action: "x.y", ObjectType: "x", Outcome: "succeeded"})
		}); err != nil {
			t.Fatal(err)
		}
	}
	var got []*netip.Addr
	pgtest.Scan(t, `SELECT array_agg(client_address ORDER BY seq) FROM audit.audit_event WHERE tenant_id = $1`, []any{ten.ID}, &got)
	if len(got) != 2 || got[0] == nil || *got[0] != from || got[1] != nil {
		t.Fatalf("addresses: got %v, want [%s <nil>]", got, from)
	}
	ctx := context.Background()
	c := pgtest.Admin(t)
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) // committed below; a failed test leaves nothing behind
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true), set_config('app.erasing', $1, true)`, ten.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE audit.audit_event SET client_address = NULL WHERE tenant_id = $1`, ten.ID); err != nil {
		t.Fatalf("blanking the addresses as the erasure does: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if res := verify(t, pool, ten.ID); res.Checked != 2 || res.BrokenAt != 0 {
		t.Errorf("chain after the addresses were blanked: got %+v, want 2 checked, intact", res)
	}
}

// TestRefuseProblem: a write refused with a business outcome (409 or 422
// without Retry-After) is recorded once on its object, refused, with the
// problem's code and its field errors' fields and codes (never its detail
// or messages) beside the entry's own detail; another error,
// a rule's refusal, a retryable answer and a second refusal of the object
// record nothing, and each answer is the error given.
func TestRefuseProblem(t *testing.T) {
	object := uuid.New()
	entry := func() audit.Entry {
		return audit.Entry{Action: "test.thing.post", ObjectType: "test.thing", ObjectID: object, Detail: map[string]any{"operation": "postThing"}}
	}
	ctx, buf := audit.WithBuffer(context.Background())
	for name, err := range map[string]error{
		"not a problem":     errors.New("database down"),
		"not found":         problem.NotFound("No thing."),
		"a rule's refusal":  problem.Unprocessable("request.rule_refused", "A rule refuses it."),
		"retryable":         busy(),
		"a request refused": problem.BadRequest("request.invalid_body", "Bad."),
	} {
		t.Run(name, func(t *testing.T) {
			if got := audit.RefuseProblem(ctx, entry(), err); !errors.Is(got, err) {
				t.Errorf("answer: got %v, want %v", got, err)
			}
			if buf.Len() != 0 {
				t.Errorf("recorded: got %d entries, want none", buf.Len())
			}
		})
	}
	refused := problem.Conflict("test.thing_closed", "The thing is closed.")
	if got := audit.RefuseProblem(ctx, entry(), refused); !errors.Is(got, refused) {
		t.Errorf("answer: got %v, want %v", got, refused)
	}
	if got := audit.RefuseProblem(ctx, entry(), refused); !errors.Is(got, refused) || buf.Len() != 1 {
		t.Errorf("refused again: got %v and %d entries, want the error and one entry", got, buf.Len())
	}
	if err := audit.RefuseProblem(context.Background(), entry(), refused); !errors.Is(err, audit.ErrNoBuffer) {
		t.Errorf("outside a unit of work: got %v, want %v", err, audit.ErrNoBuffer)
	}
	pool := pgtest.Pool(t)
	ten := pgtest.NewTenant(t)
	if err := asApp(t, pool, ten.ID, func(ctx context.Context, tx pgx.Tx) error {
		ctx, buf := audit.WithBuffer(reqctx.WithPrincipal(reqctx.WithTx(ctx, tx), actor(ten)))
		_ = audit.RefuseProblem(ctx, entry(), problem.Unprocessable("test.thing_invalid", "Ada Lovelace's thing is not valid.", // the problem, returned as given
			problem.FieldError{Field: "name", Code: "invalid", Message: "Ada Lovelace"}))
		if err := buf.FlushRefusals(ctx, tx, actor(ten), "", time.Now()); err != nil {
			return err
		}
		var got string
		if err := tx.QueryRow(ctx, `SELECT outcome || ' ' || detail::text FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2`, ten.ID, object).Scan(&got); err != nil {
			return err
		}
		if want := `refused {"code": "test.thing_invalid", "errors": [{"code": "invalid", "field": "name"}], "source": "problem", "operation": "postThing"}`; got != want {
			t.Errorf("recorded: got %q, want %q", got, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// busy is a 409 that invites a retry, as a lock timeout's is.
func busy() *problem.Problem {
	p := problem.Conflict("request.in_progress", "Busy.")
	p.RetryAfter = 1
	return p
}
