package records_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/records"
)

// manage is the permission to place and release legal holds.
const manage = "records.legal_hold.manage"

// partnerHold is the body placing a hold on the partner.
func partnerHold(id uuid.UUID) string {
	return fmt.Sprintf(`{"scope": "business_partner", "partner_id": %q, "reason": "Dispute over the 2025 invoices"}`, id)
}

// yearHold is the body placing a hold on the company's fiscal year.
func yearHold(le uuid.UUID, year int) string {
	return fmt.Sprintf(`{"scope": "fiscal_year", "legal_entity_id": %q, "fiscal_year": %d, "reason": "Tax audit of %d"}`, le, year, year)
}

// release is the body releasing a hold.
const release = `{"reason": "Audit closed"}`

// TestLegalHolds (V494, ADR-0079 §13): a hold of a partner and one of a
// fiscal year are placed with what they name, listed by every filter and
// a page at a time, read, and released once at the version read, with who
// released them, when and why.
func TestLegalHolds(t *testing.T) {
	e := setup(t, nil, manage)
	p, tag := e.Must(201, "POST", "/v1/legal-holds", partnerHold(e.Supplier), "")
	if got := fmt.Sprint(p["scope"], " ", p["partner_number"], " ", p["partner_name"] != "", " ", p["status"], " ", p["created_by_name"] != "", " ", tag); got !=
		`business_partner BP90000001 true active true "1"` {
		t.Errorf("the partner's hold: got %s", got)
	}
	y, _ := e.Must(201, "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
	if got := fmt.Sprint(y["company_code"], " ", y["company_name"], " ", y["fiscal_year"], " ", y["partner_id"]); got != "2000 Acme GmbH 2026 <nil>" {
		t.Errorf("the year's hold: got %s", got)
	}
	for query, want := range map[string]int{
		"": 2, "?scope=fiscal_year": 1, "?status=released": 0, "?status=active": 2, "?partner_id=" + e.Supplier.String(): 1,
		"?legal_entity_id=" + e.DE.String(): 1, "?fiscal_year=2025": 0, "?fiscal_year=2026": 1,
	} {
		t.Run("list "+query, func(t *testing.T) {
			got, _ := e.Must(200, "GET", "/v1/legal-holds"+query, "", "")
			if n := len(got["items"].([]any)); n != want {
				t.Errorf("got %d holds, want %d", n, want)
			}
		})
	}
	first, _ := e.Must(200, "GET", "/v1/legal-holds?page_size=1", "", "")
	rest, _ := e.Must(200, "GET", "/v1/legal-holds?page_size=1&page_token="+first["next_page_token"].(string), "", "")
	if a, b := first["items"].([]any)[0].(map[string]any), rest["items"].([]any)[0].(map[string]any); a["id"] != y["id"] || b["id"] != p["id"] || rest["next_page_token"] != nil {
		t.Errorf("pages: got %v then %v, want the year's hold, then the partner's, last", a["id"], b["id"])
	}
	path := "/v1/legal-holds/" + p["id"].(string)
	_, tag = e.Must(200, "GET", path, "", "")
	e.Problem(412, "request.version_mismatch", "POST", path+":release", release, `"9"`)
	e.Problem(422, "request.validation_failed", "POST", path+":release", `{"reason": " "}`, tag)
	got, tag := e.Must(200, "POST", path+":release", release, tag)
	if s := fmt.Sprint(got["status"], " ", got["release_reason"], " ", got["released_by"] == e.Tenant.Human.ID.String(), " ", got["released_by_name"] != "", " ", tag); s !=
		`released Audit closed true true "2"` {
		t.Errorf("released: got %s", s)
	}
	e.Problem(409, "records.legal_hold_released", "POST", path+":release", release, tag)
	e.Problem(404, "request.not_found", "GET", "/v1/legal-holds/"+uuid.NewString(), "", "")
	var actions []string
	rows, _ := pgtest.Admin(t).Query(context.Background(), `SELECT action FROM audit.audit_event WHERE tenant_id = $1 AND object_type = 'records.legal_hold' ORDER BY seq`, e.Tenant.ID)
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(actions, " "); got != "records.legal_hold.place records.legal_hold.place records.legal_hold.release" {
		t.Errorf("audit records: got %s", got)
	}
}

// TestLegalHoldRefusals: a hold needs a reason and exactly the fields of
// its scope, a partner of the tenant and a fiscal year set up for a
// company the caller may act in; a partner's hold needs access to all
// companies, and a caller without it sees no hold it may not; agents
// neither place nor read holds.
func TestLegalHoldRefusals(t *testing.T) {
	e := setup(t, nil, manage)
	for name, c := range map[string]struct {
		body, code, field string
	}{
		"no reason":                  {fmt.Sprintf(`{"scope": "business_partner", "partner_id": %q, "reason": " "}`, e.Supplier), "request.validation_failed", "reason"},
		"a partner with a year":      {fmt.Sprintf(`{"scope": "business_partner", "partner_id": %q, "fiscal_year": 2026, "reason": "r"}`, e.Supplier), "request.validation_failed", "scope"},
		"a year without its company": {`{"scope": "fiscal_year", "fiscal_year": 2026, "reason": "r"}`, "request.validation_failed", "scope"},
		"a year with a partner":      {fmt.Sprintf(`{"scope": "fiscal_year", "legal_entity_id": %q, "fiscal_year": 2026, "partner_id": %q, "reason": "r"}`, e.DE, e.Supplier), "request.validation_failed", "scope"},
		"an unknown scope":           {`{"scope": "document", "reason": "r"}`, "request.validation_failed", "scope"},
		"an unknown partner":         {partnerHold(uuid.New()), "request.reference_not_found", "partner_id"},
		"an unknown company":         {yearHold(uuid.New(), 2026), "request.reference_not_found", "legal_entity_id"},
		"a year not set up":          {yearHold(e.DE, 1990), "request.validation_failed", "fiscal_year"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(422, c.code, "POST", "/v1/legal-holds", c.body, "")
			if errs, _ := got["errors"].([]any); len(errs) == 0 || errs[0].(map[string]any)["field"] != c.field {
				t.Errorf("got %v, want the field %s named", got["errors"], c.field)
			}
		})
	}
	p, _ := e.Must(201, "POST", "/v1/legal-holds", partnerHold(e.Supplier), "")
	y, _ := e.Must(201, "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
	agent := e.As(e.Tenant.Agent)
	agent.Problem(403, "identity.agent_not_allowed", "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
	agent.Problem(403, "identity.agent_not_allowed", "GET", "/v1/legal-holds", "", "")
	pgtest.Exec(t, `UPDATE identity.principal SET all_companies = false, version = version + 1 WHERE id = $1`, e.Tenant.Human.ID)
	e.Problem(403, "records.all_companies_required", "POST", "/v1/legal-holds", partnerHold(e.Supplier), "")
	e.Problem(422, "request.reference_not_found", "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
	for _, id := range []any{p["id"], y["id"]} {
		e.Problem(404, "request.not_found", "GET", "/v1/legal-holds/"+id.(string), "", "")
		e.Problem(404, "request.not_found", "POST", "/v1/legal-holds/"+id.(string)+":release", release, `"1"`)
	}
	if got, _ := e.Must(200, "GET", "/v1/legal-holds", "", ""); len(got["items"].([]any)) != 0 {
		t.Errorf("list without company access: got %v, want none", got["items"])
	}
}

// TestLegalHoldStopsArchiving: a held year is refused archiving and
// reads as held; once released it is archived; a run queued before a hold
// fails at the archiver with the hold's code, audited.
func TestLegalHoldStopsArchiving(t *testing.T) {
	e := setupArchive(t, false, manage)
	h, tag := e.as().Must(201, "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
	refused := e.as().Problem(409, "records.legal_hold", "POST", "/v1/archiving-runs", body(e.DE, "journal_entry", 2026), "")
	if !strings.Contains(refused["detail"].(string), h["id"].(string)) {
		t.Errorf("the refusal: got %v, want it to name the hold", refused["detail"])
	}
	s, _ := e.as().Must(200, "GET", "/v1/retention-status?document_kind=journal_entry&legal_entity_id="+e.DE.String(), "", "")
	if y := s["years"].([]any)[0].(map[string]any); y["fiscal_year"] != float64(2026) || y["legal_hold"] != true {
		t.Errorf("the status: got %v, want 2026 held", y)
	}
	e.as().Must(200, "POST", "/v1/legal-holds/"+h["id"].(string)+":release", release, tag)
	run, _ := e.as().Must(201, "POST", "/v1/archiving-runs", body(e.DE, "journal_entry", 2026), "")
	e.as().Must(201, "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
	e.round(t)
	got := e.run(t, run["id"].(string))
	if fmt.Sprint(got["status"], " ", got["failure_code"]) != "failed records.legal_hold" {
		t.Errorf("the run queued before the hold: got %v %v, want failed records.legal_hold", got["status"], got["failure_code"])
	}
	var code string
	pgtest.Scan(t, `SELECT detail->>'code' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'records.archiving_run.fail'`, []any{e.Tenant.ID}, &code)
	if code != "records.legal_hold" {
		t.Errorf("the failure's audit record: got %q, want records.legal_hold", code)
	}
	if objects := e.objectsIn(t); len(objects) != 0 {
		t.Errorf("objects written: got %v, want none", objects)
	}
}

// TestLegalHoldStopsDeletion: the preview marks a held partner and counts
// it; a run takes it and skips it as held, audited, while the other is
// blanked; once released, a later run blanks it.
func TestLegalHoldStopsDeletion(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage)
	e.block(t, e.Supplier)
	e.block(t, e.Vendor)
	h, tag := e.Must(201, "POST", "/v1/legal-holds", partnerHold(e.Supplier), "")
	preview, _ := e.Must(200, "GET", "/v1/personal-data-deletion-preview", "", "")
	items := preview["items"].([]any)
	if got := fmt.Sprint(preview["count"], " ", preview["held_count"], " ", items[0].(map[string]any)["legal_hold"], " ", items[1].(map[string]any)["legal_hold"]); got != "2 1 true false" {
		t.Errorf("the preview: got %s, want two, the supplier held", got)
	}
	r, _, err := e.request(t)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := e.deleter().RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.subjects(t, e.read(t, r.ID)); got != "BP90000001 skipped legal_hold, BP90000002 blanked (0 1 1)" {
		t.Errorf("the run: got %s", got)
	}
	var name, reason string
	pgtest.Scan(t, `SELECT name FROM partner.business_partner WHERE id = $1`, []any{e.Supplier}, &name)
	pgtest.Scan(t, `SELECT detail->>'skip_reason' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'records.deletion_run.skip'`, []any{e.Tenant.ID}, &reason)
	if name == partner.DeletedText || reason != records.SkipLegalHold {
		t.Errorf("the held supplier: got name %s, skip audited as %q; want kept, %q", name, reason, records.SkipLegalHold)
	}
	e.Must(200, "POST", "/v1/legal-holds/"+h["id"].(string)+":release", release, tag)
	again, _, err := e.request(t)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.deleter().RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.subjects(t, e.read(t, again.ID)); got != "BP90000001 blanked (0 1 0)" {
		t.Errorf("after the release: got %s", got)
	}
}

// committedHold places a hold in a transaction that stays open until
// release is closed, signalling placed once the hold is written; done
// gets the transaction's outcome.
func committedHold(t *testing.T, e deletionEnv, in records.HoldInput, placed chan<- struct{}, letGo <-chan struct{}, done chan<- error) {
	t.Helper()
	signal := sync.OnceFunc(func() { close(placed) })
	err := errors.New("transaction setup failed")
	defer func() { signal(); done <- err }() // the test never waits on a body that did not run
	err = apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := e.endpoints().PlaceHold(ctx, in)
		signal()
		<-letGo
		return err
	})
}

// waitingOn waits until a statement like the pattern waits for a lock in
// the test's own database, not another package's running beside it.
func waitingOn(t *testing.T, pattern, what string) {
	t.Helper()
	admin := pgtest.Admin(t)
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var n int
		if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
			WHERE NOT l.granted AND a.datname = current_database() AND a.query LIKE $1`, pattern).Scan(&n); err != nil {
			t.Fatalf("read the lock waits: %v", err)
		}
		return n > 0
	}, "%s", what)
}

// TestLegalHoldBeforeTheDeleter: a hold placed while a deletion run is
// queued locks the partner's pending subject, so the deleter's step waits
// for it and, once it commits, skips the partner: nothing is blanked
// after a hold (the opposite order, the deleter's step first, makes the
// hold wait instead: lockCovered).
func TestLegalHoldBeforeTheDeleter(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage)
	e.block(t, e.Supplier)
	r, _, err := e.request(t)
	if err != nil {
		t.Fatal(err)
	}
	placed, letGo, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	closeOnce := sync.OnceFunc(func() { close(letGo) })
	defer closeOnce()
	go committedHold(t, e, records.HoldInput{Scope: records.HoldBusinessPartner, PartnerID: &e.Supplier, Reason: "Claim filed"}, placed, letGo, held)
	<-placed
	stepped := make(chan error, 1)
	go func() { _, err := e.deleter().RunOnce(context.Background()); stepped <- err }()
	waitingOn(t, "%FROM records.deletion_run_subject%status = 'pending'%FOR UPDATE%", "the deleter's step did not wait for the hold")
	closeOnce()
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if err := <-stepped; err != nil {
		t.Fatal(err)
	}
	if got := e.subjects(t, e.read(t, r.ID)); got != "BP90000001 skipped legal_hold (0 0 1)" {
		t.Errorf("after the hold: got %s, want the supplier skipped as held", got)
	}
}

// TestLegalHoldBeforeTheArchiver: a hold placed while an archiving run is
// queued holds the run's row, so the archiver's round passes it by
// (FOR UPDATE SKIP LOCKED), leaving it queued, and, once the hold commits,
// fails it. The round's count is not asserted: it settles other tenants'
// runs that earlier tests of the package leave queued.
func TestLegalHoldBeforeTheArchiver(t *testing.T) {
	e := setupArchive(t, false, manage)
	run, _ := e.as().Must(201, "POST", "/v1/archiving-runs", body(e.DE, "journal_entry", 2026), "")
	ctx := context.Background()
	err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		year := int16(2026)
		if _, err := e.archiver().Endpoints.PlaceHold(ctx, records.HoldInput{Scope: records.HoldFiscalYear, LegalEntityID: &e.DE, FiscalYear: &year, Reason: "Audit"}); err != nil {
			return err
		}
		if _, err := e.archiver().RunOnce(ctx); err != nil {
			return fmt.Errorf("a round while the hold is placed: %w", err)
		}
		if got := e.run(t, run["id"].(string))["status"]; got != "queued" {
			return fmt.Errorf("the run after a round while the hold is placed: got %v, want queued", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.archiver().RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.run(t, run["id"].(string)); fmt.Sprint(got["status"], " ", got["failure_code"]) != "failed records.legal_hold" {
		t.Errorf("after the hold: got %v %v, want failed records.legal_hold", got["status"], got["failure_code"])
	}
}

// countHolds counts the tenant's active holds as the offboarding and the
// erasure of a tenant do (TenantHolds), in a transaction of the application
// role in the tenant's scope that stays open until letGo is closed,
// signalling counted once it has counted; done gets the count, or the
// transaction's failure. With offboard set it then offboards the tenant
// in that transaction, as the control plane's offboarding does (A010).
func countHolds(pool *database.Pool, e deletionEnv, offboard bool, counted chan<- int, letGo <-chan struct{}, done chan<- error) {
	ctx := context.Background()
	tx, err := pool.Begin(ctx, database.Scope{Role: "erp_app", TenantID: e.Tenant.ID})
	if err != nil {
		counted <- -1
		done <- err
		return
	}
	defer func() { _ = tx.Rollback(ctx) }() // after the commit a no-op; after a failure the transaction ends either way
	n, err := records.TenantHolds{}.Active(ctx, tx)
	if err == nil && offboard {
		_, err = tx.Exec(ctx, `UPDATE tenancy.tenant SET status = 'offboarded', version = version + 1 WHERE id = $1`, e.Tenant.ID)
	}
	counted <- n
	if err != nil {
		done <- err
		return
	}
	<-letGo
	done <- tx.Commit(ctx)
}

// TestLegalHoldBeforeTheErasure (A007): counting a tenant's holds before
// its erasure waits for a hold being placed and counts it once it
// commits; in the opposite order, a hold placed while the erasure has
// counted waits until the erasure ends, so no hold commits under an
// erasure that counted none.
func TestLegalHoldBeforeTheErasure(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage)
	pool := pgtest.Pool(t)
	t.Run("the hold first", func(t *testing.T) {
		placed, letGo, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		closeOnce := sync.OnceFunc(func() { close(letGo) })
		defer closeOnce()
		go committedHold(t, e, records.HoldInput{Scope: records.HoldBusinessPartner, PartnerID: &e.Supplier, Reason: "Claim filed"}, placed, letGo, held)
		<-placed
		counted, done := make(chan int, 1), make(chan error, 1)
		go countHolds(pool, e, false, counted, closed(), done)
		waitingOn(t, "%pg_advisory_xact_lock(%", "the erasure's count did not wait for the hold")
		closeOnce()
		if err := <-held; err != nil {
			t.Fatal(err)
		}
		if n := <-counted; n != 1 {
			t.Errorf("holds counted: got %d, want 1, the hold placed meanwhile", n)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("the erasure first", func(t *testing.T) {
		counted, letGo, done := make(chan int, 1), make(chan struct{}), make(chan error, 1)
		closeOnce := sync.OnceFunc(func() { close(letGo) })
		defer closeOnce()
		go countHolds(pool, e, false, counted, letGo, done)
		if n := <-counted; n != 1 {
			t.Fatalf("holds counted: got %d, want 1, the first one's", n)
		}
		placed, held := make(chan struct{}), make(chan error, 1)
		go committedHold(t, e, records.HoldInput{Scope: records.HoldBusinessPartner, PartnerID: &e.Vendor, Reason: "Claim filed"}, placed, closed(), held)
		waitingOn(t, "%pg_advisory_xact_lock_shared(%", "the hold did not wait for the erasure's count")
		closeOnce()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := <-held; err != nil {
			t.Fatal(err)
		}
	})
}

// TestLegalHoldAfterTheOffboarding (A010): a hold placed while the
// tenant's offboarding has counted its holds (none) waits for the
// offboarding to end, then finds the tenant offboarded and is refused as
// the door refuses an offboarded tenant's requests: no hold is left that
// the tenant could no longer release.
func TestLegalHoldAfterTheOffboarding(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage)
	counted, letGo, done := make(chan int, 1), make(chan struct{}), make(chan error, 1)
	closeOnce := sync.OnceFunc(func() { close(letGo) })
	defer closeOnce()
	go countHolds(pgtest.Pool(t), e, true, counted, letGo, done)
	if n := <-counted; n != 0 {
		t.Fatalf("holds counted: got %d, want 0", n)
	}
	placed, held := make(chan struct{}), make(chan error, 1)
	go committedHold(t, e, records.HoldInput{Scope: records.HoldBusinessPartner, PartnerID: &e.Supplier, Reason: "Claim filed"}, placed, closed(), held)
	waitingOn(t, "%pg_advisory_xact_lock_shared(%", "the hold did not wait for the offboarding's count")
	closeOnce()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p := problem.From(<-held); p.Status != 403 || p.Code != "tenancy.tenant_inactive" {
		t.Errorf("the hold after the offboarding: got %d %s, want 403 tenancy.tenant_inactive", p.Status, p.Code)
	}
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM records.legal_hold WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	if n != 0 {
		t.Errorf("holds of the offboarded tenant: got %d, want 0", n)
	}
}

// closed is a channel closed already: a transaction that need not wait.
func closed() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// TestTenantHoldsFailures: the erasure's count failing to take its lock,
// or to count, fails it.
func TestTenantHoldsFailures(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage)
	ctx := context.Background()
	for n, want := range map[int]string{1: "records: lock the legal holds", 2: "records: count the active legal holds"} {
		t.Run(want, func(t *testing.T) {
			tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: e.Tenant.ID})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }() // the test's own transaction; nothing to keep
			_, err = records.TenantHolds{}.Active(ctx, &pgtest.FailingTx{Tx: tx, FailAt: n})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("statement %d failing: got %v, want %s", n, err, want)
			}
		})
	}
}

// partnersDown is a partner context that does not answer.
type partnersDown struct{}

func (partnersDown) Names(context.Context, []uuid.UUID) (map[uuid.UUID]partner.Named, error) {
	return nil, errors.New("partner down")
}

// calendarDown is a ledger that does not answer for fiscal years.
type calendarDown struct{}

func (calendarDown) Years(context.Context, uuid.UUID) ([]ledger.FiscalYearSpan, error) {
	return nil, errors.New("ledger down")
}

// TestLegalHoldDatabaseFailures: every database statement of placing,
// reading, listing and releasing a hold failing in turn fails the call,
// as do its ports not answering.
func TestLegalHoldDatabaseFailures(t *testing.T) {
	e := setupDeletion(t, map[string]int{"1000": 0, "2000": 0}, manage, "records.retention.read")
	ep := e.endpoints()
	year := gen.NewOptInt32(2026)
	h, _ := e.Must(201, "POST", "/v1/legal-holds", partnerHold(e.Supplier), "")
	id := uuid.MustParse(h["id"].(string))
	place := func(req gen.LegalHoldCreate) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := ep.CreateLegalHold(ctx, &req, gen.CreateLegalHoldParams{})
			return err
		}
	}
	partnerReq := gen.LegalHoldCreate{Scope: records.HoldBusinessPartner, PartnerID: gen.NewOptUUID(e.Vendor), Reason: "r"}
	yearReq := gen.LegalHoldCreate{Scope: records.HoldFiscalYear, LegalEntityID: gen.NewOptUUID(e.DE), FiscalYear: year, Reason: "r"}
	for name, call := range map[string]func(ctx context.Context) error{
		"a partner placed": place(partnerReq),
		"a year placed":    place(yearReq),
		"read": func(ctx context.Context) error {
			_, err := ep.GetLegalHold(ctx, gen.GetLegalHoldParams{ID: id})
			return err
		},
		"listed": func(ctx context.Context) error {
			_, err := ep.ListLegalHolds(ctx, gen.ListLegalHoldsParams{FiscalYear: year})
			return err
		},
		"released": func(ctx context.Context) error {
			_, err := ep.ReleaseLegalHold(ctx, &gen.ReasonInput{Reason: "r"}, gen.ReleaseLegalHoldParams{ID: id, IfMatch: `"1"`})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
	// Page sizes are checked by the handler too, for callers other than the generated router.
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := ep.ListLegalHolds(ctx, gen.ListLegalHoldsParams{PageSize: gen.NewOptInt32(0)})
		return err
	}); problem.From(err).Code != "request.invalid_page_size" {
		t.Errorf("page_size 0: got %v, want request.invalid_page_size", err)
	}
	read := func(ctx context.Context, ep *records.Endpoints) error {
		_, err := ep.GetLegalHold(ctx, gen.GetLegalHoldParams{ID: id})
		return err
	}
	for name, c := range map[string]struct {
		change func(ep *records.Endpoints)
		fn     func(ctx context.Context, ep *records.Endpoints) error
		want   string
	}{
		"the partner context, placing": {func(ep *records.Endpoints) { ep.Partners = partnersDown{} },
			func(ctx context.Context, ep *records.Endpoints) error {
				_, err := ep.CreateLegalHold(ctx, &partnerReq, gen.CreateLegalHoldParams{})
				return err
			}, "partner down"},
		"the partner context, reading": {func(ep *records.Endpoints) { ep.Partners = partnersDown{} }, read, "partner down"},
		"tenancy, placing": {func(ep *records.Endpoints) { ep.LegalEntities = entities{err: errors.New("tenancy down")} },
			func(ctx context.Context, ep *records.Endpoints) error {
				_, err := ep.CreateLegalHold(ctx, &yearReq, gen.CreateLegalHoldParams{})
				return err
			}, "tenancy down"},
		"the ledger, placing": {func(ep *records.Endpoints) { ep.Calendar = calendarDown{} },
			func(ctx context.Context, ep *records.Endpoints) error {
				_, err := ep.CreateLegalHold(ctx, &yearReq, gen.CreateLegalHoldParams{})
				return err
			}, "ledger down"},
		"identity, reading": {func(ep *records.Endpoints) { ep.People = people{} }, read, "identity down"},
	} {
		t.Run(name, func(t *testing.T) {
			ep := e.endpoints()
			c.change(ep)
			err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error { return c.fn(ctx, ep) })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %s", err, c.want)
			}
		})
	}
	t.Run("tenancy, reading a year's hold", func(t *testing.T) {
		y, _ := e.Must(201, "POST", "/v1/legal-holds", yearHold(e.DE, 2026), "")
		ep := e.endpoints()
		ep.LegalEntities = entities{err: errors.New("tenancy down")}
		err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			_, err := ep.GetLegalHold(ctx, gen.GetLegalHoldParams{ID: uuid.MustParse(y["id"].(string))})
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "tenancy down") {
			t.Errorf("got %v, want tenancy down", err)
		}
	})
}
