package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// stepUpStack is the API with step-up as production has it (a second
// factor required, a 5-minute window) for a tenant whose people sign in
// at a provider registered with the values reg names.
type stepUpStack struct {
	t   *testing.T
	api *apitest.API
	is  *authntest.Issuer
	ten pgtest.Tenant
	sid string
}

func newStepUpStack(t *testing.T, acr, amr []string) stepUpStack {
	t.Helper()
	is := authntest.NewSeparate(t)
	ten := pgtest.NewTenant(t, "identity.access.manage", "identity.access.read", "identity.principal.bind", "agents.ai_policy.read", "agents.ai_policy.manage")
	pgtest.Exec(t, `UPDATE identity.principal SET external_issuer = $2, version = version + 1 WHERE tenant_id = $1`, ten.ID, is.URL)
	reg := authn.Registration{TenantID: ten.ID, Issuer: is.URL, Audience: authntest.Audience, SessionMaxAge: 12 * time.Hour, IdleTimeout: 12 * time.Hour,
		ACRValues: acr, AMRValues: amr}
	api := apitest.NewWith(t, func(cfg *app.Config) {
		v, err := authn.NewRegistered(context.Background(), authn.Development, oneProvider{reg}, &authn.Providers{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Verifier, cfg.StepUp = v, authn.StepUp{MaxAge: 5 * time.Minute}
	})
	// The prices the AI policy's default routes need to be changed.
	pgtest.Exec(t, `INSERT INTO ref.model_price (model, effective_from, currency, input, output, cache_write, cache_read, recorded_by)
		VALUES ('claude-opus-5-5', '2026-01-01', 'USD', 400000000, 2000000000, 500000000, 20000000, 'test') ON CONFLICT DO NOTHING`)
	return stepUpStack{t: t, api: api, is: is, ten: ten, sid: "sid-" + uuid.NewString()}
}

// call makes the request as the tenant's person, who signed in age ago by
// the methods amr names, in the stack's one provider session.
func (s stepUpStack) call(method, path, body, ifMatch string, age time.Duration, amr ...string) (int, map[string]any, http.Header) {
	s.t.Helper()
	return s.callAs(s.ten.Human, method, path, body, ifMatch, age, amr...)
}

// callAs is call as the actor.
func (s stepUpStack) callAs(a pgtest.Actor, method, path, body, ifMatch string, age time.Duration, amr ...string) (int, map[string]any, http.Header) {
	s.t.Helper()
	claims := map[string]any{"sid": s.sid, "auth_time": time.Now().Add(-age).Unix(), "amr": amr}
	h := http.Header{"Authorization": {"Bearer " + s.is.Token(s.t, s.ten.ID, a.Subject, claims)}}
	if method == http.MethodPatch {
		h.Set("Content-Type", "application/merge-patch+json")
	}
	rec := s.api.Do(apitest.Req{Method: method, Path: path, Body: body, Key: apitest.NewKey(), IfMatch: ifMatch, Header: h})
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out) // checked by the callers' status
	return rec.Code, out, rec.Header()
}

// audited is how many audit entries the tenant has beside its people's
// sessions, which each sign-in starts.
func (s stepUpStack) audited() int {
	s.t.Helper()
	var n int
	pgtest.Scan(s.t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND object_type <> 'identity.session'`, []any{s.ten.ID}, &n)
	return n
}

// bindable registers the stack's provider in the tenant and adds a person
// holding nothing, whom the tenant's administrator may bind; it returns
// the person's id and the provider's.
func (s stepUpStack) bindable(t *testing.T) (person, provider string) {
	t.Helper()
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: s.ten.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	p, err := identity.RegisterIdentityProvider(ctx, tx, s.ten.Human.ID, identity.NewIdentityProvider{Issuer: s.is.URL, Audience: authntest.Audience})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	code, body, _ := s.call("POST", "/v1/principals", `{"kind": "human", "external_subject": "bea-`+uuid.NewString()+`", "display_name": "Bea"}`, "", 0, "pwd", "mfa")
	if code != http.StatusCreated {
		t.Fatalf("the person to bind: got %d %v, want 201", code, body)
	}
	return body["id"].(string), p.ID.String()
}

// etag is the version of the resource at path, read with a fresh sign-in.
func (s stepUpStack) etag(t *testing.T, path string) string {
	t.Helper()
	code, body, h := s.call("GET", path, "", "", 0)
	if code != http.StatusOK {
		t.Fatalf("GET %s: got %d %v, want 200", path, code, body)
	}
	return h.Get("ETag")
}

// ended is what the step-up operations of 2026-12-17 end or create, made
// with a fresh sign-in: a role assignment, a company access, a role's
// permission and a segregation-of-duties rule to end.
type ended struct {
	assignment, access, permission, sodRule string
}

// endable makes the grants and the rule TestStepUpOperations ends, on the
// role role, each with a fresh sign-in with a second factor.
func (s stepUpStack) endable(t *testing.T, role string) ended {
	t.Helper()
	le := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, 'DE01', 'Muster GmbH', 'DE', 'EUR', gen_random_uuid(), 'active', $3, $3)`, s.ten.ID, le, s.ten.Human.ID)
	made := func(path, body string) string {
		t.Helper()
		code, out, _ := s.call("POST", path, body, "", 0, "pwd", "mfa")
		if code != http.StatusCreated {
			t.Fatalf("POST %s: got %d %v, want 201", path, code, out)
		}
		return out["id"].(string)
	}
	return ended{
		assignment: made("/v1/role-assignments", `{"principal_id": "`+s.ten.Agent.ID.String()+`", "role_id": "`+role+`"}`),
		access:     made("/v1/company-access", `{"principal_id": "`+s.ten.Agent.ID.String()+`", "legal_entity_id": "`+le.String()+`"}`),
		permission: made("/v1/roles/"+role+"/permissions", `{"permission_code": "payables.invoice.post"}`),
		sodRule:    made("/v1/sod-rules", `{"permission_a": "payables.invoice.hold", "permission_b": "payments.run.propose", "description": "Held by one, proposed by another"}`),
	}
}

// TestStepUpOperations: granting a role or ending a role assignment,
// ending a company access, granting a permission to a role or ending one,
// creating or ending a segregation-of-duties rule, blocking a principal,
// changing the AI policy, and binding a person to the identity provider or
// removing the binding are refused to a person whose sign-in is stale
// or shows no second factor, with the RFC 9470 challenge, changing
// nothing and auditing nothing; a fresh sign-in with a second factor
// succeeds, and the change's audit entry records how the person signed in.
func TestStepUpOperations(t *testing.T) {
	s := newStepUpStack(t, []string{"urn:loa:2"}, []string{"mfa"})
	_, role, _ := s.call("POST", "/v1/roles", `{"code": "STEPUP", "name": "Step-up"}`, "", 0, "pwd")
	if role["id"] == nil {
		t.Fatalf("role: got %v, want one made", role)
	}
	bea, provider := s.bindable(t)
	e := s.endable(t, role["id"].(string))
	end := `{"valid_to": "` + time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly) + `"}`
	ops := []struct {
		name, method, path, body, ifMatch string
		want                              int
		action                            string
	}{
		{"createRoleAssignment", "POST", "/v1/role-assignments", `{"principal_id": "` + s.ten.Service.ID.String() + `", "role_id": "` + role["id"].(string) + `"}`, "", 201,
			"identity.role_assignment.create"},
		{"blockPrincipal", "POST", "/v1/principals/" + s.ten.Service.ID.String() + ":block", `{"reason": "Key leaked"}`, "/v1/principals/" + s.ten.Service.ID.String(), 200,
			"identity.principal.block"},
		{"updateAiPolicy", "PATCH", "/v1/ai-policy", `{"enabled": false}`, "/v1/ai-policy", 200, "agents.ai_policy.update"},
		{"bindPrincipal", "POST", "/v1/principals/" + bea + ":bind", `{"identity_provider_id": "` + provider + `", "subject": "00u-bea"}`, "/v1/principals/" + bea, 200,
			"identity.principal.bind"},
		{"unbindPrincipal", "POST", "/v1/principals/" + bea + ":unbind", `{"reason": "Left the company"}`, "/v1/principals/" + bea, 200,
			"identity.principal.unbind"},
		{"endRoleAssignment", "POST", "/v1/role-assignments/" + e.assignment + ":end", end, "/v1/role-assignments/" + e.assignment, 200,
			"identity.role_assignment.end"},
		{"endCompanyAccess", "POST", "/v1/company-access/" + e.access + ":end", end, "/v1/company-access/" + e.access, 200,
			"identity.company_access.end"},
		{"grantRolePermission", "POST", "/v1/roles/" + role["id"].(string) + "/permissions", `{"permission_code": "payables.invoice.hold"}`, "", 201,
			"identity.role_permission.grant"},
		{"endRolePermission", "POST", "/v1/roles/" + role["id"].(string) + "/permissions/" + e.permission + ":end", end,
			"/v1/roles/" + role["id"].(string) + "/permissions/" + e.permission, 200, "identity.role_permission.end"},
		{"createSodRule", "POST", "/v1/sod-rules", `{"permission_a": "payables.invoice.post", "permission_b": "payments.run.release", "description": "Posted by one, released by another"}`,
			"", 201, "identity.sod_rule.create"},
		{"endSodRule", "POST", "/v1/sod-rules/" + e.sodRule + ":end", end, "/v1/sod-rules/" + e.sodRule, 200, "identity.sod_rule.end"},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			if op.ifMatch != "" { // the path the version is read at
				op.ifMatch = s.etag(t, op.ifMatch)
			}
			before := s.audited()
			for _, refused := range []struct {
				name string
				age  time.Duration
				amr  []string
			}{
				{"stale", time.Hour, []string{"pwd", "mfa"}},
				{"no second factor", 0, []string{"pwd"}},
				{"no method named", 0, nil},
			} {
				t.Run(refused.name, func(t *testing.T) {
					code, body, h := s.call(op.method, op.path, op.body, op.ifMatch, refused.age, refused.amr...)
					if code != 401 {
						t.Fatalf("status: got %d %v, want 401", code, body)
					}
					if body["code"] != "identity.step_up_required" {
						t.Errorf("code: got %v, want identity.step_up_required", body["code"])
					}
					challenge := h.Get("WWW-Authenticate")
					for _, want := range []string{`error="insufficient_user_authentication"`, `max_age="300"`, `acr_values="urn:loa:2"`} {
						if !strings.Contains(challenge, want) {
							t.Errorf("challenge: got %q, want it to carry %s", challenge, want)
						}
					}
				})
			}
			if after := s.audited(); after != before {
				t.Errorf("audit entries after the refusals: got %d, want %d: a refusal writes none", after, before)
			}
			code, body, _ := s.call(op.method, op.path, op.body, op.ifMatch, time.Minute, "pwd", "mfa")
			if code != op.want {
				t.Fatalf("fresh with a second factor: got %d %v, want %d", code, body, op.want)
			}
			var detail map[string]any
			pgtest.Scan(t, `SELECT detail->'authentication' FROM audit.audit_event WHERE tenant_id = $1 AND action = $2 ORDER BY seq DESC LIMIT 1`,
				[]any{s.ten.ID, op.action}, &detail)
			if amr, _ := json.Marshal(detail["amr"]); string(amr) != `["pwd","mfa"]` { // a map's value always marshals
				t.Errorf("the audit entry's amr: got %s, want [\"pwd\",\"mfa\"]", amr)
			}
			if detail["auth_time"] == nil {
				t.Errorf("the audit entry's auth_time: got none in %v, want the sign-in time", detail)
			}
		})
	}
}

