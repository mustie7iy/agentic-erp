// Package grc is the governance, risk and compliance context (ADR-0078;
// 02-architecture §2.2, 03-data-model §3.31): the tenant's control
// library, the results of testing its controls, and the control matrix
// of what enforces each control. The library is the tenant's own: no
// control is shipped (ADR-0078 §2). A test is a person's statement of
// what they saw, recorded once and never changed (ADR-0078 §3). A
// control is linked to a permission, a segregation-of-duties rule or a
// configuration path, and the matrix says on read whether each link
// still holds (ADR-0078 §7, §8). A control's owner signs it off for the
// period its frequency gives, a person's statement as a test is, and
// withdraws a sign-off only with a reason (ADR-0078 §14).
//
// The context is a leaf (ADR-0078 §1): it reads the identity context
// and the active configuration through its ports (People, Access,
// Settings), by types of its own, imports no other context, posts
// nothing, and no context imports it.
package grc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func init() {
	// A code already taken in the library, whether it is found by a
	// request after the first or by one racing it (ADR-0078 §2).
	problem.RegisterConstraint("control_code_once", func() *problem.Problem {
		return problem.Conflict("grc.control_code_taken", "The control library already has a control with this code.")
	})
	// A second active link of a control to a target (ADR-0078 §7).
	problem.RegisterConstraint("control_link_once", func() *problem.Problem {
		return problem.Conflict("grc.control_link_exists", "The control is already linked to this; a control has one link to a target.")
	})
	// A second sign-off of a control's period while one stands
	// (ADR-0078 §14).
	problem.RegisterConstraint("control_sign_off_once", func() *problem.Problem {
		return problem.Conflict("grc.control_signed_off",
			"The control is signed off for this period already; withdraw that sign-off with a reason to sign it off again.")
	})
}

// Person is a principal as the context names it: its name, kind (human,
// agent, service) and status (active, blocked, deprovisioned).
type Person struct {
	Name, Kind, Status string
}

// People reads principals (identity context), keyed by id; an id the
// tenant has no principal of is absent.
type People interface {
	Named(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Person, error)
}

// Endpoints implements the grc part of the generated API.
type Endpoints struct {
	Pages    *pagination.Codec
	People   People
	Access   Access
	Settings Settings
}

// The statuses of a control.
const (
	Active  = "active"
	Retired = "retired"
)

// What a control and a test may say (ADR-0078 §2, §3).
var (
	frequencies = []string{"continuous", "daily", "weekly", "monthly", "quarterly", "yearly", "ad_hoc"}
	natures     = []string{"manual", "automated"}
	results     = []string{"passed", "failed"}
)

// Control is a row of grc.control with its last test: the one with the
// latest test date, the one recorded last among several of one date; nil
// while the control was never tested. CurrentPeriod is the period its
// owner signs it off for now, by its frequency, and CurrentSignedOff
// whether a sign-off stands for it; LastSignOff is the latest that
// stands, nil while none does (ADR-0078 §14).
type Control struct {
	ID        uuid.UUID
	Code      string
	Objective string
	Process   string
	OwnerID   uuid.UUID
	Frequency string
	Nature    string
	Status    string
	// FrameworkReferences are the tenant's references to a framework it
	// names, in its order; never nil.
	FrameworkReferences []string
	Version             int32
	CreatedAt           time.Time
	CreatedBy           uuid.UUID
	UpdatedAt           time.Time
	UpdatedBy           uuid.UUID
	LastTest            *Test
	CurrentPeriod       Period
	CurrentSignedOff    bool
	LastSignOff         *SignOff
}

// Test is a row of grc.control_test with its control's code.
type Test struct {
	ID          uuid.UUID
	ControlID   uuid.UUID
	ControlCode string
	TestedOn    time.Time
	Result      string
	Note        string
	TestedBy    uuid.UUID
	CreatedAt   time.Time
}

// controlSelect reads controls under the alias c, each with its last
// test under t (control_test_latest reads it first), its current
// sign-off period under cp (its kind by grc.sign_off_period_kind, the one
// rule of which period a frequency is signed off for), whether a
// sign-off stands for it under cs (control_sign_off_once reads it), and
// its latest standing sign-off under s (control_sign_off_latest). The
// test's and the sign-off's ids are test_id and sign_off_id there, so a
// list's keyset finds one id, the control's.
const controlSelect = `SELECT c.id, c.code, c.objective, c.process, c.owner_id, c.frequency, c.nature, c.status, c.framework_references,
		c.version, c.created_at, c.created_by, c.updated_at, c.updated_by, t.test_id, t.tested_on, t.result, t.note, t.tested_by, t.recorded_at,
		cp.kind, cp.start, cs.signed, s.sign_off_id, s.period_kind, s.period_start, s.conclusion, s.comment, s.signed_by, s.signed_at, s.version
	FROM grc.control c LEFT JOIN LATERAL (
		SELECT ct.id AS test_id, ct.tested_on, ct.result, ct.note, ct.tested_by, ct.created_at AS recorded_at
		FROM grc.control_test ct WHERE ct.tenant_id = c.tenant_id AND ct.control_id = c.id
		ORDER BY ct.tested_on DESC, ct.id DESC LIMIT 1) t ON true
	CROSS JOIN LATERAL (SELECT k.kind, date_trunc(k.kind, current_date::timestamp)::date AS start
		FROM (SELECT grc.sign_off_period_kind(c.frequency) AS kind) k) cp
	CROSS JOIN LATERAL (SELECT EXISTS (SELECT 1 FROM grc.control_sign_off so WHERE so.tenant_id = c.tenant_id AND so.control_id = c.id
		AND so.status = 'signed' AND so.period_kind = cp.kind AND so.period_start = cp.start) AS signed) cs
	LEFT JOIN LATERAL (
		SELECT so.id AS sign_off_id, so.period_kind, so.period_start, so.conclusion, so.comment, so.signed_by, so.created_at AS signed_at, so.version
		FROM grc.control_sign_off so WHERE so.tenant_id = c.tenant_id AND so.control_id = c.id AND so.status = 'signed'
		ORDER BY so.period_start DESC, so.id DESC LIMIT 1) s ON true`

