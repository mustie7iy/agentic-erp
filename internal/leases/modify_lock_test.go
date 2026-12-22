package leases_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// errUnfinished is the answer of a holding transaction whose goroutine
// ended before its call returned: apitest.Committed failed the test.
var errUnfinished = errors.New("holding transaction did not finish")

// holding runs call in a committed request of the tenant's person and
// keeps its transaction open until release is called; it returns once
// call has returned, and done answers the transaction's outcome.
func holding(t *testing.T, e env, call func(ctx context.Context) error) (release func(), done <-chan error) {
	t.Helper()
	held, out := make(chan struct{}), make(chan error, 1)
	wait := make(chan struct{})
	release = sync.OnceFunc(func() { close(wait) })
	t.Cleanup(release)
	go func() {
		err := errUnfinished
		defer func() { out <- err }()
		err = apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			if err := call(ctx); err != nil {
				return err
			}
			close(held)
			<-wait
			return nil
		})
	}()
	select {
	case <-held:
	case err := <-out:
		t.Fatalf("holding transaction: %v", err)
	}
	return release, out
}

// waitsForRuns polls until a transaction waits for the company's lease
// runs' lock.
func waitsForRuns(t *testing.T, e env, what string) {
	t.Helper()
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var waiting int
		pgtest.Scan(t, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND ((classid::bigint << 32) | objid::bigint) = hashtextextended('leases.run:' || $1::uuid || ':' || $2::uuid, 0)`,
			[]any{e.Tenant.ID, e.DE}, &waiting)
		return waiting > 0
	}, "%s did not wait for the company's lease runs", what)
}

// TestModifyHoldsRuns (V093, V105; ADR-0008, ADR-0073 §12): a modification
// holds its company's lease runs until it commits, so a run that starts
// meanwhile waits and then posts the new schedule version's lines; a run
// that holds them makes a modification wait, which then finds the lines it
// would change posted (409).
func TestModifyHoldsRuns(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	rent := gen.NewOptMoney(gen.Money{Amount: "1100.00", Currency: "EUR"})
	t.Run("a run waits for a modification", func(t *testing.T) {
		id := uuid.MustParse(e.active(t, office))
		release, done := holding(t, e, func(ctx context.Context) error {
			_, err := h.CreateLeaseModification(ctx, &gen.LeaseModificationCreate{Kind: "reassessment", EffectiveDate: day(2026, 1, 15),
				ChangesFrom: gen.NewOptDate(day(2026, 3, 1)), PaymentAmount: rent, Reason: "Indexed."},
				gen.CreateLeaseModificationParams{ID: id, IfMatch: `"2"`})
			return err
		})
		run := make(chan int, 1)
		r := apitest.Req{Method: "POST", Path: runs, Body: e.runBody(2026, 3), Tenant: e.Tenant.ID, As: e.Tenant.Human, Key: apitest.NewKey()}
		go func() { run <- e.API.Do(r).Code }()
		waitsForRuns(t, e, "the run")
		release()
		if err := <-done; err != nil {
			t.Fatalf("modification: %v", err)
		}
		if code := <-run; code != 201 {
			t.Fatalf("run: got %d, want 201", code)
		}
		if n := e.count(t, `SELECT count(*) FROM leases.run_posting WHERE tenant_id = $1 AND contract_id = $2 AND schedule_version = 2
				AND first_line_no = 1 AND last_line_no = 3`, id); n != 1 {
			t.Errorf("postings of version 2's lines 1 to 3: got %d, want 1", n)
		}
	})
	t.Run("a modification waits for a run", func(t *testing.T) {
		id := uuid.MustParse(e.active(t, office))
		release, done := holding(t, e, func(ctx context.Context) error {
			_, err := h.CreateLeaseRun(ctx, &gen.LeaseRunCreate{LegalEntityID: e.DE, FiscalYear: 2026, FiscalPeriod: 6}, gen.CreateLeaseRunParams{})
			return err
		})
		modified := make(chan int, 1)
		body := mustJSON(t, map[string]any{"kind": "reassessment", "effective_date": "2026-01-15", "changes_from": "2026-03-01",
			"payment_amount": map[string]any{"amount": "1100.00", "currency": "EUR"}, "reason": "Indexed."})
		r := apitest.Req{Method: "POST", Path: modifications(id.String()), Body: body, Tenant: e.Tenant.ID, As: e.Tenant.Human,
			Key: apitest.NewKey(), IfMatch: `"2"`}
		go func() { modified <- e.API.Do(r).Code }()
		waitsForRuns(t, e, "the modification")
		release()
		if err := <-done; err != nil {
			t.Fatalf("run: %v", err)
		}
		if code := <-modified; code != 409 {
			t.Errorf("modification: got %d, want 409 (the lines it changes posted meanwhile)", code)
		}
	})
}

// day is the date at midnight UTC.
func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
}
