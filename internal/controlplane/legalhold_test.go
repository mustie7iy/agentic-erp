package controlplane_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/controlplane"
	"github.com/mustie7iy/agentic-erp/internal/offboarding"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/provisioning"
)

// holdReason is a hold's reason: it names a person, so neither the
// refusal nor its audit entry may carry it.
const holdReason = "Claim by Ivy Moreau"

// heldPlane is a tenant provisioned through the control plane with the
// legal holds placed on it by its records administrator.
type heldPlane struct {
	p      *plane
	tenant uuid.UUID
}

func newHeldPlane(t *testing.T) *heldPlane {
	t.Helper()
	p := newPlane(t)
	created, _ := p.must(201, "ops|alice", "POST", tenants, tenantBody(t, fresh("Held")), "Idempotency-Key", "key-"+uuid.NewString())
	return &heldPlane{p: p, tenant: uuid.MustParse(created["id"].(string))}
}

// place places an active hold on a partner of the tenant.
func (h *heldPlane) place(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO records.legal_hold (tenant_id, id, scope, partner_id, partner_number, reason, created_by, updated_by)
		VALUES ($1, $2, 'business_partner', $3, 'BP90000001', $4, $5, $5)`, h.tenant, id, uuid.New(), holdReason, uuid.New())
	return id
}

func (h *heldPlane) release(t *testing.T, id uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `UPDATE records.legal_hold SET released_at = now(), released_by = created_by, release_reason = 'Settled', version = version + 1
		WHERE id = $1`, id)
}

// offboardRefused offboards the tenant through the control plane and
// fails unless it is refused for held holds, naming how many and nothing
// of them, the tenant left as it was in status.
func (h *heldPlane) offboardRefused(t *testing.T, held, status string) {
	t.Helper()
	p := h.p.in(t)
	_, tag := p.must(200, "ops|alice", "GET", tenants+"/"+h.tenant.String(), "")
	refused := p.problem(409, offboarding.LegalHoldCode, "ops|bob", "POST", tenants+"/"+h.tenant.String()+":offboard", "", "If-Match", tag.Get("ETag"))
	detail, _ := refused["detail"].(string)
	if !strings.Contains(detail, held) {
		t.Errorf("refusal's detail: got %q, want it to name %s", detail, held)
	}
	for _, secret := range []string{"Ivy", "BP90000001"} {
		if strings.Contains(detail, secret) {
			t.Errorf("refusal's detail: got %q, want nothing of the holds (%s)", detail, secret)
		}
	}
	after, afterTag := p.must(200, "ops|alice", "GET", tenants+"/"+h.tenant.String(), "")
	if after["status"] != status {
		t.Errorf("status after the refusal: got %v, want %s", after["status"], status)
	}
	if afterTag.Get("ETag") != tag.Get("ETag") {
		t.Errorf("version after the refusal: got %s, want %s unchanged", afterTag.Get("ETag"), tag.Get("ETag"))
	}
}

// TestOffboardingRefusedWhileHeld (A010, product owner 2026-12-05;
// ADR-0079 §13): while a legal hold of the tenant stands, its offboarding
// is refused, from active or suspended, with 409 tenancy.legal_hold naming
// how many holds stand; the tenant keeps its status and version, no event
// is published, and each refusal is audited without the holds' reasons.
// Once every hold is released the tenant is offboarded by the normal path.
func TestOffboardingRefusedWhileHeld(t *testing.T) {
	h := newHeldPlane(t)
	released := h.place(t)
	h.release(t, released) // a released hold does not count
	first, second := h.place(t), h.place(t)

	t.Run("two holds, active", func(t *testing.T) {
		h.offboardRefused(t, "2 active legal holds;", "active")
		d := auditDetail(t, h.tenant, "tenancy.tenant.offboard")
		keys := slices.Sorted(maps.Keys(d))
		if want := "active_legal_holds code issuer operator source status"; strings.Join(keys, " ") != want {
			t.Errorf("audit detail: got %v, want the keys %s", keys, want)
		}
		for key, want := range map[string]any{"active_legal_holds": float64(2), "code": offboarding.LegalHoldCode, "status": "active", "operator": h.p.opID("ops|bob")} {
			if d[key] != want {
				t.Errorf("audit detail %s: got %v, want %v", key, d[key], want)
			}
		}
		var outcome string
		pgtest.Scan(t, `SELECT outcome FROM audit.audit_event WHERE tenant_id = $1 AND action = 'tenancy.tenant.offboard' ORDER BY seq DESC LIMIT 1`, []any{h.tenant}, &outcome)
		if outcome != "refused" {
			t.Errorf("audit outcome: got %s, want refused", outcome)
		}
	})

	t.Run("one hold, suspended", func(t *testing.T) {
		h.release(t, first)
		h.p.in(t).must(200, "ops|alice", "POST", tenants+"/"+h.tenant.String()+":suspend", "", "If-Match", "*")
		h.offboardRefused(t, "1 active legal hold;", "suspended")
	})

	t.Run("every hold released", func(t *testing.T) {
		h.release(t, second)
		offboarded, _ := h.p.in(t).must(200, "ops|bob", "POST", tenants+"/"+h.tenant.String()+":offboard", "", "If-Match", "*")
		if offboarded["status"] != "offboarded" {
			t.Errorf("status: got %v, want offboarded", offboarded["status"])
		}
		var refusals, events int
		pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'tenancy.tenant.offboard' AND outcome = 'refused'`, []any{h.tenant}, &refusals)
		pgtest.Scan(t, `SELECT count(*) FROM tenancy.outbox WHERE tenant_id = $1 AND event_type LIKE '%tenant_status_changed%' AND payload->>'status' = 'offboarded'`, []any{h.tenant}, &events)
		if refusals != 2 {
			t.Errorf("refusals audited: got %d, want 2", refusals)
		}
		if events != 1 {
			t.Errorf("offboarding events: got %d, want 1", events)
		}
	})
}

