package offboarding_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/offboarding"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// heldReason is a hold's reason: it names a person, so neither a refusal
// nor its audit entry may carry it.
const heldReason = "Fee dispute with Ivy Moreau"

// heldTenant is an offboarded tenant whose export is complete and whose
// grace period has ended, with a document in the store, as the worker
// and an operator find it.
type heldTenant struct {
	ctx        context.Context
	e          fixture.Env
	tenant     uuid.UUID
	store      blobstore.Dir
	w          *offboarding.Worker
	clock      *time.Time
	document   string
	principals int64
}

func newHeldTenant(t *testing.T) *heldTenant {
	t.Helper()
	ctx := context.Background()
	clock := time.Now().UTC().Truncate(time.Second)
	store := blobstore.Dir{Root: t.TempDir(), Now: func() time.Time { return clock }}
	h := &heldTenant{ctx: ctx, e: fixture.New(t, "payables.invoice.read"), store: store, clock: &clock}
	h.w = worker(t, pgtest.Pool(t), store, h.clock)
	h.tenant = h.e.Tenant.ID
	h.document = blobstore.Key(h.tenant, blobstore.KindDocuments, "abc")
	if err := store.Put(ctx, h.document, []byte("%PDF"), blobstore.PutOptions{ContentType: "application/pdf"}); err != nil {
		t.Fatalf("store a document: %v", err)
	}
	pgtest.Exec(t, `UPDATE tenancy.tenant SET status = 'offboarded', version = version + 1 WHERE id = $1`, h.tenant)
	if _, err := h.w.Export(ctx, h.tenant); err != nil {
		t.Fatalf("export: %v", err)
	}
	*h.clock = h.clock.Add(2 * time.Hour) // past the grace period
	h.principals = count(t, `SELECT count(*) FROM identity.principal WHERE tenant_id = $1`, h.tenant)
	return h
}

// place places a hold on the tenant's supplier, as a records
// administrator would, and returns its id.
func (h *heldTenant) place(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO records.legal_hold (tenant_id, id, scope, partner_id, partner_number, reason, created_by, updated_by)
		VALUES ($1, $2, 'business_partner', $3, 'BP90000001', $4, $5, $5)`, h.tenant, id, h.e.Supplier, heldReason, h.e.Tenant.Human.ID)
	return id
}

// placeYear places a hold on the tenant's company 2000's year 2026.
func (h *heldTenant) placeYear(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO records.legal_hold (tenant_id, id, scope, legal_entity_id, fiscal_year, reason, created_by, updated_by)
		VALUES ($1, $2, 'fiscal_year', $3, 2026, 'Tax audit', $4, $4)`, h.tenant, id, h.e.DE, h.e.Tenant.Human.ID)
	return id
}

func (h *heldTenant) release(t *testing.T, id uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `UPDATE records.legal_hold SET released_at = now(), released_by = $2, release_reason = 'Settled', version = version + 1, updated_by = $2
		WHERE id = $1`, id, h.e.Tenant.Human.ID)
}

// untouched fails unless the tenant still has its rows and its document
// and is not recorded erased.
func (h *heldTenant) untouched(t *testing.T, when string) {
	t.Helper()
	if n := count(t, `SELECT count(*) FROM identity.principal WHERE tenant_id = $1`, h.tenant); n != h.principals {
		t.Errorf("%s: principals: got %d, want %d", when, n, h.principals)
	}
	if _, _, err := h.store.Get(h.ctx, h.document); err != nil {
		t.Errorf("%s: the document: got %v, want it kept", when, err)
	}
	if n := count(t, `SELECT count(*) FROM tenancy.tenant WHERE id = $1 AND erased_at IS NULL`, h.tenant); n != 1 {
		t.Errorf("%s: got the tenant recorded erased, want not", when)
	}
	if n := count(t, `SELECT count(*) FROM tenancy.outbox WHERE tenant_id = $1 AND event_type LIKE '%tenant_erased%'`, h.tenant); n != 0 {
		t.Errorf("%s: got %d erasure events, want none", when, n)
	}
}