// TestStepUpUnprovable: a provider registered with no acr or amr value
// proving a second factor cannot satisfy a step-up, so the operation is
// refused with 403 and no challenge, however fresh the sign-in; an agent
// is refused as for any operation of a person's.
func TestStepUpUnprovable(t *testing.T) {
	s := newStepUpStack(t, nil, nil)
	bea, provider := s.bindable(t)
	for _, op := range []struct{ name, method, path, body, version string }{
		{"updateAiPolicy", "PATCH", "/v1/ai-policy", `{"enabled": false}`, "/v1/ai-policy"},
		{"bindPrincipal", "POST", "/v1/principals/" + bea + ":bind", `{"identity_provider_id": "` + provider + `", "subject": "00u-bea"}`, "/v1/principals/" + bea},
		{"unbindPrincipal", "POST", "/v1/principals/" + bea + ":unbind", `{"reason": "Left the company"}`, "/v1/principals/" + bea},
	} {
		t.Run("person "+op.name, func(t *testing.T) {
			code, body, h := s.call(op.method, op.path, op.body, s.etag(t, op.version), 0, "pwd", "mfa")
			if code != 403 {
				t.Fatalf("status: got %d %v, want 403", code, body)
			}
			if body["code"] != "identity.step_up_unprovable" {
				t.Errorf("code: got %v, want identity.step_up_unprovable", body["code"])
			}
			if challenge := h.Get("WWW-Authenticate"); challenge != "" {
				t.Errorf("challenge: got %q, want none", challenge)
			}
		})
	}
	for _, a := range []pgtest.Actor{s.ten.Agent, s.ten.Service} {
		t.Run(a.Kind, func(t *testing.T) {
			code, body, _ := s.callAs(a, "PATCH", "/v1/ai-policy", `{"enabled": false}`, `"1"`, 0, "pwd", "mfa")
			if code != 403 {
				t.Fatalf("status: got %d %v, want 403", code, body)
			}
			if body["code"] != "identity.agent_not_allowed" {
				t.Errorf("code: got %v, want identity.agent_not_allowed", body["code"])
			}
		})
	}
}