// lastTest is a control's last test as controlSelect reads it: all nil
// while the control was never tested.
type lastTest struct {
	id       *uuid.UUID
	testedOn *time.Time
	result   *string
	note     *string
	testedBy *uuid.UUID
	recorded *time.Time
}

// lastSignOff is a control's latest standing sign-off as controlSelect
// reads it: all nil while none stands.
type lastSignOff struct {
	id         *uuid.UUID
	kind       *string
	start      *time.Time
	conclusion *string
	comment    *string
	signedBy   *uuid.UUID
	signedAt   *time.Time
	version    *int32
}

func scanControl(row pgx.Row) (Control, error) {
	var (
		c Control
		t lastTest
		s lastSignOff
	)
	if err := row.Scan(&c.ID, &c.Code, &c.Objective, &c.Process, &c.OwnerID, &c.Frequency, &c.Nature, &c.Status, &c.FrameworkReferences,
		&c.Version, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy, &t.id, &t.testedOn, &t.result, &t.note, &t.testedBy, &t.recorded,
		&c.CurrentPeriod.Kind, &c.CurrentPeriod.Start, &c.CurrentSignedOff,
		&s.id, &s.kind, &s.start, &s.conclusion, &s.comment, &s.signedBy, &s.signedAt, &s.version); err != nil {
		return Control{}, errs.Wrapf(err, "scan control")
	}
	if t.id != nil {
		c.LastTest = &Test{ID: *t.id, ControlID: c.ID, ControlCode: c.Code, TestedOn: *t.testedOn, Result: *t.result, Note: *t.note,
			TestedBy: *t.testedBy, CreatedAt: *t.recorded}
	}
	if s.id != nil {
		c.LastSignOff = &SignOff{ID: *s.id, ControlID: c.ID, ControlCode: c.Code, Period: Period{Kind: *s.kind, Start: *s.start},
			Conclusion: *s.conclusion, Comment: *s.comment, Status: Signed, SignedBy: *s.signedBy, SignedAt: *s.signedAt, Version: *s.version}
	}
	return c, nil
}

// control reads a control of the tenant, locked for a change when
// forUpdate: recording a test locks it too, so a test and a retirement
// never pass each other.
func control(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Control, error) {
	q := controlSelect + ` WHERE c.id = $1`
	if forUpdate {
		q += ` FOR UPDATE OF c`
	}
	c, err := scanControl(tx.QueryRow(ctx, q, id))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Control{}, problem.NotFoundOf("control")
	case err != nil:
		return Control{}, fmt.Errorf("grc: read control %s: %w", id, err)
	}
	return c, nil
}

// GetControl returns a control of the tenant with its last test.
func GetControl(ctx context.Context, id uuid.UUID) (Control, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Control{}, err
	}
	return control(ctx, tx, id, false)
}

// errRetired refuses a change of a retired control and a test of one.
func errRetired(code string) *problem.Problem {
	return problem.Conflict("grc.control_retired", "Control "+code+" is retired: it changes no more and takes no test.")
}

// oneOf refuses a value of an open enumeration the context does not
// know, naming the field and what it accepts.
func oneOf(field, value string, accepted []string) error {
	if slices.Contains(accepted, value) {
		return nil
	}
	list := strings.Join(accepted, ", ")
	return problem.Unprocessable("request.validation_failed", "The request is not valid: "+field+" is one of "+list+".",
		problem.FieldError{Field: field, Code: "invalid", Message: "one of " + list})
}

// owner checks the person a control or a risk (what) names as its
// owner: an active person of the tenant, never an agent or a service.
func (e *Endpoints) owner(ctx context.Context, id uuid.UUID, what string) error {
	people, err := e.People.Named(ctx, []uuid.UUID{id})
	if err != nil {
		return fmt.Errorf("grc: owner %s of a %s: %w", id, what, err)
	}
	p, ok := people[id]
	switch {
	case !ok:
		return problem.ReferenceNotFound("owner_id", "principal", "no principal with this id")
	case p.Kind != "human" || p.Status != "active":
		return problem.Invalid("grc.invalid_owner", "owner_id", "The owner of a "+what+" is an active person, not an agent or a service.")
	}
	return nil
}
