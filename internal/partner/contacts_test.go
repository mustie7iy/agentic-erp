package partner_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

const dana = `{"name": "Dana Ortiz", "function": "Accounts payable clerk", "department": "Finance", "email": "dana@lakeshore.example", "phone": "+1 416 555 0142"}`

// contactsOf is the path of the partner's contact persons.
func contactsOf(p map[string]any) string {
	return "/v1/business-partners/" + id(p) + "/contact-persons"
}

// activeCustomer creates a customer without company data and applies its
// create change.
func (e env) activeCustomer(t *testing.T, name string) map[string]any {
	t.Helper()
	p, c := e.create(t, customer(name, ""))
	e.mustApply(t, id(c))
	return p
}

// contactLine is a contact person as "name|function|department|email|phone|status|version".
func contactLine(c map[string]any) string {
	return fmt.Sprint(c["name"], "|", c["function"], "|", c["department"], "|", c["email"], "|", c["phone"], "|", c["status"], "|", c["version"])
}

// contactAudits is the details of the tenant's audit records of the action, oldest first.
func (e env) contactAudits(t *testing.T, action string) []string {
	t.Helper()
	rows, err := pgtest.Admin(t).Query(context.Background(), `SELECT detail::text FROM audit.audit_event WHERE tenant_id = $1 AND action = $2
		ORDER BY occurred_at, seq`, e.ten.ID, action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestContactPersons is V231's main path: a customer's contact persons are
// added, read, changed at their version, set inactive and listed by
// status, in the order added, a page at a time; each write is audited by
// ids and field names alone and publishes nothing.
func TestContactPersons(t *testing.T) {
	e := setup(t)
	cust := e.activeCustomer(t, "Lakeshore Rentals")
	d, tag := e.Must(201, "POST", contactsOf(cust), dana, "")
	m, _ := e.Must(201, "POST", contactsOf(cust), `{"name": "Marc Leblanc"}`, "")

	t.Run("added", func(t *testing.T) {
		if got, want := contactLine(d), "Dana Ortiz|Accounts payable clerk|Finance|dana@lakeshore.example|+1 416 555 0142|active|1"; got != want {
			t.Errorf("the clerk: got %s, want %s", got, want)
		}
		if d["partner_id"] != id(cust) || d["partner_number"] != cust["number"] {
			t.Errorf("the clerk's customer: got %v %v, want %v %v", d["partner_id"], d["partner_number"], id(cust), cust["number"])
		}
		if tag != `"1"` {
			t.Errorf("ETag: got %s, want \"1\"", tag)
		}
		if got, want := contactLine(m), "Marc Leblanc|<nil>|<nil>|<nil>|<nil>|active|1"; got != want {
			t.Errorf("the buyer, a name alone: got %s, want %s", got, want)
		}
		got, getTag := e.Must(200, "GET", contactsOf(cust)+"/"+id(d), "", "")
		if contactLine(got) != contactLine(d) || getTag != tag {
			t.Errorf("read back: got %s %s, want %s %s", contactLine(got), getTag, contactLine(d), tag)
		}
	})

	t.Run("changed at its version", func(t *testing.T) {
		e := e.in(t)
		got, newTag := e.Must(200, "PATCH", contactsOf(cust)+"/"+id(d), `{"phone": "+1 416 555 0199", "function": null}`, tag)
		if want := "Dana Ortiz|<nil>|Finance|dana@lakeshore.example|+1 416 555 0199|active|2"; contactLine(got) != want || newTag != `"2"` {
			t.Errorf("changed: got %s %s, want %s \"2\"", contactLine(got), newTag, want)
		}
		e.Problem(412, "request.version_mismatch", "PATCH", contactsOf(cust)+"/"+id(d), `{"department": "Accounts"}`, tag)
		e.Problem(428, "request.precondition_required", "PATCH", contactsOf(cust)+"/"+id(d), `{"department": "Accounts"}`, "")
		e.Problem(422, "partner.no_changes", "PATCH", contactsOf(cust)+"/"+id(d), `{"phone": "+1 416 555 0199", "name": "Dana Ortiz"}`, newTag)
		e.Problem(422, "partner.no_changes", "PATCH", contactsOf(cust)+"/"+id(d), `{}`, newTag)
		e.Problem(422, "request.validation_failed", "PATCH", contactsOf(cust)+"/"+id(d), `{"status": "gone"}`, newTag)
		e.Problem(422, "request.validation_failed", "PATCH", contactsOf(cust)+"/"+id(d), `{"department": "  "}`, newTag)
		e.Problem(400, "request.invalid_body", "PATCH", contactsOf(cust)+"/"+id(d), `{"email": "not an address"}`, newTag)
		e.Problem(404, "request.not_found", "PATCH", contactsOf(cust)+"/"+uuid.NewString(), `{"name": "X"}`, newTag)
		got, _ = e.Must(200, "PATCH", contactsOf(cust)+"/"+id(m), `{"status": "inactive", "email": "marc@lakeshore.example"}`, `"1"`)
		if want := "Marc Leblanc|<nil>|<nil>|marc@lakeshore.example|<nil>|inactive|2"; contactLine(got) != want {
			t.Errorf("set inactive: got %s, want %s", contactLine(got), want)
		}
	})

	t.Run("listed", func(t *testing.T) {
		e := e.in(t)
		names := func(path string) string {
			page, _ := e.Must(200, "GET", path, "", "")
			var out []string
			for _, c := range apitest.List(t, page, "items") {
				out = append(out, c.(map[string]any)["name"].(string))
			}
			return strings.Join(out, ", ")
		}
		for _, c := range []struct{ query, want string }{
			{"", "Dana Ortiz, Marc Leblanc"},
			{"?status=active", "Dana Ortiz"},
			{"?status=inactive", "Marc Leblanc"},
		} {
			if got := names(contactsOf(cust) + c.query); got != c.want {
				t.Errorf("listed%s: got %s, want %s", c.query, got, c.want)
			}
		}
		first, _ := e.Must(200, "GET", contactsOf(cust)+"?page_size=1", "", "")
		token, _ := first["next_page_token"].(string)
		if payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[0]); err != nil || strings.Contains(string(payload), "Dana") {
			t.Errorf("the page token: got %q (%v), want one without a name", payload, err)
		}
		if got := names(contactsOf(cust) + "?page_size=1&page_token=" + token); got != "Marc Leblanc" {
			t.Errorf("the second page: got %s, want Marc Leblanc", got)
		}
		e.Problem(400, "request.invalid_page_token", "GET", contactsOf(cust)+"?status=active&page_token="+token, "", "")
	})

	t.Run("audited by ids and field names, published nowhere", func(t *testing.T) {
		created, changed := e.contactAudits(t, "partner.contact_person.create"), e.contactAudits(t, "partner.contact_person.change")
		if len(created) != 2 || len(changed) != 2 {
			t.Fatalf("audit records: got %d created, %d changed, want 2 and 2", len(created), len(changed))
		}
		if !strings.Contains(created[0], `"fields": ["name", "function", "department", "email", "phone"]`) ||
			!strings.Contains(changed[0], `"changed_fields": ["function", "phone"]`) || !strings.Contains(changed[1], `"status_before": "active"`) {
			t.Errorf("audit details: got %v, %v", created, changed)
		}
		for _, d := range append(created, changed...) {
			if strings.Contains(d, "Dana") || strings.Contains(d, "lakeshore.example") || strings.Contains(d, "555") {
				t.Errorf("an audit detail with personal data: %s", d)
			}
		}
		var n int
		pgtest.Scan(t, `SELECT count(*) FROM partner.outbox WHERE tenant_id = $1 AND payload::text ~ 'Dana|Marc|lakeshore'`, []any{e.ten.ID}, &n)
		if n != 0 {
			t.Errorf("events naming a contact person: got %d, want none", n)
		}
	})

	t.Run("refused", func(t *testing.T) {
		e := e.in(t)
		supplier := e.active(t, "Tyrell Office Products", 0)
		e.Problem(422, "partner.not_customer", "POST", contactsOf(supplier), dana, "")
		e.Problem(404, "request.not_found", "POST", "/v1/business-partners/"+uuid.NewString()+"/contact-persons", dana, "")
		e.Problem(422, "request.validation_failed", "POST", contactsOf(cust), `{"name": " "}`, "")
		e.Problem(422, "request.validation_failed", "POST", contactsOf(cust), `{"name": "N", "phone": "\t"}`, "")
		e.Problem(400, "request.invalid_body", "POST", contactsOf(cust), `{"name": "N", "email": "nobody"}`, "")
		e.Problem(404, "request.not_found", "GET", contactsOf(supplier)+"/"+id(d), "", "")
		e.Problem(404, "request.not_found", "GET", "/v1/business-partners/"+uuid.NewString()+"/contact-persons/"+id(d), "", "")
		e.Problem(404, "request.not_found", "GET", "/v1/business-partners/"+uuid.NewString()+"/contact-persons", "", "")
	})
}

// TestContactPersonsMasked (V231, ADR-0079 §11): while the customer's
// personal data is blocked its contact persons read masked to a caller
// without partner.privacy.read_blocked, in full to one with it, under the
// same ETag, and are neither added nor changed.
func TestContactPersonsMasked(t *testing.T) {
	e := privacyEnv(t)
	cust := e.activeCustomer(t, "Ada Lovelace")
	d, _ := e.Must(201, "POST", contactsOf(cust), dana, "")
	m, _ := e.Must(201, "POST", contactsOf(cust), `{"name": "Marc Leblanc"}`, "")
	e.blockPersonal(t, cust)
	read := func(t *testing.T) (string, string, string) {
		t.Helper()
		got, tag := e.in(t).Must(200, "GET", contactsOf(cust)+"/"+id(d), "", "")
		page, _ := e.in(t).Must(200, "GET", contactsOf(cust), "", "")
		return contactLine(got), tag, contactLine(apitest.List(t, page, "items")[1].(map[string]any))
	}
	t.Run("masked", func(t *testing.T) {
		got, tag, listed := read(t)
		b := partner.MaskedText
		if want := strings.Join([]string{b, b, b, b, b, "active", "1"}, "|"); got != want || tag != `"1"` {
			t.Errorf("the clerk: got %s %s, want %s \"1\"", got, tag, want)
		}
		if want := b + "|<nil>|<nil>|<nil>|<nil>|active|1"; listed != want {
			t.Errorf("the buyer listed: got %s, want %s", listed, want)
		}
	})
	t.Run("in full with the permission", func(t *testing.T) {
		e.ten.Grant(t, partner.ReadBlockedPermission, e.ten.Human)
		defer e.ten.Revoke(t, partner.ReadBlockedPermission, e.ten.Human)
		if got, _, listed := read(t); got != contactLine(d) || listed != contactLine(m) {
			t.Errorf("in full: got %s and %s, want %s and %s", got, listed, contactLine(d), contactLine(m))
		}
	})
	t.Run("neither added nor changed", func(t *testing.T) {
		e := e.in(t)
		e.Problem(409, "partner.personal_data_blocked", "POST", contactsOf(cust), dana, "")
		e.Problem(409, "partner.personal_data_blocked", "PATCH", contactsOf(cust)+"/"+id(d), `{"status": "inactive"}`, `"1"`)
	})
}

// TestContactPersonsBlanked (V231, ADR-0079 §12): a deletion run blanks
// the customer's contact persons, each personal field the marker and an
// empty one left empty, the status kept; afterwards none is added.
func TestContactPersonsBlanked(t *testing.T) {
	e := privacyEnv(t)
	cust := e.activeCustomer(t, "Zelda Fitzgerald")
	d, _ := e.Must(201, "POST", contactsOf(cust), dana, "")
	m, _ := e.Must(201, "POST", contactsOf(cust), `{"name": "Marc Leblanc"}`, "")
	e.Must(200, "PATCH", contactsOf(cust)+"/"+id(m), `{"status": "inactive"}`, `"1"`)
	e.blockPersonal(t, cust)
	if skip := e.blank(t, cust, blockedAt(t, cust)); skip != "" {
		t.Fatalf("blanked: got skipped %q", skip)
	}
	del := partner.DeletedText
	for _, c := range []struct{ who, want string }{
		{id(d), strings.Join([]string{del, del, del, del, del, "active", "2"}, "|")},
		{id(m), del + "|<nil>|<nil>|<nil>|<nil>|inactive|3"},
	} {
		if got, _ := e.Must(200, "GET", contactsOf(cust)+"/"+c.who, "", ""); contactLine(got) != c.want {
			t.Errorf("blanked: got %s, want %s", contactLine(got), c.want)
		}
	}
	e.Problem(409, "partner.personal_data_blocked", "POST", contactsOf(cust), dana, "")
}

// TestContactPersonWaitsForBlock (V231, ADR-0008): a contact person added
// while the customer's personal data is being blocked holds the customer,
// so the block waits for it; and an addition asked for while the block
// holds the customer waits for the block and is then refused (409).
func TestContactPersonWaitsForBlock(t *testing.T) {
	e := privacyEnv(t)
	cust := e.activeCustomer(t, "Ada Lovelace")
	pid := uuid.MustParse(id(cust))
	h := endpoints()
	add := func(ctx context.Context) error {
		_, err := h.CreateContactPerson(ctx, &gen.ContactPersonCreate{Name: "Dana Ortiz"}, gen.CreateContactPersonParams{ID: pid})
		return err
	}
	block := func(ctx context.Context) error {
		_, err := partner.BlockPersonalData(ctx, openItems{}, tenancy.Directory{}, pid, func(int32) error { return nil }, "r")
		return err
	}
	// The block first reads the partner (its statement starts so); the
	// addition first holds it (openForChange).
	addFirst := waitsBehind(t, e, add, block, `SELECT p.id, p.number, p.kind%`)
	if addFirst[0] != nil || addFirst[1] != nil {
		t.Fatalf("added, then blocked: got %v and %v, want both to succeed", addFirst[0], addFirst[1])
	}
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM partner.contact_person WHERE partner_id = $1`, []any{pid}, &n)
	if n != 1 {
		t.Errorf("contact persons after the block: got %d, want 1", n)
	}
	other := e.activeCustomer(t, "Zara Moss")
	pid = uuid.MustParse(id(other))
	blockFirst := waitsBehind(t, e, block, add, `SELECT personal_data_blocked_at FROM partner.business_partner%`)
	if p := problem.From(blockFirst[1]); blockFirst[0] != nil || p.Status != 409 || p.Code != "partner.personal_data_blocked" {
		t.Errorf("blocked, then added: got %v and %v, want the block and 409 partner.personal_data_blocked", blockFirst[0], blockFirst[1])
	}
}

// waitsBehind runs first in a committed transaction that holds its locks
// until second, run in another, waits on a lock while running a statement
// matching waiting (pg_stat_activity's query LIKE it), and returns both
// results.
func waitsBehind(t *testing.T, e env, first, second func(ctx context.Context) error, waiting string) [2]error {
	t.Helper()
	held, release := make(chan struct{}), make(chan struct{})
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	letGo := sync.OnceFunc(func() { close(release) })
	defer letGo()
	hold := sync.OnceFunc(func() { close(held) })
	go func() {
		err := errors.New("transaction setup failed")
		defer func() { hold(); firstDone <- err }() // the test never waits on a body that did not run
		err = apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			err := first(ctx)
			hold()
			<-release
			return err
		})
	}()
	<-held
	go func() { secondDone <- apitest.Committed(t, e.ten, e.ten.Human, second) }()
	admin := pgtest.Admin(t)
	pgtest.Eventually(t, 10*time.Second, func() bool {
		var n int
		if err := admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
			WHERE NOT l.granted AND a.query LIKE $1`, waiting).Scan(&n); err != nil {
			t.Fatalf("read the lock waits: %v", err)
		}
		return n > 0
	}, "the second transaction did not wait for the first")
	letGo()
	return [2]error{<-firstDone, <-secondDone}
}

