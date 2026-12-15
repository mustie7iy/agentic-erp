package controlplane_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/controlplane"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
	"github.com/mustie7iy/agentic-erp/internal/provisioning"
)

const nameTaken = "tenancy.tenant_name_taken"

// TestTenantNameTakenThroughTheControlPlane (000585; product owner
// 2026-12-15; ADR-0015 As built, tenant names): an operator retrying
// createTenant under a new Idempotency-Key, with the name in another case
// and spacing, is refused with 409 tenancy.tenant_name_taken naming the
// tenant that has it; the first key still replays. A suspended tenant
// keeps its name; an offboarded one frees it.
func TestTenantNameTakenThroughTheControlPlane(t *testing.T) {
	p := newPlane(t)
	name := fresh("Maple")
	key := "key-" + uuid.NewString()
	body := tenantBody(t, name)
	created, _ := p.must(201, "ops|alice", "POST", tenants, body, "Idempotency-Key", key)
	id := created["id"].(string)
	retried := tenantBody(t, "  "+strings.ToUpper(strings.Replace(name, " ", "   ", 1))+" ")
	refused := p.problem(409, nameTaken, "ops|alice", "POST", tenants, retried, "Idempotency-Key", "key-"+uuid.NewString())
	if detail, _ := refused["detail"].(string); !strings.Contains(detail, id) || !strings.Contains(detail, `"`+name+`"`) || !strings.Contains(detail, "(active)") {
		t.Errorf("refusal detail: got %q, want it to name tenant %s, active, and its name %q", detail, id, name)
	}
	again, h := p.must(201, "ops|alice", "POST", tenants, body, "Idempotency-Key", key)
	if again["id"] != id || h.Get("Idempotent-Replayed") != "true" {
		t.Errorf("replay: got %v (Idempotent-Replayed %q), want %s replayed", again["id"], h.Get("Idempotent-Replayed"), id)
	}
	op := controlplane.OperatorFrom(reqctx.Claims{Issuer: p.is.URL, Subject: "ops|alice"})
	if _, err := p.s.Transition(context.Background(), op, uuid.MustParse(id), "suspend", "*"); err != nil {
		t.Fatal(err)
	}
	refused = p.problem(409, nameTaken, "ops|alice", "POST", tenants, retried, "Idempotency-Key", "key-"+uuid.NewString())
	if detail, _ := refused["detail"].(string); !strings.Contains(detail, "(suspended)") {
		t.Errorf("refusal detail: got %q, want the holder named suspended", detail)
	}
	if _, err := p.s.Transition(context.Background(), op, uuid.MustParse(id), "offboard", "*"); err != nil {
		t.Fatal(err)
	}
	reused, _ := p.must(201, "ops|alice", "POST", tenants, retried, "Idempotency-Key", "key-"+uuid.NewString())
	if reused["id"] == id {
		t.Errorf("after the offboarding: got tenant %v again, want a new one", reused["id"])
	}
}

// createRequest is a provisioning request for name, with key when it is
// not empty.
func createRequest(t *testing.T, name, key string) provisioning.Request {
	t.Helper()
	req := provisioning.Request{Name: name, Region: "eu-west", GroupCurrency: "EUR", Document: fixture.Document(t),
		Administrator: provisioning.Administrator{Subject: "idp|ada", DisplayName: "Ada"}}
	if key != "" {
		req.Idempotency = &provisioning.Idempotency{Key: key, Request: uow.Fingerprint{Hash: []byte("h")}}
	}
	return req
}

