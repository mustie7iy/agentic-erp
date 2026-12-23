package collections_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/collections"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/egress"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets/vaulttest"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient"
	"github.com/mustie7iy/agentic-erp/internal/platform/smtpclient/smtptest"
)

const mailPassword = "s3cret"

// mailed is a tenant with dunning letters, the mail server's stand-in
// connected as its active email connector, a confirmed run of Northwind
// (written to in German) and Southwind, and Northwind's dunning address.
type mailed struct {
	env
	smtp      *smtptest.Server
	ref       string
	connector uuid.UUID
	run       string
	runTag    string
}

// refusing refuses recipients at refused.example for good, at
// later.example for now.
func refusing(to string) int {
	switch {
	case strings.HasSuffix(to, "@refused.example"):
		return 550
	case strings.HasSuffix(to, "@later.example"):
		return 451
	}
	return 0
}

func setupMailed(t *testing.T) mailed {
	t.Helper()
	m := mailed{env: setupWith(t, lettered)}
	m.story(t)
	pgtest.Exec(t, `UPDATE partner.business_partner SET language = 'de', version = version + 1 WHERE tenant_id = $1 AND id = $2`, m.Tenant.ID, m.north)
	m.smtp = smtptest.NewServer(t, smtptest.Config{Username: "dunning@acme.example", Password: mailPassword, Refuse: refusing})
	host, port, _ := strings.Cut(m.smtp.Addr, ":")
	m.ref = vaulttest.TenantRef(m.Tenant.ID, "smtp")
	m.connector = uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, secret_ref, status, created_by, updated_by)
		VALUES ($1, $2, 'email', 'Acme mail', jsonb_build_object('host', $3::text, 'port', $4::int, 'security', 'starttls',
			'username', 'dunning@acme.example', 'from_address', 'dunning@acme.example', 'from_name', 'Acme GmbH'), $5, 'active', $6, $6)`,
		m.Tenant.ID, m.connector, host, port, m.ref, m.Tenant.Human.ID)
	started, tag := m.Must(201, "POST", "/v1/dunning-runs", run(m.DE, keyDate), "")
	m.run = apitest.String(t, started, "id")
	m.runTag = fmt.Sprintf(`"%v"`, m.confirm(t, m.run, tag)["version"])
	m.address(t, m.north, "ap@northwind.example")
	return m
}

// address adds the customer's dunning address and returns its id and tag.
func (m mailed) address(t *testing.T, customer uuid.UUID, email string) (string, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"legal_entity_id": m.DE, "customer_id": customer, "email": email}) // plain values: they marshal
	r, tag := m.Must(201, "POST", "/v1/dunning-recipients", string(body), "")
	return apitest.String(t, r, "id"), tag
}

// mailer is the mailer as the server wires it, dialling the stand-in with
// the tenant's password, at now; other tenants' e-mails are put out of
// its way.
func (m mailed) mailer(t *testing.T, now func() time.Time) *collections.Mailer {
	t.Helper()
	pgtest.Exec(t, `UPDATE collections.dunning_email SET status = 'failed', attempts = greatest(attempts, 1), next_attempt_at = NULL,
		last_error = 'test.out_of_the_way', version = version + 1 WHERE status = 'pending' AND tenant_id <> $1`, m.Tenant.ID)
	x := app.DunningMailer(app.Config{Secrets: vaulttest.Refs{m.ref: mailPassword}, SMTPControl: egress.LoopbackDialForTests, SMTPRoots: m.smtp.Pool, Now: now})
	x.Pool, x.AppRole, x.WorkerRole, x.Log = pgtest.Pool(t), "erp_app", "erp_worker", slog.New(slog.DiscardHandler)
	return x
}

// send sends the run, wants it to have answered want (queued, requeued,
// pending, sent, failed, no_address) and returns its e-mails by customer
// number; want "": whatever it answered.
func (m mailed) send(t *testing.T, want string) map[string]map[string]any {
	t.Helper()
	got, _ := m.Must(200, "POST", "/v1/dunning-runs/"+m.run+":send", "", m.runTag)
	counts := fmt.Sprintf("%v %v %v %v %v %v", got["queued"], got["requeued"], got["pending"], got["sent"], got["failed"], got["no_address"])
	if want != "" && counts != want || got["dunning_run_id"] != m.run || got["withdrawn"] != float64(0) {
		t.Errorf("send: got %v, want queued, requeued, pending, sent, failed, no_address %s", got, want)
	}
	return m.emails(t)
}

// emails are the run's e-mails by customer number.
func (m mailed) emails(t *testing.T) map[string]map[string]any {
	t.Helper()
	list, _ := m.Must(200, "GET", "/v1/dunning-runs/"+m.run+"/emails", "", "")
	return byNumber(t, list)
}

func byNumber(t *testing.T, list map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, it := range objects(t, list, "items") {
		out[apitest.String(t, it, "customer_number")] = it
	}
	return out
}

// sendOnce runs the mailer once at now and wants n e-mails handled.
func (m mailed) sendOnce(t *testing.T, now time.Time, n int) {
	t.Helper()
	got, err := m.mailer(t, func() time.Time { return now }).SendOnce(context.Background())
	if err != nil || got != n {
		t.Fatalf("mailer at %s: got %d, %v, want %d, nil", now, got, err, n)
	}
}

// actions are the tenant's audit actions on dunning e-mails, in order.
func (m mailed) actions(t *testing.T) string {
	t.Helper()
	var actions *string
	pgtest.Scan(t, `SELECT string_agg(action, ' ' ORDER BY seq) FROM audit.audit_event WHERE tenant_id = $1 AND object_type = 'collections.dunning_email'`,
		[]any{m.Tenant.ID}, &actions)
	if actions == nil {
		return ""
	}
	return *actions
}

// at reads a time the API wrote.
func at(t *testing.T, v any) time.Time {
	t.Helper()
	s, _ := v.(string) // absent: "", refused below
	got, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Errorf("time %v: %v", v, err)
	}
	return got
}

// soon is a moment past every e-mail queued so far.
func soon() time.Time { return time.Now().UTC().Add(time.Minute).Truncate(time.Second) }

// TestSendDunningRun (V071 slice 2): sending a confirmed run queues an
// e-mail per notice whose customer has an address, the letter as
// getDunningLetter writes it, and lists the others without an address;
// the mailer submits it over STARTTLS, signed in with the tenant's
// password, from the connector's address, and records it sent; sending
// again queues nothing more; each step is audited without the address.
func TestSendDunningRun(t *testing.T) {
	m := setupMailed(t)
	queued := m.send(t, "1 0 1 0 0 1")
	if got := queued["BP70000002"]; got["status"] != "pending" || got["recipient"] != "ap@northwind.example" || got["language"] != "de" ||
		got["attempts"] != float64(0) || got["level"] != float64(1) {
		t.Errorf("Northwind after the send: got %v, want pending to ap@northwind.example in de, no attempt", got)
	}
	if got := queued["BP70000001"]; got["status"] != "no_address" || got["id"] != nil || got["recipient"] != nil {
		t.Errorf("Southwind after the send: got %v, want no_address, no e-mail", got)
	}
	now := soon()
	m.sendOnce(t, now, 1)
	north := m.emails(t)["BP70000002"]
	if north["status"] != "sent" || north["attempts"] != float64(1) || !at(t, north["sent_at"]).Equal(now) || north["next_attempt_at"] != nil {
		t.Errorf("Northwind's e-mail: got %v, want sent after 1 attempt at %s", north, now.Format(time.RFC3339))
	}
	letter := m.letterOf(t, m.run, m.north)
	msgs := m.smtp.Messages()
	if len(msgs) != 1 || msgs[0].To != "ap@northwind.example" || msgs[0].From != "dunning@acme.example" {
		t.Fatalf("messages taken: got %+v, want one from dunning@acme.example to ap@northwind.example", msgs)
	}
	data := string(msgs[0].Data)
	for _, want := range []string{"Message-ID: <" + apitest.String(t, north, "id") + "@acme.example>", "Subject: Mahnung 1\n",
		`From: "Acme GmbH" <dunning@acme.example>`, "To: <ap@northwind.example>", "Content-Type: text/plain; charset=utf-8",
		"Sehr geehrte Damen und Herren von Northwind Traders,"} {
		if !strings.Contains(data, want) {
			t.Errorf("message: got %q, want it to hold %q (the letter %q)", data, want, letter["body"])
		}
	}
	again := m.send(t, "0 0 0 1 0 1")
	page, _ := m.Must(200, "GET", "/v1/dunning-runs/"+m.run+"/emails?page_size=1", "", "")
	next := apitest.String(t, page, "next_page_token")
	rest, _ := m.Must(200, "GET", "/v1/dunning-runs/"+m.run+"/emails?page_size=1&page_token="+url.QueryEscape(next), "", "")
	if got := apitest.String(t, objects(t, page, "items")[0], "customer_number") + " " + apitest.String(t, objects(t, rest, "items")[0], "customer_number"); got != "BP70000001 BP70000002" {
		t.Errorf("two pages of one: got %s, want BP70000001 BP70000002", got)
	}
	if rest["next_page_token"] != nil {
		t.Errorf("the last page's token: got %v, want none", rest["next_page_token"])
	}
	for query, want := range map[string]string{"status=sent": "BP70000002", "status=no_address": "BP70000001", "status=failed": "",
		"customer_id=" + m.north.String(): "BP70000002", "level=1": "BP70000001 BP70000002", "level=2": ""} {
		got, _ := m.Must(200, "GET", "/v1/dunning-runs/"+m.run+"/emails?"+query, "", "")
		var numbers []string
		for _, it := range objects(t, got, "items") {
			numbers = append(numbers, apitest.String(t, it, "customer_number"))
		}
		if strings.Join(numbers, " ") != want {
			t.Errorf("e-mails with %s: got %v, want %s", query, numbers, want)
		}
	}
	m.Problem(400, "request.invalid_page_token", "GET", "/v1/dunning-runs/"+m.run+"/emails?page_token=nope", "", "")
	if len(again) != 2 || again["BP70000002"]["status"] != "sent" {
		t.Errorf("e-mails after a second send: got %v, want the 2 notices, Northwind's sent", again)
	}
	m.sendOnce(t, soon(), 0)
	if got := m.actions(t); got != "collections.dunning_email.queue collections.dunning_email.send" {
		t.Errorf("audit records: got %q, want the queue and the send", got)
	}
	var leaked int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND detail::text LIKE '%@%'`, []any{m.Tenant.ID}, &leaked)
	if leaked != 0 {
		t.Errorf("audit records naming an address: got %d, want 0", leaked)
	}
}