// refusals are the tenant's audit entries of refused erasures by actor,
// oldest first, with their detail.
func (h *heldTenant) refusals(t *testing.T, actor uuid.UUID) []map[string]any {
	t.Helper()
	rows, err := pgtest.Admin(t).Query(h.ctx, `SELECT detail FROM audit.audit_event
		WHERE tenant_id = $1 AND action = 'tenancy.tenant.erase' AND outcome = 'refused' AND actor_id = $2 ORDER BY seq`, h.tenant, actor)
	if err != nil {
		t.Fatalf("read the refusals: %v", err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatalf("scan a refusal: %v", err)
		}
		var d map[string]any
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatalf("a refusal's detail: %v", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read the refusals: %v", err)
	}
	return out
}

// wantHeld fails unless err is the refusal for held active holds, naming
// their number and nothing of what they hold.
func wantHeld(t *testing.T, err error, held string) {
	t.Helper()
	p := problem.From(err)
	if p.Status != 409 || p.Code != offboarding.LegalHoldCode {
		t.Fatalf("got %v, want 409 %s", err, offboarding.LegalHoldCode)
	}
	if !strings.Contains(p.Detail, held) {
		t.Errorf("detail: got %q, want it to name %s", p.Detail, held)
	}
	if strings.Contains(p.Detail, "Ivy") || strings.Contains(p.Detail, "BP90000001") || strings.Contains(p.Detail, "Tax audit") {
		t.Errorf("detail: got %q, want no reason and no partner", p.Detail)
	}
}

// TestErasureRefusedWhileHeld (A007, ADR-0079 §13): while a legal hold of
// the tenant stands, its erasure is refused, by an operator's request and
// by the worker's round, with 409 tenancy.legal_hold naming how many
// holds stand; nothing is deleted and each refusal is audited without the
// holds' reasons. The worker tries every round and records its refusal
// once while nothing changes (run twice), other tenants are erased in the
// same round, and once every hold is released the round erases the
// tenant by its normal path.
func TestErasureRefusedWhileHeld(t *testing.T) {
	h := newHeldTenant(t)
	released := h.place(t)
	h.release(t, released) // a released hold does not count
	first, second := h.place(t), h.placeYear(t)
	operator := uuid.New()

	t.Run("an operator's request", func(t *testing.T) {
		for range 2 {
			_, err := h.w.Erase(h.ctx, h.tenant, operator, map[string]any{"operator": operator.String(), "issuer": "ops"})
			wantHeld(t, err, "2 active legal holds")
		}
		h.untouched(t, "after the operator's requests")
		got := h.refusals(t, operator)
		if len(got) != 2 {
			t.Fatalf("operator's refusals audited: got %d, want 2, one per request", len(got))
		}
		keys := make([]string, 0, len(got[0]))
		for k := range got[0] {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if want := "active_legal_holds code issuer operator source"; strings.Join(keys, " ") != want {
			t.Errorf("audit detail: got %v, want the keys %s", keys, want)
		}
		if got[0]["active_legal_holds"] != float64(2) || got[0]["code"] != offboarding.LegalHoldCode {
			t.Errorf("audit detail: got %v, want 2 holds and the code", got[0])
		}
	})

	t.Run("the worker's rounds, twice", func(t *testing.T) {
		other := fixture.New(t, "payables.invoice.read").Tenant.ID
		pgtest.Exec(t, `UPDATE tenancy.tenant SET status = 'offboarded', version = version + 1 WHERE id = $1`, other)
		for i := range 2 {
			if _, _, err := h.w.RunOnce(h.ctx); err != nil {
				t.Fatalf("round %d: got %v, want the held tenant to wait", i+1, err)
			}
			*h.clock = h.clock.Add(2 * time.Hour) // the other tenant, exported by the first round, past its grace period
		}
		h.untouched(t, "after two rounds")
		if got := h.refusals(t, offboarding.Actor); len(got) != 1 {
			t.Errorf("the worker's refusals audited: got %d, want 1 for two rounds", len(got))
		}
		if n := count(t, `SELECT count(*) FROM tenancy.tenant WHERE id = $1 AND erased_at IS NOT NULL`, other); n != 1 {
			t.Errorf("the tenant without a hold: got it not erased, want it erased in the same rounds")
		}
	})

	t.Run("one hold released", func(t *testing.T) {
		h.release(t, first)
		if _, _, err := h.w.RunOnce(h.ctx); err != nil {
			t.Fatal(err)
		}
		h.untouched(t, "with one hold left")
		got := h.refusals(t, offboarding.Actor)
		if len(got) != 2 || got[1]["active_legal_holds"] != float64(1) {
			t.Errorf("the worker's refusals: got %v, want a second one for 1 hold", got)
		}
		_, err := h.w.Erase(h.ctx, h.tenant, operator, nil)
		wantHeld(t, err, "1 active legal hold;")
	})

	t.Run("every hold released", func(t *testing.T) {
		h.release(t, second)
		if _, _, err := h.w.RunOnce(h.ctx); err != nil {
			t.Fatal(err)
		}
		if n := count(t, `SELECT count(*) FROM identity.principal WHERE tenant_id = $1`, h.tenant); n != 0 {
			t.Errorf("principals after the release: got %d, want 0", n)
		}
		if n := count(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'tenancy.tenant.erase' AND outcome = 'succeeded'`, h.tenant); n != 1 {
			t.Errorf("erasures audited: got %d, want 1", n)
		}
		if n := count(t, `SELECT count(*) FROM records.legal_hold WHERE tenant_id = $1`, h.tenant); n != 0 {
			t.Errorf("released holds after the erasure: got %d, want them erased with the tenant", n)
		}
	})
}

// TestErasureHeldFailures: every database statement of a refused erasure
// failing in turn fails it and records nothing; so do its commit failing
// and a worker without a reader of the holds.
func TestErasureHeldFailures(t *testing.T) {
	h := newHeldTenant(t)
	h.place(t)
	pool := pgtest.Pool(t)
	eachStatementFailing(t, pool, &h.w.Begin, func() error {
		_, err := h.w.Erase(h.ctx, h.tenant, offboarding.Actor, nil)
		if problem.From(err).Code == offboarding.LegalHoldCode {
			return nil
		}
		return err
	})
	if got := h.refusals(t, offboarding.Actor); len(got) != 1 {
		t.Errorf("refusals audited: got %d, want 1, by the run that completed", len(got))
	}
	operator := uuid.New()
	h.w.Begin = brokenCommitAt(pool, 1)
	if _, err := h.w.Erase(h.ctx, h.tenant, operator, nil); !errors.Is(err, pgtest.ErrInjected) {
		t.Errorf("the refusal's commit failing: got %v, want %v", err, pgtest.ErrInjected)
	}
	if got := h.refusals(t, operator); len(got) != 0 {
		t.Errorf("refusals after the failed commit: got %d, want 0", len(got))
	}
	h.w.Begin = nil
	h.w.Holds = nil
	if _, err := h.w.Erase(h.ctx, h.tenant, operator, nil); err == nil || !strings.Contains(err.Error(), "no reader of its legal holds") {
		t.Errorf("without a reader of the holds: got %v, want the erasure refused", err)
	}
	h.untouched(t, "after the failures")
}