// TestOffboardingHeldFailures: every database statement of a refused
// offboarding failing in turn fails it; so do its commit failing and a
// control plane without a reader of the holds. None offboards the tenant.
func TestOffboardingHeldFailures(t *testing.T) {
	s := service(t)
	ctx := context.Background()
	op := controlplane.OperatorFrom(reqctx.Claims{Issuer: "https://ops", Subject: "alice"})
	created, _, err := s.Create(ctx, op, provisioning.Request{Name: fresh("Held"), Region: "eu-west", GroupCurrency: "EUR", Document: fixture.Document(t),
		Administrator: provisioning.Administrator{Subject: "idp|ada", DisplayName: "Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	h := &heldPlane{tenant: created.ID}
	h.place(t)
	everyFailure(t, s, "a held offboarding", func(ctx context.Context) error {
		_, err := s.Transition(ctx, op, created.ID, "offboard", "*")
		if problem.From(err).Code == offboarding.LegalHoldCode {
			return nil
		}
		return err
	})
	s.Begin = func(ctx context.Context, scope database.Scope) (pgx.Tx, error) {
		tx, err := s.Pool.Begin(ctx, scope)
		if err != nil {
			return nil, err
		}
		return &pgtest.FailingTx{Tx: tx, FailCommit: true}, nil
	}
	if _, err := s.Transition(ctx, op, created.ID, "offboard", "*"); !errors.Is(err, pgtest.ErrInjected) {
		t.Errorf("the refusal's commit failing: got %v, want %v", err, pgtest.ErrInjected)
	}
	s.Begin, s.Holds = nil, nil
	if _, err := s.Transition(ctx, op, created.ID, "offboard", "*"); err == nil || !strings.Contains(err.Error(), "no reader of its legal holds") {
		t.Errorf("without a reader of the holds: got %v, want the offboarding refused", err)
	}
	got, err := s.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != controlplane.Active {
		t.Errorf("status after the failures: got %s, want %s", got.Status, controlplane.Active)
	}
}
