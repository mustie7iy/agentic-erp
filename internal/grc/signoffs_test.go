package grc_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/grc"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// signOffOf is the JSON of a sign-off.
func signOffOf(period, conclusion, comment string) string {
	return fmt.Sprintf(`{"period": %q, "conclusion": %q, "comment": %q}`, period, conclusion, comment)
}

// withdrawalOf is the JSON of a withdrawal.
func withdrawalOf(reason string) string { return fmt.Sprintf(`{"reason": %q}`, reason) }

// period is a period of the database's date today moved by the
// interval, written by the format: 'YYYY-MM' for a month, 'YYYY' for a
// year, 'YYYY-"Q"Q' for a quarter.
func period(t *testing.T, interval, format string) string {
	t.Helper()
	var p string
	pgtest.Scan(t, `SELECT to_char(current_date + $1::interval, $2)`, []any{interval, format}, &p)
	return p
}

// month is the database's month today moved by months.
func month(t *testing.T, months int) string {
	t.Helper()
	return period(t, fmt.Sprintf("%d months", months), "YYYY-MM")
}

// recordAs records a control of the frequency owned by owner and returns
// its id.
func (e env) recordAs(t *testing.T, code, frequency string, owner uuid.UUID) string {
	t.Helper()
	body := strings.Replace(controlOf(code, "Payments", owner), `"continuous"`, fmt.Sprintf("%q", frequency), 1)
	c, _ := e.Must(201, "POST", "/v1/controls", body, "")
	return apitest.String(t, c, "id")
}

// TestSignOff: the control's owner signs it off for the current month
// with a conclusion and a comment; the control shows its current period
// signed off and the sign-off as its latest, without a new version; the
// audit record and ControlChanged name the period and the conclusion,
// never the comment (T98d acceptance).
func TestSignOff(t *testing.T) {
	e := setup(t)
	id, tag := e.record(t, "PAY-01", "Payments")
	path := "/v1/controls/" + id
	read, _ := e.Must(200, "GET", path, "", "")
	wantFields(t, read, map[string]any{"current_period": month(t, 0), "current_period_signed_off": false})
	if _, ok := read["last_sign_off"]; ok {
		t.Errorf("last_sign_off before any sign-off: got %v, want none", read["last_sign_off"])
	}
	const comment = "Every run of the month released by another person (run PR-12)."
	got, signTag := e.Must(201, "POST", path+"/sign-offs", signOffOf(month(t, 0), "effective", comment), "")
	s := apitest.String(t, got, "id")
	if signTag != `"1"` {
		t.Errorf("the sign-off's ETag: got %s, want \"1\"", signTag)
	}
	wantFields(t, got, map[string]any{"control_id": id, "control_code": "PAY-01", "period": month(t, 0), "period_start": day0(t, "month"),
		"period_end": dayEnd(t, "month"), "conclusion": "effective", "comment": comment, "status": "signed", "signed_by": e.Tenant.Human.ID.String(),
		"signed_by_name": "human", "version": float64(1)})
	for _, f := range []string{"withdrawal_reason", "withdrawn_by", "withdrawn_by_name", "withdrawn_at"} {
		if _, ok := got[f]; ok {
			t.Errorf("%s of a standing sign-off: got %v, want none", f, got[f])
		}
	}
	read, after := e.Must(200, "GET", path, "", "")
	if after != tag {
		t.Errorf("the control's ETag after a sign-off: got %s, want %s unchanged", after, tag)
	}
	wantFields(t, read, map[string]any{"current_period_signed_off": true})
	wantFields(t, apitest.Object(t, read, "last_sign_off"), map[string]any{"id": s, "period": month(t, 0), "conclusion": "effective",
		"comment": comment, "signed_by_name": "human", "status": "signed"})
	a := e.audited(t, id)
	wantAudit := fmt.Sprintf(`grc.control.sign_off {"code": "PAY-01", "period": %q, "conclusion": "effective", "sign_off_id": %q}`, month(t, 0), s)
	if len(a) != 2 || a[1] != wantAudit {
		t.Errorf("audit: got %v, want %s second", a, wantAudit)
	}
	events := e.changed(t)
	if len(events) != 2 {
		t.Fatalf("events: got %d, want 2", len(events))
	}
	wantFields(t, events[1], map[string]any{"control_id": id, "change": "signed_off", "version": float64(1), "test": nil, "link": nil})
	wantFields(t, apitest.Object(t, events[1], "sign_off"), map[string]any{"sign_off_id": s, "period": month(t, 0), "conclusion": "effective",
		"status": "signed", "signed_by": e.Tenant.Human.ID.String()})
	if events[0]["sign_off"] != nil {
		t.Errorf("sign_off of the created event: got %v, want null", events[0]["sign_off"])
	}
	apitest.NeverPublished(t, e.Tenant, "grc", "PR-12")
	for _, rec := range a {
		if strings.Contains(rec, "PR-12") {
			t.Errorf("audit record %s: got the comment in it, want none", rec)
		}
	}
}

