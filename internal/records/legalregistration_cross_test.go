package records_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Batch 113F's integration: a business partner's legal registration
// (A002) under a legal hold (V494) and in a data subject's read (T100a).

// emiratesID is a partner's Emirates ID (illustrative).
const emiratesID = "784-1980-1234567-1"

// registered gives the partner a legal registration, its Emirates ID
// sealed with its last four characters, as the partner API writes it.
func registered(t *testing.T, e fixture.Env, p uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, created_by, updated_by)
		VALUES ($1, $2, 'EID', $3, right($4, 4), $5, $5)`, e.Tenant.ID, p, apitest.Seal(t, e.Tenant.ID, emiratesID), emiratesID, e.Tenant.Human.ID)
}

// registration is the partner's legal registration as stored: its type,
// its identifier opened and its last four characters.
func registration(t *testing.T, e fixture.Env, p uuid.UUID) string {
	t.Helper()
	var kind, last4 string
	var sealed []byte
	pgtest.Scan(t, `SELECT type, identifier_cipher, identifier_last4 FROM partner.legal_registration WHERE partner_id = $1`, []any{p}, &kind, &sealed, &last4)
	var opened string
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		var err error
		opened, err = apitest.FieldKeys().Open(ctx, e.Tenant.ID, sealed)
		return err
	}); err != nil {
		t.Fatalf("open the identifier: %v", err)
	}
	return kind + " " + opened + " " + last4
}

// runDeletion requests a deletion run, runs the deleter's step three
// times, as TestLegalHoldStopsDeletion does, and answers the run's
// subjects.
func runDeletion(t *testing.T, e deletionEnv) string {
	t.Helper()
	r, _, err := e.request(t)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := e.deleter().RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return e.subjects(t, e.read(t, r.ID))
}

// TestLegalHoldKeepsTheLegalRegistration: a held partner's legal
// registration is left as it is by the run that skips the partner, its
// identifier still opening to the Emirates ID; once the hold is released,
// the next run blanks the identifier and its last four characters and
// keeps the type (ADR-0079 §13, ADR-0061 As built A002).
func TestLegalHoldKeepsTheLegalRegistration(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage)
	registered(t, e.Env, e.Supplier)
	e.block(t, e.Supplier)
	h, tag := e.Must(201, "POST", "/v1/legal-holds", partnerHold(e.Supplier), "")
	if got, want := runDeletion(t, e), "BP90000001 skipped legal_hold (0 0 1)"; got != want {
		t.Errorf("the run under the hold: got %s, want %s", got, want)
	}
	if got, want := registration(t, e.Env, e.Supplier), "EID "+emiratesID+" 67-1"; got != want {
		t.Errorf("the registration under the hold: got %s, want %s", got, want)
	}
	e.Must(200, "POST", "/v1/legal-holds/"+h["id"].(string)+":release", release, tag)
	if got, want := runDeletion(t, e), "BP90000001 blanked (0 1 0)"; got != want {
		t.Errorf("the run after the release: got %s, want %s", got, want)
	}
	if got, want := registration(t, e.Env, e.Supplier), "EID "+strings.ToUpper(partner.DeletedText)+" "+partner.DeletedLast4; got != want {
		t.Errorf("the registration after the release: got %s, want %s", got, want)
	}
}

// TestPersonalDataSubjectOfALegalRegistration: a partner's legal
// registration is counted in its data subject's read, the sealed
// identifier and its last four characters each once, without its value.
func TestPersonalDataSubjectOfALegalRegistration(t *testing.T) {
	e := setup(t, nil, "records.privacy.read")
	registered(t, e, e.Supplier)
	got, _ := e.Must(200, "GET", "/v1/personal-data-inventory/subjects/business_partner/"+e.Supplier.String(), "", "")
	var rows []string
	for _, r := range strings.Split(subjectRows(got), ", ") {
		if strings.HasPrefix(r, "legal_registration.") {
			rows = append(rows, r)
		}
	}
	if got, want := strings.Join(rows, ", "), "legal_registration.identifier_cipher 1, legal_registration.identifier_last4 1"; got != want {
		t.Errorf("the registration's rows: got %s, want %s", got, want)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	// Quoted, the last four characters are a whole JSON string: they
	// cannot match inside the subject's id.
	if bytes.Contains(body, []byte(emiratesID)) || bytes.Contains(body, []byte(`"67-1"`)) {
		t.Errorf("the subject's read: got %s, want no value of the registration", body)
	}
}