// TestSendDunningRunRefused (V071): only a confirmed run is sent, and only
// with an active mail server whose settings read; a run of a company the
// caller cannot act in is not found.
func TestSendDunningRunRefused(t *testing.T) {
	m := setupMailed(t)
	proposed, ptag := m.Must(201, "POST", "/v1/dunning-runs", run(m.DE, "2026-07-31"), "")
	m.Problem(409, "collections.invalid_status", "POST", "/v1/dunning-runs/"+apitest.String(t, proposed, "id")+":send", "", ptag)
	m.Problem(412, "request.version_mismatch", "POST", "/v1/dunning-runs/"+m.run+":send", "", `"1"`)
	m.Problem(428, "request.precondition_required", "POST", "/v1/dunning-runs/"+m.run+":send", "", "")
	m.Problem(404, "request.not_found", "POST", "/v1/dunning-runs/"+uuid.NewString()+":send", "", `"1"`)
	m.Problem(404, "request.not_found", "GET", "/v1/dunning-runs/"+uuid.NewString()+"/emails", "", "")
	pgtest.Exec(t, `UPDATE integration.connector SET settings = '{"host": "x"}', version = version + 1 WHERE tenant_id = $1 AND id = $2`, m.Tenant.ID, m.connector)
	m.Problem(422, "integration.invalid_settings", "POST", "/v1/dunning-runs/"+m.run+":send", "", m.runTag)
	pgtest.Exec(t, `UPDATE integration.connector SET status = 'disabled', version = version + 1 WHERE tenant_id = $1 AND id = $2`, m.Tenant.ID, m.connector)
	m.Problem(409, "collections.no_mail_server", "POST", "/v1/dunning-runs/"+m.run+":send", "", m.runTag)
	if got := m.emails(t)["BP70000002"]["status"]; got != "no_address" {
		t.Errorf("Northwind's notice after the refusals: got %v, want no e-mail queued", got)
	}
}