// day0 is the first day of the database's period of the kind today.
func day0(t *testing.T, kind string) string {
	t.Helper()
	var d string
	pgtest.Scan(t, `SELECT date_trunc($1, current_date::timestamp)::date::text`, []any{kind}, &d)
	return d
}

// dayEnd is the last day of the database's period of the kind today.
func dayEnd(t *testing.T, kind string) string {
	t.Helper()
	var d string
	pgtest.Scan(t, `SELECT (date_trunc($1, current_date::timestamp) + ('1 ' || $1)::interval - interval '1 day')::date::text`, []any{kind}, &d)
	return d
}

// TestSignOffPeriods: a control is signed off by the month, the quarter
// or the year its frequency gives; a period is read with its first and
// last day; a period of another kind is refused with the form expected.
func TestSignOffPeriods(t *testing.T) {
	e := setup(t)
	for _, c := range []struct {
		frequency, current, past, start, end, other string
	}{
		{"daily", month(t, 0), "2024-02", "2024-02-01", "2024-02-29", "2024"},
		{"weekly", month(t, 0), "2025-12", "2025-12-01", "2025-12-31", "2025-Q4"},
		{"monthly", month(t, 0), "2025-11", "2025-11-01", "2025-11-30", "2025"},
		{"quarterly", period(t, "0 days", `YYYY-"Q"Q`), "2025-Q2", "2025-04-01", "2025-06-30", "2025-05"},
		{"yearly", period(t, "0 days", "YYYY"), "2025", "2025-01-01", "2025-12-31", "2025-Q1"},
		{"ad_hoc", period(t, "0 days", "YYYY"), "2024", "2024-01-01", "2024-12-31", "2024-01"},
	} {
		t.Run(c.frequency, func(t *testing.T) {
			e := e.in(t)
			id := e.recordAs(t, "C-"+strings.ToUpper(c.frequency), c.frequency, e.Tenant.Human.ID)
			path := "/v1/controls/" + id
			read, _ := e.Must(200, "GET", path, "", "")
			wantFields(t, read, map[string]any{"current_period": c.current})
			got, _ := e.Must(201, "POST", path+"/sign-offs", signOffOf(c.past, "effective_with_exceptions", "Two late reviews."), "")
			wantFields(t, got, map[string]any{"period": c.past, "period_start": c.start, "period_end": c.end})
			m := e.Problem(422, "grc.sign_off_period_mismatch", "POST", path+"/sign-offs", signOffOf(c.other, "effective", "Seen."), "")
			if !strings.Contains(fmt.Sprint(m["errors"]), "as "+c.current) {
				t.Errorf("the mismatch: got %v, want the form expected, as %s", m["errors"], c.current)
			}
			e.Must(201, "POST", path+"/sign-offs", signOffOf(c.current, "effective", "Seen."), "")
			read, _ = e.Must(200, "GET", path, "", "")
			wantFields(t, read, map[string]any{"current_period_signed_off": true})
		})
	}
}