// TestConcurrentCreatesOfOneName: two operators provision the same name
// at once under different keys. One tenant is created; the other request
// waits on the first's row and is refused with the problem, not a
// deadlock.
func TestConcurrentCreatesOfOneName(t *testing.T) {
	s := service(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	name := fresh("Race")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	ids := make([]uuid.UUID, 2)
	for i, subject := range []string{"alice", "bob"} {
		wg.Go(func() {
			op := controlplane.OperatorFrom(reqctx.Claims{Issuer: "https://ops", Subject: subject})
			c, _, err := s.Create(ctx, op, createRequest(t, name, "key-"+uuid.NewString()))
			ids[i], errs[i] = c.ID, err
		})
	}
	wg.Wait()
	won, lost := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case problem.From(err).Code == nameTaken:
			lost++
		default:
			t.Errorf("a request: got %v, want created or %s", err, nameTaken)
		}
	}
	if won != 1 || lost != 1 {
		t.Errorf("got %d created and %d refused, want one of each", won, lost)
	}
	var n int
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT count(*) FROM tenancy.tenant WHERE name = $1`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("tenants named %q: got %d, want 1", name, n)
	}
}

// TestRetryLosingToItsFirstAttempt: a retry with the same key that passed
// the replay check while its first attempt was still running meets the
// name the first attempt took, and answers that tenant as a replay rather
// than refusing it. The first attempt is run, to its commit, when the
// retry's provisioning transaction begins.
func TestRetryLosingToItsFirstAttempt(t *testing.T) {
	s := service(t)
	ctx := context.Background()
	op := controlplane.OperatorFrom(reqctx.Claims{Issuer: "https://ops", Subject: "alice"})
	req := createRequest(t, fresh("Retried"), "key-"+uuid.NewString())
	req.Idempotency.ActorID, req.Operator = op.ID, op.ID.String()
	var first provisioning.Result
	inner := *s.Provisioner
	s.Provisioner.Begin = func(ctx context.Context, scope database.Scope) (pgx.Tx, error) {
		if first.TenantID == uuid.Nil {
			r, err := inner.Provision(ctx, req)
			if err != nil {
				return nil, err
			}
			first = r
		}
		return s.Pool.Begin(ctx, scope)
	}
	got, replayed, err := s.Create(ctx, op, req)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if !replayed || got.ID != first.TenantID {
		t.Errorf("retry: got %s (replayed %v), want %s replayed", got.ID, replayed, first.TenantID)
	}
}

// TestTenantNameTakenFailures: each statement of a refusal's replay and
// lookup failing is reported, as is the lookup's transaction failing to
// start; a holder offboarded between the refusal and the lookup leaves the
// refusal without a name.
func TestTenantNameTakenFailures(t *testing.T) {
	s := service(t)
	ctx := context.Background()
	op := controlplane.OperatorFrom(reqctx.Claims{Issuer: "https://ops", Subject: "alice"})
	name := fresh("Held name")
	holder, _, err := s.Create(ctx, op, createRequest(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	for n, what := range []string{1: "the key's replay", 2: "the refusal's replay", 3: "the lookup"} {
		if n == 0 {
			continue
		}
		t.Run(what, func(t *testing.T) {
			count := 0
			s.Begin = func(ctx context.Context, scope database.Scope) (pgx.Tx, error) {
				tx, err := s.Pool.Begin(ctx, scope)
				if err != nil {
					return nil, err
				}
				return &pgtest.FailingTx{Tx: tx, FailAt: n, Count: &count}, nil
			}
			_, _, err := s.Create(ctx, op, createRequest(t, name, "key-"+uuid.NewString()))
			if !errors.Is(err, pgtest.ErrInjected) {
				t.Errorf("statement %d failing: got %v, want the injected failure", n, err)
			}
		})
	}
	s.Begin = func(context.Context, database.Scope) (pgx.Tx, error) { return nil, errors.New("database down") }
	_, _, err = s.Create(ctx, op, createRequest(t, name, ""))
	pgtest.CheckErr(t, err, "database down")
	s.Begin = func(ctx context.Context, scope database.Scope) (pgx.Tx, error) {
		pgtest.Exec(t, `UPDATE tenancy.tenant SET status = 'offboarded', version = version + 1 WHERE id = $1`, holder.ID)
		return s.Pool.Begin(ctx, scope)
	}
	_, _, err = s.Create(ctx, op, createRequest(t, name, ""))
	if p := problem.From(err); p.Code != nameTaken || strings.Contains(p.Detail, holder.ID.String()) {
		t.Errorf("holder gone: got %v, want %s without the holder named", err, nameTaken)
	}
	s.Begin = nil
}