// TestDunningMailOutcomes (V071): the server's refusal (550) fails an
// e-mail at once; a temporary one (451) is tried again after the backoff,
// and the sixth attempt's failure fails it; a failed e-mail is queued
// again, to the customer's address as it is then, by sending the run
// again; each outcome is audited.
func TestDunningMailOutcomes(t *testing.T) {
	m := setupMailed(t)
	id, tag := m.address(t, m.south, "ap@later.example")
	pgtest.Exec(t, `UPDATE collections.dunning_recipient SET email = 'ap@refused.example', version = version + 1 WHERE tenant_id = $1 AND customer_id = $2`,
		m.Tenant.ID, m.north)
	m.send(t, "2 0 2 0 0 0")
	m.send(t, "0 0 2 0 0 0") // both queued already: nothing to queue
	var log bytes.Buffer
	now := soon()
	x := m.mailer(t, func() time.Time { return now })
	x.Log = slog.New(slog.NewTextHandler(&log, nil))
	if n, err := x.SendOnce(context.Background()); err != nil || n != 2 {
		t.Fatalf("first round: got %d, %v, want 2", n, err)
	}
	got := m.emails(t)
	if n := got["BP70000002"]; n["status"] != "failed" || n["last_error"] != "collections.mail_refused" || n["attempts"] != float64(1) {
		t.Errorf("Northwind refused: got %v, want failed, collections.mail_refused, 1 attempt", n)
	}
	if s := got["BP70000001"]; s["status"] != "pending" || s["last_error"] != "collections.mail_deferred" || s["attempts"] != float64(1) ||
		!at(t, s["next_attempt_at"]).Equal(now.Add(time.Minute)) {
		t.Errorf("Southwind deferred: got %v, want pending after 1 attempt, collections.mail_deferred, next a minute later", s)
	}
	if !strings.Contains(log.String(), "collections.mail_deferred") {
		t.Errorf("log: got %q, want the failed attempt reported", log.String())
	}
	for _, wait := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour} {
		now = now.Add(wait)
		m.sendOnce(t, now, 1)
	}
	if s := m.emails(t)["BP70000001"]; s["status"] != "failed" || s["attempts"] != float64(6) || s["last_error"] != "collections.mail_deferred" {
		t.Errorf("Southwind after six attempts: got %v, want failed after 6, collections.mail_deferred", s)
	}
	m.Must(200, "PATCH", "/v1/dunning-recipients/"+id, `{"email": "ap@southwind.example"}`, tag)
	requeued := m.send(t, "0 2 2 0 0 0")
	if s := requeued["BP70000001"]; s["status"] != "pending" || s["attempts"] != float64(0) || s["recipient"] != "ap@southwind.example" || s["last_error"] != nil {
		t.Errorf("Southwind sent again: got %v, want pending from no attempt to ap@southwind.example", s)
	}
	m.sendOnce(t, soon(), 2)
	if s := m.emails(t)["BP70000001"]; s["status"] != "sent" {
		t.Errorf("Southwind at its new address: got %v, want sent", s)
	}
	if n := m.emails(t)["BP70000002"]; n["status"] != "failed" {
		t.Errorf("Northwind, still at the refused address: got %v, want failed again", n)
	}
	counts := map[string]int{}
	for _, a := range strings.Fields(m.actions(t)) {
		counts[strings.TrimPrefix(a, "collections.dunning_email.")]++
	}
	if want := map[string]int{"queue": 2, "retry": 5, "fail": 3, "requeue": 2, "send": 1}; !maps.Equal(counts, want) {
		t.Errorf("audit records: got %v, want %v", counts, want)
	}
}

