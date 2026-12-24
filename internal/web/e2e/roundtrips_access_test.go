package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of administration's access forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16): who may sign in, which roles and companies they
// hold and until when, what a role grants and which permissions may not
// be held together. Each form is filled in as the page draws it, sent
// wrong once and then right, and its result read on the list, on the
// detail page and through the API; the forms the API guards with a fresh
// sign-in with a second factor go through it.

// accessPeople is the stack of a configured tenant whose approver
// administers access, all of it made through the API: an agent with
// company 2000 (Acme GmbH) open-ended, company 1000 (Acme Corp US) to
// grant it, and a person holding a role with no grant
// that may not be held by an agent.
type accessPeople struct {
	stack
	agent, person, access, assignment, us string
}

func newAccessPeople(t *testing.T) accessPeople {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "identity.access.read", "identity.access.manage", "tenancy.org.read")
	agent, _ := f.Must(201, "POST", "/v1/principals", `{"kind": "agent", "display_name": "Clerk bot", "agent_profile": {"autonomy_level": 0,
		"model": "erp-default", "description": "Matches invoices"}}`, "")
	d := accessPeople{agent: agent["id"].(string), us: f.US.String()}
	access, _ := f.Must(201, "POST", "/v1/company-access", fmt.Sprintf(`{"principal_id": %q, "legal_entity_id": %q}`, d.agent, f.DE), "")
	d.access = access["id"].(string)
	person, _ := f.Must(201, "POST", "/v1/principals", `{"kind": "human", "display_name": "Pia Person", "external_subject": "pia-person"}`, "")
	d.person = person["id"].(string)
	role, _ := f.Must(201, "POST", "/v1/roles", `{"code": "Z_VIEWER", "name": "Risk viewer"}`, "")
	f.Must(201, "POST", "/v1/roles/"+role["id"].(string)+"/permissions", `{"permission_code": "grc.risk.read"}`, "")
	assignment, _ := f.Must(201, "POST", "/v1/role-assignments", fmt.Sprintf(`{"principal_id": %q, "role_id": %q}`, d.person, role["id"]), "")
	d.assignment = assignment["id"].(string)
	d.stack = stackFor(t, f.Tenant, f.Approver)
	return d
}

// tomorrow is the UTC day after today, as a date field takes it.
func tomorrow() string { return daysFromNow(1) }

// daysFromNow is the UTC day n days after today, as a date field takes it
// (the API's day of access is the UTC day).
func daysFromNow(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }

// TestRoundTripsOfPeople: a new person (a create), an agent's name
// changed (an edit at its version), and a company granted to the agent (a
// grant refused first for a period that ends before it starts). The ends
// of a company access and of a role ask for a step-up
// (TestRoundTripsOfAccessBehindStepUp).
func TestRoundTripsOfPeople(t *testing.T) {
	endToEnd(t)
	s := newAccessPeople(t)
	v := visiting(t, s.stack)
	named := func(name string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/principals?page_size=100") {
				if p["display_name"] == name {
					out = append(out, fmt.Sprintf("%v %v", p["kind"], p["email"]))
				}
			}
			return strings.Join(out, ",")
		}
	}
	roundTrip(t, v, trip{route: "POST /users/new", page: "/users/new", form: "user-form",
		wrong: map[string]string{"kind": "human", "display_name": "Nora Newhire", "email": "nora@",
			"external_subject": "nora-newhire"}, field: "email",
		right: map[string]string{"email": "nora@example.com"},
		read:  named("Nora Newhire"), want: "human nora@example.com", done: "The user was created.",
		shown: []string{"Nora Newhire", "nora@example.com"}, list: "/users", listed: []string{"Nora Newhire"}})

	agent := "/users/" + s.agent
	// The agent is at version 2 before its change: the stack set every
	// principal's issuer to its own provider's.
	texts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/principals/"+s.agent, "display_name", "version")
	}
	roundTrip(t, v, trip{route: "POST /users/{id}/edit", page: agent + "/edit", form: "user-form",
		wrong: map[string]string{"display_name": ""}, field: "display_name", right: map[string]string{"display_name": "Matching bot"},
		read: texts, want: "display_name=Matching bot version=3", done: "The user was changed.",
		shown: []string{"Matching bot"}, list: "/users?kind=agent&status=all", listed: []string{"Matching bot"}})

	companies := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, g := range apiItems(t, s.stack, s.ten.Human, "/v1/company-access?principal_id="+s.agent) {
			if g["legal_entity_id"] == s.us {
				out = append(out, fmt.Sprintf("%v to %v", g["valid_from"], g["valid_to"]))
			}
		}
		return strings.Join(out, ",")
	}
	// A grant may not start before today (identity.backdated_grant): its
	// days are counted from today.
	from, to := daysFromNow(30), daysFromNow(365)
	roundTrip(t, v, trip{route: "POST /users/{id}/companies/new", page: agent + "/companies/new", form: "user-grant-form",
		wrong: map[string]string{"legal_entity_id": s.us, "valid_from": from, "valid_to": daysFromNow(29)}, field: "valid_to",
		right: map[string]string{"valid_to": to},
		read:  companies, want: from + " to " + to, done: "The company was granted.",
		shown: []string{"Acme Corp US", from, to, "Acme GmbH"}, list: "/users?kind=agent&status=all", listed: []string{"Matching bot"}})

}

