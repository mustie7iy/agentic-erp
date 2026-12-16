package authn

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// StepUp is the deployment's rule for the operations that ask a person to
// have signed in again, with a second factor, just before (x-step-up;
// ADR-0031 As built, product owner 2026-12-15): granting a role, blocking
// a principal, changing the AI policy.
type StepUp struct {
	// MaxAge is how long ago the person may have authenticated at the
	// provider (ERP_STEP_UP_MAX_AGE); zero refuses every such operation.
	MaxAge time.Duration
	// FactorOptional lets a fresh sign-in alone pass where the provider is
	// registered with no acr or amr value that proves a second factor
	// (ERP_STEP_UP_SECOND_FACTOR=optional, development only). A provider
	// registered with such values still has to show one.
	FactorOptional bool
}

// StepUpSkew is how far the provider's clock may be from the cell's when
// auth_time is judged: erp-web allows a provider's clock the same.
const StepUpSkew = 2 * time.Minute

// errNoStepUpWindow fails a step-up operation closed on a server wired
// without a window: a missing security setting is never a pass.
var errNoStepUpWindow = errors.New("authn: no step-up window is configured (ERP_STEP_UP_MAX_AGE)")

// CheckStepUp applies the step-up rule to a person's token at now. The
// token must show an authentication (auth_time) no longer than rule.MaxAge
// ago, give or take StepUpSkew, and a second factor proved by the acr or
// amr values the person's provider is registered with, whether or not the
// tenant requires multi-factor authentication. Otherwise the answer is 401
// identity.step_up_required with the challenge of RFC 9470: the maximum
// age, and the acr values to ask for when the provider has them. A
// provider registered with neither acr nor amr values can prove no second
// factor, so signing in again would not help: 403
// identity.step_up_unprovable, unless rule.FactorOptional.
func CheckStepUp(c reqctx.Claims, rule StepUp, now time.Time) error {
	if rule.MaxAge <= 0 {
		return errNoStepUpWindow
	}
	provable := len(c.MFA.ACRValues) > 0 || len(c.MFA.AMRValues) > 0
	if !provable && !rule.FactorOptional {
		return problem.Forbidden("identity.step_up_unprovable",
			"This action needs a sign-in with a second factor, which the identity provider's registration cannot show: it names no acr or amr value proving one. An operator adds them to the registration.")
	}
	fresh := !c.AuthTime.IsZero() && !c.AuthTime.After(now.Add(StepUpSkew)) && now.Sub(c.AuthTime) <= rule.MaxAge+StepUpSkew
	if fresh && (!provable || secondFactor(c)) {
		return nil
	}
	seconds := strconv.FormatInt(int64(rule.MaxAge/time.Second), 10)
	challenge := `Bearer error="insufficient_user_authentication", error_description="A recent sign-in with a second factor is required.", max_age="` + seconds + `"`
	if len(c.MFA.ACRValues) > 0 {
		challenge += `, acr_values="` + quoted.Replace(strings.Join(c.MFA.ACRValues, " ")) + `"`
	}
	p := problem.New(http.StatusUnauthorized, "identity.step_up_required", "Recent sign-in required",
		"This action needs a sign-in with a second factor within the last "+seconds+" seconds; sign in again at the identity provider and retry.")
	p.Header = http.Header{"Www-Authenticate": {challenge}}
	return p
}

// secondFactor reports whether the token proves a second factor by the
// provider's registered values: its acr is one of the acr values, or its
// amr holds one of the amr values.
func secondFactor(c reqctx.Claims) bool {
	return (c.ACR != "" && slices.Contains(c.MFA.ACRValues, c.ACR)) ||
		slices.ContainsFunc(c.AMR, func(m string) bool { return slices.Contains(c.MFA.AMRValues, m) })
}