// TestDunningMailSettled (V071): an e-mail of a run cancelled before it
// went is withdrawn; one whose last claim lapsed is failed as of unknown
// outcome; no mail server, credentials that do not resolve, a server
// offering no STARTTLS or none listening are failed attempts tried again;
// a claim taken over while its send ran records nothing.
func TestDunningMailSettled(t *testing.T) {
	m := setupMailed(t)
	m.send(t, "1 0 1 0 0 1")
	northID := apitest.String(t, m.emails(t)["BP70000002"], "id")
	due := func(attempts int) {
		pgtest.Exec(t, `UPDATE collections.dunning_email SET status = 'pending', attempts = $2, next_attempt_at = now() - interval '1 second', last_error = NULL,
			version = version + 1 WHERE id = $1`, northID, attempts)
	}
	state := func() (string, int, string) {
		var status, code string
		var attempts int
		pgtest.Scan(t, `SELECT status, attempts, coalesce(last_error, '') FROM collections.dunning_email WHERE id = $1`, []any{northID}, &status, &attempts, &code)
		return status, attempts, code
	}
	check := func(name, wantStatus string, wantAttempts int, wantCode string) {
		t.Helper()
		if s, n, c := state(); s != wantStatus || n != wantAttempts || c != wantCode {
			t.Errorf("%s: got %s after %d, %q, want %s after %d, %q", name, s, n, c, wantStatus, wantAttempts, wantCode)
		}
	}
	due(6)
	m.sendOnce(t, soon(), 1)
	check("the last claim lapsed", "failed", 6, "collections.mail_outcome_unknown")

	pgtest.Exec(t, `UPDATE integration.connector SET status = 'disabled', version = version + 1 WHERE id = $1`, m.connector)
	due(0)
	m.sendOnce(t, soon(), 1)
	check("no mail server", "pending", 1, "collections.no_mail_server")
	pgtest.Exec(t, `UPDATE integration.connector SET status = 'active', settings = settings - 'host', version = version + 1 WHERE id = $1`, m.connector)
	due(0)
	m.sendOnce(t, soon(), 1)
	check("settings that no longer read", "pending", 1, "integration.invalid_settings")
	pgtest.Exec(t, `UPDATE integration.connector SET settings = settings || jsonb_build_object('host', '127.0.0.1'), secret_ref = $2, version = version + 1 WHERE id = $1`,
		m.connector, vaulttest.TenantRef(m.Tenant.ID, "nothing"))
	due(0)
	m.sendOnce(t, soon(), 1)
	check("credentials that do not resolve", "pending", 1, "integration.secret_unavailable")
	pgtest.Exec(t, `UPDATE integration.connector SET secret_ref = $2, version = version + 1 WHERE id = $1`, m.connector, m.ref)

	insecure := smtptest.NewServer(t, smtptest.Config{Username: "dunning@acme.example", Password: mailPassword, NoStartTLS: true})
	_, port, _ := strings.Cut(insecure.Addr, ":")
	pgtest.Exec(t, `UPDATE integration.connector SET settings = settings || jsonb_build_object('port', $2::int), version = version + 1 WHERE id = $1`, m.connector, port)
	due(0)
	m.sendOnce(t, soon(), 1)
	check("no STARTTLS", "pending", 1, "collections.mail_insecure")
	insecure.Close()
	due(0)
	m.sendOnce(t, soon(), 1)
	check("none listening", "pending", 1, "collections.mail_unreachable")
	for name, tc := range map[string]struct {
		step, code string
	}{"the sign-in refused": {smtpclient.StepSignIn, "collections.mail_sign_in_refused"}, "the sender refused": {smtpclient.StepMailFrom, "collections.mail_sign_in_refused"},
		"the message refused": {"message", "collections.mail_refused"}} {
		due(0)
		y := m.mailer(t, soon)
		y.Send = func(context.Context, smtpclient.Server, smtpclient.Message) error {
			return &smtpclient.Error{Code: 535, Permanent: true, Step: tc.step, Msg: "5.7.8 refused for ap@northwind.example"}
		}
		if n, err := y.SendOnce(context.Background()); err != nil || n != 1 {
			t.Fatalf("%s: got %d, %v, want 1", name, n, err)
		}
		check(name, "failed", 1, tc.code)
	}
	_, port, _ = strings.Cut(m.smtp.Addr, ":")
	pgtest.Exec(t, `UPDATE integration.connector SET settings = settings || jsonb_build_object('port', $2::int), version = version + 1 WHERE id = $1`, m.connector, port)

	due(0)
	x := m.mailer(t, soon)
	x.Send = func(ctx context.Context, s smtpclient.Server, msg smtpclient.Message) error {
		pgtest.Exec(t, `UPDATE collections.dunning_email SET version = version + 1 WHERE id = $1`, northID)
		return nil
	}
	if n, err := x.SendOnce(context.Background()); err != nil || n != 1 {
		t.Fatalf("a claim taken over: got %d, %v, want 1", n, err)
	}
	check("a claim taken over", "pending", 1, "")

	due(0)
	m.cancel(t, m.run, m.runTag)
	m.sendOnce(t, soon(), 1)
	check("its run cancelled", "withdrawn", 0, "")
	if got := m.actions(t); !strings.HasSuffix(got, "collections.dunning_email.withdraw") || !strings.Contains(got, "collections.dunning_email.fail") {
		t.Errorf("audit records: got %q, want the failure and the withdrawal", got)
	}
}