// TestContactPersonDatabaseFailures calls each contact person handler
// outside a unit of work and with each of its database statements
// failing in turn.
func TestContactPersonDatabaseFailures(t *testing.T) {
	e := privacyEnv(t)
	cust := e.activeCustomer(t, "Lakeshore Rentals")
	d, _ := e.Must(201, "POST", contactsOf(cust), dana, "")
	blocked := e.activeCustomer(t, "Ada Lovelace")
	e.Must(201, "POST", contactsOf(blocked), dana, "")
	e.blockPersonal(t, blocked)
	pid, did, bid := uuid.MustParse(id(cust)), uuid.MustParse(id(d)), uuid.MustParse(id(blocked))
	h := endpoints()
	calls := map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, err := h.CreateContactPerson(ctx, &gen.ContactPersonCreate{Name: "N"}, gen.CreateContactPersonParams{ID: pid})
			return err
		},
		"update": func(ctx context.Context) error {
			_, err := h.UpdateContactPerson(ctx, &gen.ContactPersonUpdate{Name: gen.NewOptString("N2")},
				gen.UpdateContactPersonParams{ID: pid, ContactPersonID: did, IfMatch: "*"})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetContactPerson(ctx, gen.GetContactPersonParams{ID: pid, ContactPersonID: did})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListContactPersons(ctx, gen.ListContactPersonsParams{ID: pid})
			return err
		},
		"list masked": func(ctx context.Context) error {
			_, err := h.ListContactPersons(ctx, gen.ListContactPersonsParams{ID: bid})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, e.ten, e.ten.Human, name, call)
		})
	}
	t.Run("a bad page token", func(t *testing.T) {
		if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			_, err := h.ListContactPersons(ctx, gen.ListContactPersonsParams{ID: pid, PageToken: gen.NewOptString("bad")})
			return err
		}); problem.From(err).Code != "request.invalid_page_token" {
			t.Errorf("got %v, want request.invalid_page_token", err)
		}
	})
}