// TestSignOffRefusals: only the control's owner signs it off, a person,
// never an agent; for a period that has started, of the kind its
// frequency gives, once while a sign-off stands, with a conclusion of the
// list and a comment; a retired control is not signed off (T98d
// acceptance).
func TestSignOffRefusals(t *testing.T) {
	e := setup(t)
	id, _ := e.record(t, "PAY-01", "Payments")
	path := "/v1/controls/" + id + "/sign-offs"
	e.Must(201, "POST", path, signOffOf(month(t, -1), "effective", "Seen."), "")
	for _, c := range []struct {
		name, body  string
		status      int
		code, field string
	}{
		{"for next month", signOffOf(month(t, 1), "effective", "Seen."), 422, "grc.sign_off_period_in_future", "period"},
		{"for a quarter", signOffOf("2025-Q1", "effective", "Seen."), 422, "grc.sign_off_period_mismatch", "period"},
		{"with an unknown conclusion", signOffOf(month(t, 0), "mostly", "Seen."), 422, "request.validation_failed", "conclusion"},
		{"with a comment of white space", signOffOf(month(t, 0), "effective", "  "), 422, "request.validation_failed", "comment"},
		{"for a period in no form", signOffOf("2026-13", "effective", "Seen."), 400, "request.invalid_body", ""},
		{"a second time while one stands", signOffOf(month(t, -1), "not_effective", "Seen again."), 409, "grc.control_signed_off", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := e.in(t).Problem(c.status, c.code, "POST", path, c.body, "")
			if c.field == "" {
				return
			}
			errs := objects(t, m, "errors")
			if len(errs) == 0 || errs[0]["field"] != c.field {
				t.Errorf("field: got %v, want %s", errs, c.field)
			}
		})
	}
	t.Run("by another person", func(t *testing.T) {
		e.As(e.carla).In(t).Problem(403, "grc.not_control_owner", "POST", path, signOffOf(month(t, 0), "effective", "Seen."), "")
	})
	t.Run("by an agent", func(t *testing.T) {
		e.As(e.Tenant.Agent).In(t).Problem(403, "identity.agent_not_allowed", "POST", path, signOffOf(month(t, 0), "effective", "Seen."), "")
	})
	e.Problem(404, "request.not_found", "POST", "/v1/controls/"+uuid.Must(uuid.NewV7()).String()+"/sign-offs",
		signOffOf(month(t, 0), "effective", "Seen."), "")
	page, _ := e.Must(200, "GET", path, "", "")
	if got := column(objects(t, page, "items"), "period"); got != month(t, -1) {
		t.Errorf("the sign-offs after the refusals: got %q, want %s alone", got, month(t, -1))
	}
	retired, tag := e.record(t, "PAY-02", "Payments")
	e.Must(200, "POST", "/v1/controls/"+retired+":retire", "", tag)
	e.Problem(409, "grc.control_retired", "POST", "/v1/controls/"+retired+"/sign-offs", signOffOf(month(t, 0), "effective", "Seen."), "")
	t.Run("a period in no form, past the contract", func(t *testing.T) {
		err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			_, err := grc.RecordSignOff(ctx, uuid.MustParse(id), grc.NewSignOff{Period: "26-11", Conclusion: "effective", Comment: "Seen."})
			return err
		})
		if p := problem.From(err); p.Code != "request.validation_failed" {
			t.Errorf("got %v, want request.validation_failed", p)
		}
	})
}

