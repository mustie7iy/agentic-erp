package authn_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/authn"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestCheckStepUp: a step-up operation needs an authentication no older
// than the window give or take the skew, with a second factor the
// provider's registered values prove, whether or not the tenant requires
// multi-factor; a provider that can prove none is refused outright unless
// development lets freshness alone pass.
func TestCheckStepUp(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	window := 5 * time.Minute
	rule := authn.StepUp{MaxAge: window}
	values := reqctx.MFA{ACRValues: []string{"urn:loa:2", `say "hi"`}, AMRValues: []string{"mfa", "hwk"}}
	at := func(age time.Duration) time.Time { return now.Add(-age) }
	person := func(age time.Duration, acr string, amr ...string) reqctx.Claims {
		return reqctx.Claims{MFA: values, AuthTime: at(age), ACR: acr, AMR: amr}
	}
	for _, c := range []struct {
		name   string
		claims reqctx.Claims
		rule   authn.StepUp
		status int
		code   string
	}{
		{"fresh, by an amr", person(time.Minute, "", "pwd", "hwk"), rule, 0, ""},
		{"fresh, by an acr", person(time.Minute, "urn:loa:2"), rule, 0, ""},
		{"fresh, multi-factor not required of every request", reqctx.Claims{MFA: reqctx.MFA{Required: false, AMRValues: []string{"mfa"}}, AuthTime: at(0), AMR: []string{"mfa"}}, rule, 0, ""},
		{"fresh, multi-factor required of every request", reqctx.Claims{MFA: reqctx.MFA{Required: true, AMRValues: []string{"mfa"}}, AuthTime: at(0), AMR: []string{"mfa"}}, rule, 0, ""},
		{"at the window and the skew", person(window+authn.StepUpSkew, "", "mfa"), rule, 0, ""},
		{"a second past the window and the skew", person(window+authn.StepUpSkew+time.Second, "", "mfa"), rule, 401, "identity.step_up_required"},
		{"stale", person(time.Hour, "", "mfa"), rule, 401, "identity.step_up_required"},
		{"ahead of the clock within the skew", person(-authn.StepUpSkew, "", "mfa"), rule, 0, ""},
		{"ahead of the clock beyond the skew", person(-authn.StepUpSkew-time.Second, "", "mfa"), rule, 401, "identity.step_up_required"},
		{"no auth_time", reqctx.Claims{MFA: values, AMR: []string{"mfa"}}, rule, 401, "identity.step_up_required"},
		{"fresh without a second factor", person(0, "urn:loa:1", "pwd"), rule, 401, "identity.step_up_required"},
		{"fresh with nothing named", person(0, ""), rule, 401, "identity.step_up_required"},
		{"a provider that proves no factor", reqctx.Claims{AuthTime: at(0), AMR: []string{"mfa"}}, rule, 403, "identity.step_up_unprovable"},
		{"a provider that proves no factor, stale too", reqctx.Claims{AuthTime: at(time.Hour)}, rule, 403, "identity.step_up_unprovable"},
		{"no token: work in the process", reqctx.Claims{}, rule, 403, "identity.step_up_unprovable"},
		{"development: freshness alone where no factor is provable", reqctx.Claims{AuthTime: at(time.Minute)}, authn.StepUp{MaxAge: window, FactorOptional: true}, 0, ""},
		{"development: stale where no factor is provable", reqctx.Claims{AuthTime: at(time.Hour)}, authn.StepUp{MaxAge: window, FactorOptional: true}, 401, "identity.step_up_required"},
		{"development: a provable factor is still asked for", person(0, "", "pwd"), authn.StepUp{MaxAge: window, FactorOptional: true}, 401, "identity.step_up_required"},
		{"no window", person(0, "", "mfa"), authn.StepUp{}, 500, "platform.internal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := authn.CheckStepUp(c.claims, c.rule, now)
			if c.status == 0 {
				if err != nil {
					t.Errorf("got %v, want accepted", err)
				}
				return
			}
			p := problem.From(err)
			if p.Status != c.status || p.Code != c.code {
				t.Fatalf("got %d %s, want %d %s", p.Status, p.Code, c.status, c.code)
			}
			challenge := p.Header.Get("WWW-Authenticate")
			if c.status != http.StatusUnauthorized {
				if challenge != "" {
					t.Errorf("challenge: got %q, want none: signing in again cannot help", challenge)
				}
				return
			}
			if !strings.HasPrefix(challenge, `Bearer error="insufficient_user_authentication"`) || !strings.Contains(challenge, `max_age="300"`) {
				t.Errorf("challenge: got %q, want the RFC 9470 error with max_age=\"300\"", challenge)
			}
			if len(c.claims.MFA.ACRValues) > 0 && !strings.Contains(challenge, `acr_values="urn:loa:2 say \"hi\""`) {
				t.Errorf("challenge: got %q, want the provider's acr values, quoted", challenge)
			}
			if len(c.claims.MFA.ACRValues) == 0 && strings.Contains(challenge, "acr_values") {
				t.Errorf("challenge: got %q, want no acr_values: the provider has none to ask for", challenge)
			}
		})
	}
}