// TestDunningRecipients (V071): a customer's dunning address per company
// is an address alone, added once and changed at the version read; the
// list is by customer number, of the companies the caller may act in.
func TestDunningRecipients(t *testing.T) {
	e := setup(t)
	body := func(customer uuid.UUID, email string) string {
		b, _ := json.Marshal(map[string]any{"legal_entity_id": e.DE, "customer_id": customer, "email": email}) // plain values: they marshal
		return string(b)
	}
	for name, email := range map[string]string{"a name with it": "Northwind <ap@northwind.example>", "no domain": "northwind", "two lines": "ap@a.example\r\nBcc: x@y.example",
		"a comment": "ap@northwind.example (AP)"} {
		t.Run(name, func(t *testing.T) {
			e.Problem(422, "collections.invalid_email", "POST", "/v1/dunning-recipients", body(e.north, email), "")
		})
	}
	e.Problem(400, "request.invalid_body", "POST", "/v1/dunning-recipients", body(e.north, strings.Repeat("a", 250)+"@b.example"), "")
	e.Problem(422, "request.reference_not_found", "POST", "/v1/dunning-recipients", body(uuid.New(), "ap@x.example"), "")
	e.Problem(422, "request.reference_not_found", "POST", "/v1/dunning-recipients", strings.Replace(body(e.north, "ap@x.example"), e.DE.String(), uuid.NewString(), 1), "")
	north, tag := e.Must(201, "POST", "/v1/dunning-recipients", body(e.north, "ap@northwind.example"), "")
	if north["customer_number"] != "BP70000002" || north["email"] != "ap@northwind.example" || north["version"] != float64(1) {
		t.Errorf("Northwind's address: got %v", north)
	}
	e.Problem(409, "collections.recipient_exists", "POST", "/v1/dunning-recipients", body(e.north, "other@northwind.example"), "")
	e.Must(201, "POST", "/v1/dunning-recipients", body(e.south, "ap@southwind.example"), "")
	id := apitest.String(t, north, "id")
	e.Problem(422, "collections.invalid_email", "PATCH", "/v1/dunning-recipients/"+id, `{"email": "xyz"}`, tag)
	same, sameTag := e.Must(200, "PATCH", "/v1/dunning-recipients/"+id, `{"email": "ap@northwind.example"}`, tag)
	if same["version"] != float64(1) || sameTag != tag {
		t.Errorf("the same address: got version %v, tag %s, want unchanged", same["version"], sameTag)
	}
	changed, _ := e.Must(200, "PATCH", "/v1/dunning-recipients/"+id, `{"email": "dunning@northwind.example"}`, tag)
	if changed["email"] != "dunning@northwind.example" || changed["version"] != float64(2) {
		t.Errorf("changed: got %v, want the new address at version 2", changed)
	}
	e.Problem(412, "request.version_mismatch", "PATCH", "/v1/dunning-recipients/"+id, `{"email": "x@northwind.example"}`, tag)
	e.Problem(404, "request.not_found", "PATCH", "/v1/dunning-recipients/"+uuid.NewString(), `{"email": "x@northwind.example"}`, tag)
	page, _ := e.Must(200, "GET", "/v1/dunning-recipients?page_size=1", "", "")
	items := objects(t, page, "items")
	if len(items) != 1 || items[0]["customer_number"] != "BP70000001" || page["next_page_token"] == nil {
		t.Errorf("the first page: got %v, want Southwind's, then more", page)
	}
	next, _ := e.Must(200, "GET", "/v1/dunning-recipients?page_size=1&page_token="+page["next_page_token"].(string), "", "")
	if items := objects(t, next, "items"); len(items) != 1 || items[0]["customer_number"] != "BP70000002" {
		t.Errorf("the second page: got %v, want Northwind's", next)
	}
	for q, want := range map[string]int{"customer_id=" + e.north.String(): 1, "legal_entity_id=" + e.US.String(): 0, "legal_entity_id=" + e.DE.String(): 2} {
		got, _ := e.Must(200, "GET", "/v1/dunning-recipients?"+q, "", "")
		if n := len(objects(t, got, "items")); n != want {
			t.Errorf("addresses with %s: got %d, want %d", q, n, want)
		}
	}
	reader := e.Reader(t, "A reader of company 1000", e.US)
	got, _ := e.As(reader).In(t).Must(200, "GET", "/v1/dunning-recipients", "", "")
	if n := len(objects(t, got, "items")); n != 0 {
		t.Errorf("addresses a reader of company 1000 sees: got %d, want 0", n)
	}
	var leaked int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND object_type = 'collections.dunning_recipient' AND detail::text LIKE '%@%'`,
		[]any{e.Tenant.ID}, &leaked)
	if leaked != 0 {
		t.Errorf("audit records naming an address: got %d, want 0", leaked)
	}
}

// TestDunningMailDatabaseFailures: every statement of sending a run, the
// first time and again, of listing its e-mails and of keeping addresses
// failing in turn is reported; so is each of the mailer's, which sends,
// fails and withdraws once nothing fails; Run stops with its context.
func TestDunningMailDatabaseFailures(t *testing.T) {
	m := setupMailed(t)
	h := app.Collections(app.Config{Pages: endpoints(t).Pages})
	run := uuid.MustParse(m.run)
	southID, _ := m.address(t, m.south, "ap@refused.example")
	calls := map[string]func(ctx context.Context) error{
		"send": func(ctx context.Context) error {
			_, err := h.SendDunningRun(ctx, gen.SendDunningRunParams{ID: run, IfMatch: m.runTag})
			return err
		},
		"emails": func(ctx context.Context) error {
			_, err := h.ListDunningEmails(ctx, gen.ListDunningEmailsParams{ID: run})
			return err
		},
		"add address": func(ctx context.Context) error {
			_, err := h.CreateDunningRecipient(ctx, &gen.DunningRecipientCreate{LegalEntityID: m.DE, CustomerID: m.east, Email: "ap@eastwind.example"},
				gen.CreateDunningRecipientParams{})
			return err
		},
		"change address": func(ctx context.Context) error {
			_, err := h.UpdateDunningRecipient(ctx, &gen.DunningRecipientUpdate{Email: "x@refused.example"},
				gen.UpdateDunningRecipientParams{ID: uuid.MustParse(southID), IfMatch: `"1"`})
			return err
		},
		"addresses": func(ctx context.Context) error {
			_, err := h.ListDunningRecipients(ctx, gen.ListDunningRecipientsParams{})
			return err
		},
	}
	if err := m.inRequest(t, func(ctx context.Context) error {
		_, err := h.ListDunningRecipients(ctx, gen.ListDunningRecipientsParams{PageSize: gen.NewOptInt32(0)})
		return err
	}); err == nil {
		t.Error("addresses with a page size of 0: got nil error, want the page refused")
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, m.Tenant, m.Tenant.Human, name, call)
		})
	}
	m.send(t, "")
	pool := pgtest.Pool(t)
	failing := func(failAt int, count *int, commit bool) database.BeginFunc {
		return func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
			tx, err := pool.Begin(ctx, s)
			if err != nil || s.TenantID == uuid.Nil {
				return tx, err
			}
			return &pgtest.FailingTx{Tx: tx, FailAt: failAt, Count: count, FailCommit: commit}, nil
		}
	}
	status := func(number string) string { return apitest.String(t, m.emails(t)[number], "status") }
	until := func(t *testing.T, name string, reset func(), done func() bool) {
		t.Helper()
		for failAt := 0; failAt <= 200; failAt++ {
			reset()
			count := 0
			x := m.mailer(t, soon)
			x.Begin = failing(failAt, &count, failAt == 0)
			_, err := x.SendOnce(context.Background())
			if err != nil && !errors.Is(err, pgtest.ErrInjected) {
				t.Fatalf("%s, statement %d: got %v, want the injected failure", name, failAt, err)
			}
			if failAt > 0 && err == nil && count < failAt && done() {
				return
			}
		}
		t.Fatalf("%s: still failing after 200 statements", name)
	}
	due := func(number, recipient string) func() {
		return func() {
			// Pending to failed, then failed to pending from no attempt, the one
			// way its address may change (dunning_email_kept).
			pgtest.Exec(t, `UPDATE collections.dunning_email SET status = 'failed', attempts = greatest(attempts, 1), last_error = 'collections.mail_refused',
				next_attempt_at = NULL, version = version + 1 WHERE dunning_run_id = $1 AND customer_number = $2 AND status = 'pending'`, m.run, number)
			pgtest.Exec(t, `UPDATE collections.dunning_email SET status = 'pending', attempts = 0, next_attempt_at = now() - interval '1 second', last_error = NULL,
				recipient = $3, version = version + 1 WHERE dunning_run_id = $1 AND customer_number = $2 AND status = 'failed'`, m.run, number, recipient)
		}
	}
	until(t, "the send", due("BP70000002", "ap@northwind.example"), func() bool { return status("BP70000002") == "sent" })
	until(t, "the deferral", due("BP70000001", "ap@later.example"), func() bool {
		s := m.emails(t)["BP70000001"]
		return s["status"] == "pending" && s["last_error"] == "collections.mail_deferred"
	})
	until(t, "the refusal", due("BP70000001", "ap@refused.example"), func() bool { return status("BP70000001") == "failed" })
	apitest.EveryFailure(t, m.Tenant, m.Tenant.Human, "send again", func(ctx context.Context) error {
		pgtest.Exec(t, `UPDATE collections.dunning_email SET status = 'failed', attempts = greatest(attempts, 1), last_error = 'collections.mail_refused',
			next_attempt_at = NULL, version = version + 1 WHERE dunning_run_id = $1 AND customer_number = 'BP70000001' AND status = 'pending'`, m.run)
		_, err := h.SendDunningRun(ctx, gen.SendDunningRunParams{ID: run, IfMatch: m.runTag})
		return err
	})
	m.cancel(t, m.run, m.runTag)
	until(t, "the withdrawal", due("BP70000001", "ap@refused.example"), func() bool { return status("BP70000001") == "withdrawn" })
	t.Run("the worker role's read", func(t *testing.T) {
		x := m.mailer(t, soon)
		x.Begin = func(context.Context, database.Scope) (pgx.Tx, error) { return nil, pgtest.ErrInjected }
		if _, err := x.SendOnce(context.Background()); !errors.Is(err, pgtest.ErrInjected) {
			t.Errorf("send: got %v, want the injected failure", err)
		}
	})
	t.Run("run", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		m.mailer(t, soon).Run(ctx)
	})
}