// TestSignOffPermission: signing a control off and withdrawing a
// sign-off take grc.control.sign_off (T98e acceptance; product owner,
// 2026-12-01). The owner holding the library's write without it is
// refused both, naming the permission, and nothing changes; the owner
// holding it without the write signs and withdraws; it is necessary, not
// sufficient: another person holding it is refused as before, and so is
// an agent, since a sign-off is a person's statement; a
// segregation-of-duties rule on it bars the owner.
func TestSignOffPermission(t *testing.T) {
	e := setup(t)
	id, tag := e.record(t, "PAY-01", "Payments")
	path := "/v1/controls/" + id + "/sign-offs"
	s, sTag := e.Must(201, "POST", path, signOffOf(month(t, -1), "effective", "Seen."), "")
	withdraw := path + "/" + apitest.String(t, s, "id") + ":withdraw"
	e.Tenant.Revoke(t, "grc.control.sign_off", e.Tenant.Human)
	for _, c := range []struct{ name, path, body, ifMatch string }{
		{"to sign", path, signOffOf(month(t, 0), "effective", "Seen."), ""},
		{"to withdraw", withdraw, withdrawalOf("Too early."), sTag},
	} {
		t.Run("the owner with the write alone, "+c.name, func(t *testing.T) {
			m := e.in(t).Problem(403, "identity.permission_missing", "POST", c.path, c.body, c.ifMatch)
			if detail, _ := m["detail"].(string); !strings.Contains(detail, "grc.control.sign_off") {
				t.Errorf("detail: got %q, want it to name grc.control.sign_off", detail)
			}
		})
	}
	page, _ := e.Must(200, "GET", path, "", "")
	if got := column(objects(t, page, "items"), "status"); got != "signed" {
		t.Errorf("the sign-offs after the refusals: got %q, want the one signed alone", got)
	}
	e.Tenant.Grant(t, "grc.control.sign_off", e.Tenant.Human)
	e.Tenant.Revoke(t, "grc.control.write", e.Tenant.Human)
	e.Problem(403, "identity.permission_missing", "POST", "/v1/controls/"+id+":retire", "", tag)
	e.Must(201, "POST", path, signOffOf(month(t, 0), "effective", "Seen."), "")
	e.Must(200, "POST", withdraw, withdrawalOf("Too early."), sTag)
	t.Run("another person holding it", func(t *testing.T) {
		e.As(e.carla).In(t).Problem(403, "grc.not_control_owner", "POST", path, signOffOf(month(t, -2), "effective", "Seen."), "")
	})
	t.Run("an agent holding it", func(t *testing.T) {
		// The agent rule is judged before any permission (authz), so the
		// grant changes nothing: it shows that holding the permission
		// never opens the operation to an agent.
		e.Tenant.Grant(t, "grc.control.sign_off", e.Tenant.Agent)
		e.As(e.Tenant.Agent).In(t).Problem(403, "identity.agent_not_allowed", "POST", path, signOffOf(month(t, -2), "effective", "Seen."), "")
	})
	t.Run("the owner barred by a rule on it", func(t *testing.T) {
		// As 000555's copy of a rule on the write bars the owner holding
		// both permissions of the pair.
		pgtest.Exec(t, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), 'grc.control.sign_off', 'grc.control.test', 'Owners apart from testers', current_date, $2)`,
			e.Tenant.ID, e.Tenant.Human.ID)
		e.in(t).Problem(403, "identity.sod_conflict", "POST", path, signOffOf(month(t, -2), "effective", "Seen."), "")
	})
}

// TestWithdrawSignOff: the owner withdraws a sign-off at its version
// with a reason; it is kept as withdrawn with who and when, the period
// is unsigned and is signed off again; the list shows both, the latest
// period first; the audit records and ControlChanged never carry the
// reason (T98d acceptance).
func TestWithdrawSignOff(t *testing.T) {
	e := setup(t)
	id, _ := e.record(t, "PAY-01", "Payments")
	path := "/v1/controls/" + id
	first, tag := e.Must(201, "POST", path+"/sign-offs", signOffOf(month(t, 0), "effective", "Seen."), "")
	s := apitest.String(t, first, "id")
	withdraw := path + "/sign-offs/" + s + ":withdraw"
	const reason = "Run PR-14 released by its proposer was found later."
	e.Problem(412, "request.version_mismatch", "POST", withdraw, withdrawalOf(reason), `"2"`)
	e.Blank("reason", "POST", withdraw, withdrawalOf(" "), tag)
	e.As(e.carla).Problem(403, "grc.not_control_owner", "POST", withdraw, withdrawalOf(reason), tag)
	e.As(e.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", withdraw, withdrawalOf(reason), tag)
	got, after := e.Must(200, "POST", withdraw, withdrawalOf(reason), tag)
	if after != `"2"` {
		t.Errorf("the withdrawn sign-off's ETag: got %s, want \"2\"", after)
	}
	wantFields(t, got, map[string]any{"id": s, "status": "withdrawn", "withdrawal_reason": reason, "withdrawn_by": e.Tenant.Human.ID.String(),
		"withdrawn_by_name": "human", "version": float64(2), "comment": "Seen."})
	if got["withdrawn_at"] == nil {
		t.Error("withdrawn_at: got none, want when it was withdrawn")
	}
	e.Problem(409, "grc.sign_off_withdrawn", "POST", withdraw, withdrawalOf(reason), after)
	read, _ := e.Must(200, "GET", path, "", "")
	wantFields(t, read, map[string]any{"current_period_signed_off": false})
	if _, ok := read["last_sign_off"]; ok {
		t.Errorf("last_sign_off after the withdrawal: got %v, want none", read["last_sign_off"])
	}
	second, _ := e.Must(201, "POST", path+"/sign-offs", signOffOf(month(t, 0), "effective_with_exceptions", "PR-14 seen."), "")
	earlier, _ := e.Must(201, "POST", path+"/sign-offs", signOffOf(month(t, -2), "not_effective", "Not run."), "")
	read, _ = e.Must(200, "GET", path, "", "")
	if got := apitest.Object(t, read, "last_sign_off")["id"]; got != second["id"] {
		t.Errorf("the latest sign-off after one of an earlier period: got %v, want %v", got, second["id"])
	}
	page, _ := e.Must(200, "GET", path+"/sign-offs", "", "")
	ids := []any{second["id"], s, earlier["id"]}
	if got, want := column(objects(t, page, "items"), "id"), strings.Trim(fmt.Sprint(ids), "[]"); got != want {
		t.Errorf("the sign-offs, the latest period first: got %s, want %s", got, want)
	}
	page, _ = e.Must(200, "GET", path+"/sign-offs?status=withdrawn", "", "")
	wantFields(t, objects(t, page, "items")[0], map[string]any{"id": s, "withdrawn_by_name": "human", "withdrawal_reason": reason})
	page, _ = e.Must(200, "GET", path+"/sign-offs?page_size=2&order_by=period_start%20asc", "", "")
	if got := column(objects(t, page, "items"), "period"); got != month(t, -2)+" "+month(t, 0) {
		t.Errorf("the first page, the earliest first: got %s", got)
	}
	e.Problem(400, "request.invalid_order_by", "GET", path+"/sign-offs?order_by=conclusion", "", "")
	e.Problem(404, "request.not_found", "GET", "/v1/controls/"+uuid.Must(uuid.NewV7()).String()+"/sign-offs", "", "")
	wantAudit := fmt.Sprintf(`grc.control.withdraw_sign_off {"code": "PAY-01", "period": %q, "conclusion": "effective", "sign_off_id": %q}`, month(t, 0), s)
	if a := e.audited(t, id); len(a) != 5 || a[2] != wantAudit {
		t.Errorf("audit: got %v, want %s third", a, wantAudit)
	}
	events := e.changed(t)
	wantFields(t, events[2], map[string]any{"change": "sign_off_withdrawn"})
	wantFields(t, apitest.Object(t, events[2], "sign_off"), map[string]any{"sign_off_id": s, "status": "withdrawn"})
	apitest.NeverPublished(t, e.Tenant, "grc", "PR-14")
}

// TestWithdrawalByTheOwnerNow: a sign-off is withdrawn by the person the
// control names as its owner now, not by its signer once the owner
// changed; one of another control is not found, and a retired control's
// sign-offs stay.
func TestWithdrawalByTheOwnerNow(t *testing.T) {
	e := setup(t)
	id, tag := e.record(t, "PAY-01", "Payments")
	path := "/v1/controls/" + id
	s, sTag := e.Must(201, "POST", path+"/sign-offs", signOffOf(month(t, 0), "effective", "Seen."), "")
	withdraw := path + "/sign-offs/" + apitest.String(t, s, "id") + ":withdraw"
	other, _ := e.record(t, "PAY-02", "Payments")
	e.Problem(404, "request.not_found", "POST", "/v1/controls/"+other+"/sign-offs/"+apitest.String(t, s, "id")+":withdraw", withdrawalOf("x"), sTag)
	_, tag = e.Must(200, "PATCH", path, fmt.Sprintf(`{"owner_id": %q}`, e.carla.ID), tag)
	e.Problem(403, "grc.not_control_owner", "POST", withdraw, withdrawalOf("Not mine to keep."), sTag)
	carla := e.As(e.carla)
	carla.Problem(409, "grc.control_signed_off", "POST", path+"/sign-offs", signOffOf(month(t, 0), "not_effective", "Seen."), "")
	carla.Must(200, "POST", withdraw, withdrawalOf("The new owner signs it off herself."), sTag)
	again, againTag := carla.Must(201, "POST", path+"/sign-offs", signOffOf(month(t, 0), "not_effective", "Seen."), "")
	wantFields(t, again, map[string]any{"signed_by_name": "Carla Controller"})
	e.Must(200, "POST", path+":retire", "", tag)
	carla.Problem(409, "grc.control_retired", "POST", path+"/sign-offs/"+apitest.String(t, again, "id")+":withdraw", withdrawalOf("x"), againTag)
}

// TestLibraryBySignOff: the library is filtered by whether a sign-off
// stands for the control's current period; a sign-off of an earlier
// period, or a withdrawn one, does not count.
func TestLibraryBySignOff(t *testing.T) {
	e := setup(t)
	signed, _ := e.record(t, "PAY-01", "Payments")
	earlier, _ := e.record(t, "PAY-02", "Payments")
	withdrawn, _ := e.record(t, "PAY-03", "Payments")
	e.Must(201, "POST", "/v1/controls/"+signed+"/sign-offs", signOffOf(month(t, 0), "effective", "Seen."), "")
	e.Must(201, "POST", "/v1/controls/"+earlier+"/sign-offs", signOffOf(month(t, -1), "effective", "Seen."), "")
	s, tag := e.Must(201, "POST", "/v1/controls/"+withdrawn+"/sign-offs", signOffOf(month(t, 0), "effective", "Seen."), "")
	e.Must(200, "POST", "/v1/controls/"+withdrawn+"/sign-offs/"+apitest.String(t, s, "id")+":withdraw", withdrawalOf("Too early."), tag)
	for _, c := range []struct{ query, want string }{
		{"?current_period_signed_off=true", "PAY-01"},
		{"?current_period_signed_off=false", "PAY-02 PAY-03"},
		{"", "PAY-01 PAY-02 PAY-03"},
	} {
		page, _ := e.Must(200, "GET", "/v1/controls"+c.query, "", "")
		if got := column(objects(t, page, "items"), "code"); got != c.want {
			t.Errorf("the library %s: got %q, want %q", c.query, got, c.want)
		}
	}
	page, _ := e.Must(200, "GET", "/v1/controls?current_period_signed_off=false&page_size=1", "", "")
	next := apitest.String(t, page, "next_page_token")
	page, _ = e.Must(200, "GET", "/v1/controls?current_period_signed_off=false&page_size=1&page_token="+next, "", "")
	if got := column(objects(t, page, "items"), "code"); got != "PAY-03" {
		t.Errorf("the second page of the unsigned: got %q, want PAY-03", got)
	}
	e.Problem(400, "request.invalid_page_token", "GET", "/v1/controls?current_period_signed_off=true&page_size=1&page_token="+next, "", "")
	m := e.matrix(t, "?process=Payments")
	rows := objects(t, m, "items")
	if got := apitest.Object(t, rows[0], "control")["current_period_signed_off"]; got != true {
		t.Errorf("the matrix's PAY-01: current_period_signed_off %v, want true", got)
	}
}

// TestSignOffWaitsForARetirement: a sign-off locks the control as a
// retirement does, so one waits for the other and then sees the control
// retired.
func TestSignOffWaitsForARetirement(t *testing.T) {
	e := setup(t)
	control, _ := e.record(t, "PAY-01", "Payments")
	ctx := context.Background()
	tx, err := pgtest.Admin(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) }) // committed by the test; a failed test releases it here
	var holder int32
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE grc.control SET status = 'retired', version = version + 1 WHERE id = $1`, control); err != nil {
		t.Fatal(err)
	}
	pid, done := apitest.Started(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := grc.RecordSignOff(ctx, uuid.MustParse(control), grc.NewSignOff{Period: month(t, 0), Conclusion: "effective", Comment: "Seen."})
		return err
	})
	signer := <-pid
	apitest.WaitBlocked(t, signer, holder, done, "the sign-off")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if p := problem.From(<-done); p.Code != "grc.control_retired" {
		t.Errorf("the sign-off after the retirement: got %v, want grc.control_retired", p)
	}
}
