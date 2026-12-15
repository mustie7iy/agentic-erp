package controlplane_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/controlplane"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestKeyRotationPolicy: the worker rotates the keys of active tenants
// whose key is older than the age, once per round, as a system actor.
func TestKeyRotationPolicy(t *testing.T) {
	p := newPlane(t)
	ctx := context.Background()
	created, _ := p.must(201, "ops|alice", "POST", tenants, tenantBody(t, fresh("Aging")), "Idempotency-Key", "key-"+uuid.NewString())
	id := uuid.MustParse(created["id"].(string))
	pool := p.s.Pool
	var logs pgtest.SyncBuffer // Run logs on its goroutine while the test polls
	k := &controlplane.KeyRotator{Pool: pool, Keys: apitest.FieldKeys(), AppRole: "erp_app", WorkerRole: "erp_worker", Age: 24 * time.Hour,
		Log: slog.New(slog.NewTextHandler(&logs, nil))}
	admin := pgtest.Admin(t)
	keys := func() int {
		var n int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM tenancy.tenant_key WHERE tenant_id = $1`, id).Scan(&n); err != nil {
			t.Fatalf("count tenant keys: %v", err)
		}
		return n
	}
	age := func() { // the active key gets older than the policy allows
		pgtest.Exec(t, `UPDATE tenancy.tenant_key SET created_at = now() - interval '25 hours', version = version + 1 WHERE tenant_id = $1 AND status = 'active'`, id)
	}
	// A fresh key is not due (other tests' tenants on the legacy key are, and get keys of their own); an aged one is, once.
	if _, err := k.RunOnce(ctx); err != nil {
		t.Fatalf("fresh: %v", err)
	}
	if got := keys(); got != 1 {
		t.Fatalf("fresh: got %d keys, want 1", got)
	}
	age()
	n, err := k.RunOnce(ctx)
	if err != nil {
		t.Fatalf("due: %v", err)
	}
	if n < 1 {
		t.Errorf("due: got %d rotated, want at least 1", n)
	}
	if got := keys(); got != 2 {
		t.Fatalf("due: got %d keys, want 2", got)
	}
	if _, err := k.RunOnce(ctx); err != nil {
		t.Fatalf("again: %v", err)
	}
	if got := keys(); got != 2 {
		t.Fatalf("again: got %d keys, want 2", got)
	}
	detail := auditDetail(t, id, "tenancy.tenant.rotate_key")
	if detail["policy"] != "24h0m0s" {
		t.Errorf("audit entry policy: got %v, want 24h0m0s", detail["policy"])
	}
	if detail["resealed"] == nil {
		t.Errorf("audit entry resealed: got none, want a count")
	}
	// A tenant that is not active is skipped by the round and refused on request.
	p.must(200, "ops|alice", "POST", tenants+"/"+id.String()+":suspend", "", "If-Match", "*")
	age()
	if _, err := k.RunOnce(ctx); err != nil {
		t.Fatalf("suspended: %v", err)
	}
	if got := keys(); got != 2 {
		t.Fatalf("suspended: got %d keys, want 2", got)
	}
	_, err = k.Rotate(ctx, id)
	pgtest.WantErr(t, err, "suspended")
	if _, err := k.Rotate(ctx, uuid.New()); err == nil {
		t.Fatal("rotate nobody")
	}
	p.must(200, "ops|alice", "POST", tenants+"/"+id.String()+":resume", "", "If-Match", "*")
	// Every statement and transaction failing in turn is reported.
	for n := 1; n < 60; n++ {
		count := 0
		k.Begin = func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
			tx, err := pool.Begin(ctx, s)
			if err != nil {
				return nil, err
			}
			return &pgtest.FailingTx{Tx: tx, FailAt: n, Count: &count}, nil
		}
		_, err := k.Rotate(ctx, id)
		if err == nil {
			if n == 1 {
				t.Fatal("rotated without a statement to fail")
			}
			break
		}
		if !errors.Is(err, pgtest.ErrInjected) {
			t.Fatalf("statement %d: %v", n, err)
		}
	}
	k.Begin = func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
		tx, err := pool.Begin(ctx, s)
		if err != nil {
			return nil, err
		}
		return &pgtest.FailingTx{Tx: tx, FailCommit: true}, nil
	}
	age()
	if _, err := k.Rotate(ctx, id); !errors.Is(err, pgtest.ErrInjected) {
		t.Fatalf("commit: got %v, want the injected failure", err)
	}
	k.Begin = func(context.Context, database.Scope) (pgx.Tx, error) { return nil, errors.New("pool down") }
	_, err = k.RunOnce(ctx)
	pgtest.WantErr(t, err, "pool down")
	for _, n := range []int{1, 2} { // the tenants' statuses, then their recent keys
		t.Run(fmt.Sprintf("due statement %d failing", n), func(t *testing.T) {
			k.Begin = func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
				tx, err := pool.Begin(ctx, s)
				if err != nil {
					return nil, err
				}
				return &pgtest.FailingTx{Tx: tx, FailAt: n}, nil
			}
			if _, err := k.RunOnce(ctx); !errors.Is(err, pgtest.ErrInjected) {
				t.Fatalf("due query: got %v, want %v", err, pgtest.ErrInjected)
			}
		})
	}
	calls := 0
	k.Begin = func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("pool down")
		}
		return pool.Begin(ctx, s)
	}
	age()
	_, err = k.RunOnce(ctx)
	pgtest.WantErr(t, err, "rotating the key")
	k.Begin = nil
	// Run rounds until stopped: work done is logged, a failing round too, and the default interval.
	age()
	k.Interval = time.Millisecond
	runCtx, cancel := context.WithCancel(ctx)
	defer func() { cancel() }() // a failed wait below still stops the worker running then
	done := make(chan struct{})
	go func() { k.Run(runCtx); close(done) }()
	pgtest.Eventually(t, 30*time.Second, func() bool { return strings.Contains(logs.String(), `msg="key rotation round" rotated=`) },
		"no round logged its work; logs: %s", &logs)
	cancel()
	<-done
	k.Begin = func(context.Context, database.Scope) (pgx.Tx, error) { return nil, errors.New("pool down") }
	runCtx, cancel = context.WithCancel(ctx)
	done = make(chan struct{})
	go func() { k.Run(runCtx); close(done) }()
	pgtest.Eventually(t, 30*time.Second, func() bool { return strings.Contains(logs.String(), "key rotation round failed") },
		"no failing round logged; logs: %s", &logs)
	cancel()
	<-done
	k.Begin, k.Interval = nil, 0
	stopped, cancelNow := context.WithCancel(ctx)
	cancelNow()
	k.Run(stopped)
}

// TestARotationFailureDoesNotStopTheRound: a tenant whose key cannot be
// rotated (its master key gone, say) is reported, and the tenants after it
// in the round are still rotated rather than starved round after round.
func TestARotationFailureDoesNotStopTheRound(t *testing.T) {
	p := newPlane(t)
	ctx := context.Background()
	var ids []uuid.UUID
	for _, name := range []string{"Stuck", "Behind"} {
		created, _ := p.must(201, "ops|alice", "POST", tenants, tenantBody(t, fresh(name)), "Idempotency-Key", "key-"+uuid.NewString())
		id := uuid.MustParse(created["id"].(string))
		pgtest.Exec(t, `UPDATE tenancy.tenant_key SET created_at = now() - interval '25 hours', version = version + 1 WHERE tenant_id = $1 AND status = 'active'`, id)
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	stuck, behind := ids[0], ids[1] // the round takes tenants in id order: the failing one before the other
	pool := p.s.Pool
	k := &controlplane.KeyRotator{Pool: pool, Keys: apitest.FieldKeys(), AppRole: "erp_app", WorkerRole: "erp_worker", Age: 24 * time.Hour,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Begin: func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
			if s.TenantID == stuck {
				return nil, pgtest.ErrInjected
			}
			return pool.Begin(ctx, s)
		}}
	rotated, err := k.RunOnce(ctx)
	if !errors.Is(err, pgtest.ErrInjected) {
		t.Fatalf("round error: got %v, want the injected failure", err)
	}
	if !strings.Contains(err.Error(), stuck.String()) {
		t.Errorf("round error: got %v, want it to name tenant %s", err, stuck)
	}
	if rotated < 1 {
		t.Errorf("rotated: got %d, want at least 1 (the tenant behind)", rotated)
	}
	var keys int
	if err := pgtest.Admin(t).QueryRow(ctx, `SELECT count(*) FROM tenancy.tenant_key WHERE tenant_id = $1`, behind).Scan(&keys); err != nil {
		t.Fatalf("count tenant keys: %v", err)
	}
	if keys != 2 {
		t.Errorf("keys of the tenant behind the failing one: got %d, want 2", keys)
	}
}

// TestKeyRotationClock: the rotator judges a key's age and dates its audit
// entry by its own clock, not the wall clock.
func TestKeyRotationClock(t *testing.T) {
	p := newPlane(t)
	ctx := context.Background()
	created, _ := p.must(201, "ops|alice", "POST", tenants, tenantBody(t, fresh("Clocked")), "Idempotency-Key", "key-"+uuid.NewString())
	id := uuid.MustParse(created["id"].(string))
	// 25 hours old by the database's clock, 23 by a clock two hours behind:
	// inside the 24-hour policy for the rotator.
	pgtest.Exec(t, `UPDATE tenancy.tenant_key SET created_at = now() - interval '25 hours', version = version + 1 WHERE tenant_id = $1 AND status = 'active'`, id)
	at := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Microsecond)
	k := &controlplane.KeyRotator{Pool: p.s.Pool, Keys: apitest.FieldKeys(), AppRole: "erp_app", WorkerRole: "erp_worker", Age: 24 * time.Hour,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return at }}
	if _, err := k.RunOnce(ctx); err != nil {
		t.Fatalf("round: %v", err)
	}
	admin := pgtest.Admin(t)
	var keys int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM tenancy.tenant_key WHERE tenant_id = $1`, id).Scan(&keys); err != nil {
		t.Fatalf("count tenant keys: %v", err)
	}
	if keys != 1 {
		t.Errorf("keys after a round by the clock: got %d, want 1 (not due)", keys)
	}
	if _, err := k.Rotate(ctx, id); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	var occurred time.Time
	if err := admin.QueryRow(ctx, `SELECT occurred_at FROM audit.audit_event WHERE tenant_id = $1 AND action = 'tenancy.tenant.rotate_key' ORDER BY seq DESC LIMIT 1`, id).Scan(&occurred); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if !occurred.Equal(at) {
		t.Errorf("audit time: got %v, want %v", occurred, at)
	}
}