// TestRoundTripsOfRoles: a new role (a create, refused first for a code
// of a shape the contract refuses) and its name changed (an edit at its
// version). A role's permissions and the segregation-of-duties rules ask
// for a step-up (TestRoundTripsOfAccessBehindStepUp).
func TestRoundTripsOfRoles(t *testing.T) {
	endToEnd(t)
	s := newAccessRoles(t)
	v := visiting(t, s.stack)
	codes := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/roles?page_size=100") {
			if r["code"] == "Z_AUDIT" {
				out = append(out, fmt.Sprintf("%v %v", r["name"], r["status"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /roles/new", page: "/roles/new", form: "accessrole-form",
		wrong: map[string]string{"code": "Z AUDIT", "name": "Auditor", "description": "Reads the books"}, field: "code",
		right: map[string]string{"code": "Z_AUDIT"},
		read:  codes, want: "Auditor active", done: "The role was created.",
		shown: []string{"Z_AUDIT", "Auditor", "Reads the books"}, list: "/roles", listed: []string{"Z_AUDIT", "Auditor"}})

	role := "/roles/" + s.role
	texts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1"+role, "name", "version")
	}
	roundTrip(t, v, trip{route: "POST /roles/{id}/edit", page: role + "/edit", form: "accessrole-form",
		wrong: map[string]string{"name": "", "description": "Posts and checks invoices"}, field: "name",
		right: map[string]string{"name": "Payables lead"},
		read:  texts, want: "name=Payables lead version=2", done: "The name and description were saved.",
		shown: []string{"Payables lead", "Posts and checks invoices"}, list: "/roles", listed: []string{"Payables lead"}})

}

// accessBehindStepUp is a stepped-up stack (steppedUpAfter) whose tenant
// also has, made through the API: an agent with company 2000 open-ended,
// a role Z_VIEWER (Risk viewer) granting grc.risk.read, held by a person,
// and a segregation-of-duties rule.
type accessBehindStepUp struct {
	steppedUp
	access, assignment, role, grant, rule string
}

func newAccessBehindStepUp(t *testing.T) accessBehindStepUp {
	t.Helper()
	var d accessBehindStepUp
	d.steppedUp = steppedUpAfter(t, func(f fixture.Env) {
		agent, _ := f.Must(201, "POST", "/v1/principals", `{"kind": "agent", "display_name": "Clerk bot", "agent_profile": {"autonomy_level": 0,
			"model": "erp-default", "description": "Matches invoices"}}`, "")
		access, _ := f.Must(201, "POST", "/v1/company-access", fmt.Sprintf(`{"principal_id": %q, "legal_entity_id": %q}`, agent["id"], f.DE), "")
		person, _ := f.Must(201, "POST", "/v1/principals", `{"kind": "human", "display_name": "Pia Person", "external_subject": "pia-person"}`, "")
		role, _ := f.Must(201, "POST", "/v1/roles", `{"code": "Z_VIEWER", "name": "Risk viewer"}`, "")
		grant, _ := f.Must(201, "POST", "/v1/roles/"+role["id"].(string)+"/permissions", `{"permission_code": "grc.risk.read"}`, "")
		assignment, _ := f.Must(201, "POST", "/v1/role-assignments", fmt.Sprintf(`{"principal_id": %q, "role_id": %q}`, person["id"], role["id"]), "")
		rule, _ := f.Must(201, "POST", "/v1/sod-rules", `{"permission_a": "records.archive.run", "permission_b": "records.legal_hold.manage",
			"description": "Who archives records does not hold them"}`, "")
		d.access, d.assignment, d.role = access["id"].(string), assignment["id"].(string), role["id"].(string)
		d.grant, d.rule = grant["id"].(string), rule["id"].(string)
	})
	return d
}

// TestRoundTripsOfAccessBehindStepUp: the forms of access the API guards
// with a fresh sign-in with a second factor since the product owner's
// 2026-12-17 (ADR-0031 As built: step-up): an agent's company access and
// a person's role ended from tomorrow (each refused first for a day in
// the past), a permission granted to a role (refused first for a code the
// API does not hold) and one ended (refused first without the day), and
// a segregation-of-duties rule made (refused first for a code the API
// does not hold) and one ended. Each is sent right by a person signed in
// plainly, who is sent to sign in again and back to the form, kept and
// unsent, and sends it again.
func TestRoundTripsOfAccessBehindStepUp(t *testing.T) {
	endToEnd(t)
	s := newAccessBehindStepUp(t)
	day := tomorrow()
	ended := func(path string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.ten.Human, path, "valid_to")
		}
	}
	// A person of their own for each, signed in plainly: a step-up stays
	// fresh for five minutes.
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /company-access/{id}/end", page: "/company-access/" + s.access + "/end",
		form: "user-end-form", wrong: map[string]string{"valid_to": "2020-01-01"}, field: "valid_to", right: map[string]string{"valid_to": day},
		stepUp: true, read: ended("/v1/company-access/" + s.access), want: "valid_to=" + day, done: "The company access's end was set.",
		shown: []string{"Acme GmbH", day}, list: "/users?kind=agent&status=all", listed: []string{"Clerk bot"}})

	roundTrip(t, visiting(t, s.stack), trip{route: "POST /role-assignments/{id}/end", page: "/role-assignments/" + s.assignment + "/end",
		form: "user-end-form", wrong: map[string]string{"valid_to": "2020-01-01"}, field: "valid_to", right: map[string]string{"valid_to": day},
		stepUp: true, read: ended("/v1/role-assignments/" + s.assignment), want: "valid_to=" + day, done: "The role's end was set.",
		shown: []string{"Risk viewer", day}, list: "/users", listed: []string{"Pia Person"}})

	role := "/roles/" + s.role
	grants := func(code string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, g := range apiItems(t, s.stack, s.ten.Human, "/v1"+role+"/permissions") {
				if code == "" || g["permission_code"] == code {
					out = append(out, fmt.Sprintf("%v until %v", g["permission_code"], g["valid_to"]))
				}
			}
			return strings.Join(out, ",")
		}
	}
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /roles/{id}/permissions/new", page: role + "/permissions/new", form: "accessrole-grant-form",
		wrong: map[string]string{"permission_code": "no.such.permission"}, field: "permission_code",
		right: map[string]string{"permission_code": "payables.invoice.read"}, stepUp: true,
		read: grants(""), want: "grc.risk.read until <nil>,payables.invoice.read until <nil>", done: "payables.invoice.read",
		list: "/roles", detail: role, shown: []string{"Risk viewer"}})

	roundTrip(t, visiting(t, s.stack), trip{route: "POST /roles/{id}/permissions/{grant}/end", page: role + "/permissions/" + s.grant + "/end",
		form: "accessrole-end-form", wrong: map[string]string{"valid_to": ""}, field: "valid_to", right: map[string]string{"valid_to": day},
		stepUp: true, read: grants("grc.risk.read"), want: "grc.risk.read until " + day, done: "The grant was ended.",
		shown: []string{"grc.risk.read"}, list: "/roles", listed: []string{"Risk viewer"}})

	rules := func(t *testing.T) string {
		t.Helper()
		n := 0
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/sod-rules") {
			if r["description"] == "Who posts invoices does not release payments" {
				n++
			}
		}
		return fmt.Sprintf("rules=%d", n)
	}
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /sod-rules/new", page: "/sod-rules/new", form: "sodrule-form",
		wrong: map[string]string{"permission_a": "no.such.permission", "permission_b": "payments.run.release", "description": "Who posts invoices does not release payments"},
		field: "permission_a", right: map[string]string{"permission_a": "payables.invoice.post"}, stepUp: true,
		read: rules, want: "rules=1", done: "Who posts invoices does not release payments",
		list: "/sod-rules", shown: []string{"payables.invoice.post", "payments.run.release"}})

	rule := "/sod-rules/" + s.rule
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /sod-rules/{id}/end", page: rule, form: "sodrule-end",
		wrong: map[string]string{"valid_to": ""}, field: "valid_to", right: map[string]string{"valid_to": day}, stepUp: true,
		read: ended("/v1" + rule), want: "valid_to=" + day, done: "The rule was ended.",
		shown: []string{"records.archive.run"}, list: "/sod-rules", listed: []string{"records.archive.run"}})
}

