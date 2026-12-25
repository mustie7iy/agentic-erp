package partner_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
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
// ids and field names alone and publishes nothing. The subtests run in
// order on one customer and build on each other (the listing and the audit
// read what "changed at its version" left), so they are not run alone.
func TestContactPersons(t *testing.T) {
	e := setup(t)
	cust := e.activeCustomer(t, "Lakeshore Rentals")
	d, tag := e.Must(201, "POST", contactsOf(cust), dana, "")
	m, _ := e.Must(201, "POST", contactsOf(cust), `{"name": "Marc Leblanc"}`, "")

	t.Run("added", func(t *testing.T) {
		if got, want := contactLine(d), "Dana Ortiz|Accounts payable clerk|Finance|dana@lakeshore.example|+1 416 555 0142|active|1"; got != want {
			t.Errorf("the clerk: got %s, want %s", got, want)
		}
		if d["partner_id"] != id(cust) {
			t.Errorf("the clerk's customer: got %v, want %v", d["partner_id"], id(cust))
		}
		if d["partner_number"] != cust["number"] {
			t.Errorf("the clerk's customer number: got %v, want %v", d["partner_number"], cust["number"])
		}
		if tag != `"1"` {
			t.Errorf("ETag: got %s, want \"1\"", tag)
		}
		if got, want := contactLine(m), "Marc Leblanc|<nil>|<nil>|<nil>|<nil>|active|1"; got != want {
			t.Errorf("the buyer, a name alone: got %s, want %s", got, want)
		}
		got, getTag := e.Must(200, "GET", contactsOf(cust)+"/"+id(d), "", "")
		if contactLine(got) != contactLine(d) {
			t.Errorf("read back: got %s, want %s", contactLine(got), contactLine(d))
		}
		if getTag != tag {
			t.Errorf("read back ETag: got %s, want %s", getTag, tag)
		}
	})

	t.Run("changed at its version", func(t *testing.T) {
		e := e.in(t)
		got, newTag := e.Must(200, "PATCH", contactsOf(cust)+"/"+id(d), `{"phone": "+1 416 555 0199", "function": null}`, tag)
		if want := "Dana Ortiz|<nil>|Finance|dana@lakeshore.example|+1 416 555 0199|active|2"; contactLine(got) != want {
			t.Errorf("changed: got %s, want %s", contactLine(got), want)
		}
		if newTag != `"2"` {
			t.Errorf("changed ETag: got %s, want \"2\"", newTag)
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
		payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[0])
		if err != nil {
			t.Fatalf("the page token %q: got %v, want base64url", token, err)
		}
		if strings.Contains(string(payload), "Dana") {
			t.Errorf("the page token: got %q, want one without a name", payload)
		}
		if got := names(contactsOf(cust) + "?page_size=1&page_token=" + token); got != "Marc Leblanc" {
			t.Errorf("the second page: got %s, want Marc Leblanc", got)
		}
		e.Problem(400, "request.invalid_page_token", "GET", contactsOf(cust)+"?status=active&page_token="+token, "", "")
	})

	t.Run("audited by ids and field names, published nowhere", func(t *testing.T) {
		created, changed := e.contactAudits(t, "partner.contact_person.create"), e.contactAudits(t, "partner.contact_person.change")
		if len(created) != 2 {
			t.Fatalf("create audit records: got %d, want 2", len(created))
		}
		if len(changed) != 2 {
			t.Fatalf("change audit records: got %d, want 2", len(changed))
		}
		for _, c := range []struct{ detail, want string }{
			{created[0], `"fields": ["name", "function", "department", "email", "phone"]`},
			{changed[0], `"changed_fields": ["function", "phone"]`},
			{changed[1], `"status_before": "active"`},
		} {
			if !strings.Contains(c.detail, c.want) {
				t.Errorf("audit detail: got %s, want it to hold %s", c.detail, c.want)
			}
		}
		for _, d := range append(created, changed...) {
			for _, personal := range []string{"Dana", "lakeshore.example", "416 555"} { // the phone number's middle with its space: an id may hold 555, never a space
				if strings.Contains(d, personal) {
					t.Errorf("audit detail: got %s, want it without %s", d, personal)
				}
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
		if want := strings.Join([]string{b, b, b, b, b, "active", "1"}, "|"); got != want {
			t.Errorf("the clerk: got %s, want %s", got, want)
		}
		if tag != `"1"` {
			t.Errorf("the clerk's ETag: got %s, want \"1\" (masking does not change it)", tag)
		}
		if want := b + "|<nil>|<nil>|<nil>|<nil>|active|1"; listed != want {
			t.Errorf("the buyer listed: got %s, want %s", listed, want)
		}
	})
	t.Run("in full with the permission", func(t *testing.T) {
		e.ten.Grant(t, partner.ReadBlockedPermission, e.ten.Human)
		defer e.ten.Revoke(t, partner.ReadBlockedPermission, e.ten.Human)
		got, _, listed := read(t)
		if got != contactLine(d) {
			t.Errorf("the clerk in full: got %s, want %s", got, contactLine(d))
		}
		if listed != contactLine(m) {
			t.Errorf("the buyer listed in full: got %s, want %s", listed, contactLine(m))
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
	// Past the request's own check, the database refuses the addition and
	// the refusal reads as the request's would.
	err := apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		tx, p, err := reqctx.Request(ctx)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO partner.contact_person (tenant_id, id, partner_id, name, created_by, updated_by)
			VALUES ($1, $2, $3, 'Dana Ortiz', $4, $4)`, p.TenantID, uuid.New(), id(cust), p.ID)
		return err
	})
	if p := problem.From(err); p.Code != "partner.personal_data_blocked" {
		t.Errorf("added in the database: got %v, want 409 partner.personal_data_blocked", err)
	}
}

// TestContactPersonWaitsForBlock (V231, ADR-0008): a contact person added
// while the customer's personal data is being blocked holds the customer,
// so the block waits for it; and an addition asked for while the block
// holds the customer waits for the block and is then refused (409).
func TestContactPersonWaitsForBlock(t *testing.T) {
	e := privacyEnv(t)
	h := endpoints()
	add := func(pid uuid.UUID) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := h.CreateContactPerson(ctx, &gen.ContactPersonCreate{Name: "Dana Ortiz"}, gen.CreateContactPersonParams{ID: pid})
			return err
		}
	}
	block := func(pid uuid.UUID) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := partner.BlockPersonalData(ctx, openItems{}, tenancy.Directory{}, pid, func(int32) error { return nil }, "r")
			return err
		}
	}
	t.Run("added, then blocked", func(t *testing.T) {
		pid := uuid.MustParse(id(e.activeCustomer(t, "Ada Lovelace")))
		added, blocked := apitest.Serialized(t, e.ten, e.ten.Human, add(pid), block(pid))
		if added != nil {
			t.Errorf("the addition: got %v, want it to succeed", added)
		}
		if blocked != nil {
			t.Errorf("the block: got %v, want it to succeed", blocked)
		}
		var n int
		pgtest.Scan(t, `SELECT count(*) FROM partner.contact_person WHERE partner_id = $1`, []any{pid}, &n)
		if n != 1 {
			t.Errorf("contact persons after the block: got %d, want 1", n)
		}
	})
	t.Run("blocked, then added", func(t *testing.T) {
		pid := uuid.MustParse(id(e.activeCustomer(t, "Zara Moss")))
		blocked, added := apitest.Serialized(t, e.ten, e.ten.Human, block(pid), add(pid))
		if blocked != nil {
			t.Errorf("the block: got %v, want it to succeed", blocked)
		}
		if p := problem.From(added); p.Code != "partner.personal_data_blocked" {
			t.Errorf("the addition: got %v, want 409 partner.personal_data_blocked", added)
		}
	})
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