// TestRoundTripsOfSignInBehindStepUp: the forms of how a person signs in
// and whether they may, which the API guards with a fresh sign-in with a
// second factor (ADR-0031 As built: step-up): a person's binding to the
// tenant's identity provider removed and made again, and the person
// blocked. Each is refused at its field first, then sent right by a
// person signed in plainly, who is sent to sign in again and back to the
// form, kept and unsent, and sends it again.
func TestRoundTripsOfSignInBehindStepUp(t *testing.T) {
	endToEnd(t)
	s := newSteppedUpBinder(t)
	person := "/users/" + s.person
	signIn := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/principals/"+s.person, "external_subject", "status")
	}
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /users/{id}/unbind", page: person, form: "user-unbind",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "Moves to the new provider"}, stepUp: true,
		read: signIn, want: "external_subject=<nil> status=active", done: "The binding was removed",
		shown: []string{"Sam Stepup"}, list: "/users", listed: []string{"Sam Stepup"}})

	provider := providerOption(t, visiting(t, s.stack), person+"/binding")
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /users/{id}/binding", page: person + "/binding", form: "user-bind-form",
		wrong: map[string]string{"identity_provider_id": provider, "subject": ""}, field: "subject",
		right: map[string]string{"subject": "00u-sam"}, stepUp: true,
		read: signIn, want: "external_subject=00u-sam status=active", done: "The person was bound to the identity provider.",
		shown: []string{"Sam Stepup"}, list: "/users", listed: []string{"Sam Stepup"}})

	roundTrip(t, visiting(t, s.stack), trip{route: "POST /users/{id}/block", page: person, form: "user-block",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "Left the company"}, stepUp: true,
		read: signIn, want: "external_subject=00u-sam status=blocked", done: "The user was blocked.",
		shown: []string{"Sam Stepup"}, list: "/users?status=all", listed: []string{"Sam Stepup"}})
}

// newSteppedUpBinder is newSteppedUp whose approver may also bind people,
// with the tenant's provider registered as the control plane registers
// it.
func newSteppedUpBinder(t *testing.T) steppedUp {
	t.Helper()
	s := steppedUpWith(t, "identity.principal.bind")
	registerProvider(t, s.ten, s.is.URL, s.ten.Human)
	return s
}

// registerProvider registers the tenant's identity provider at issuer, as
// the control plane registers it, by the principal by, and retires it when
// the test ends. The issuer is the stand-in's https://127.0.0.1:<port>, and
// an active issuer and audience are unique across tenants (000056): once
// the stand-in has closed, a later test of the package's database (the
// next of -count=3, or the other test registering one) may be given the
// same port, and found the registration still active (GitHub's race run of
// PR #248).
func registerProvider(t *testing.T, ten pgtest.Tenant, issuer string, by pgtest.Actor) {
	t.Helper()
	var id string
	pgtest.Scan(t, `INSERT INTO identity.identity_provider (tenant_id, id, issuer, audience, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $2, 'erp-api', $3, $3) RETURNING id::text`, []any{ten.ID, issuer, by.ID}, &id)
	t.Cleanup(func() {
		pgtest.Exec(t, `UPDATE identity.identity_provider SET status = 'retired', retired_at = now(), version = version + 1
			WHERE tenant_id = $1 AND id = $2 AND status = 'active'`, ten.ID, id)
	})
}

// providerOption is the value of the first provider the binding's form
// at page offers.
func providerOption(t *testing.T, v *visitor, page string) string {
	t.Helper()
	f := formOf(t, v.get(page), "user-bind-form")
	for _, fl := range f.fields {
		if fl.name == "identity_provider_id" {
			if opts := options(fl.node); len(opts) > 1 {
				return opts[1]
			}
		}
	}
	t.Fatalf("%s: no provider to choose", page)
	return ""
}
