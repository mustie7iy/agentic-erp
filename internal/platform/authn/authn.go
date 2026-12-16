// Package authn authenticates requests: it verifies the OIDC bearer token
// against a trusted issuer (signature, issuer, audience, expiry) and reads
// the tenant from the token (ADR-0010, ADR-0014). Principal resolution needs
// the tenant's identity data and happens in the unit of work. Providers
// discovers the tenants' own identity providers lazily and caches their
// keys (ADR-0031).
package authn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// DefaultTenantClaim names the claim that carries the tenant id.
const DefaultTenantClaim = "tenant_id"

// DefaultRolesClaim names the claim that carries an operator's roles, a
// JSON array of strings or a space-separated string.
const DefaultRolesClaim = "roles"

// Operator roles (ADR-0027). A token without a roles claim holds every
// role in development and none in production (or any other environment);
// one with the claim holds what it lists (nothing when the claim is
// malformed), and RoleAdmin implies all.
const (
	RoleRead      = "erp:read"      // list and read tenants, cells, entries
	RoleProvision = "erp:provision" // provision tenants
	RoleOperate   = "erp:operate"   // suspend, resume, offboard, erase, rotate keys, freeze, move
	RoleAdmin     = "erp:admin"     // everything
)

// OperatorAllowed reports whether the operator's roles permit an operation
// that requires role. Nil roles mean the token had no roles claim and the
// verifier runs in development; the verifier never returns nil for a claim
// that is present, nor for an absent one outside development.
func OperatorAllowed(c reqctx.Claims, role string) bool {
	if c.Roles == nil {
		return true
	}
	for _, r := range c.Roles {
		if r == role || r == RoleAdmin {
			return true
		}
	}
	return false
}

// Issuer is a trusted identity provider.
type Issuer struct {
	URL         string `json:"issuer"`
	Audience    string `json:"audience"`
	TenantClaim string `json:"tenant_claim"` // default DefaultTenantClaim
	RolesClaim  string `json:"roles_claim"`  // operator issuers: the claim carrying the operator's roles (default DefaultRolesClaim)
}

type issuer struct {
	verifier    *oidc.IDTokenVerifier
	tenantClaim string
	rolesClaim  string
	// secondFactor are the acr and amr values that prove a second factor
	// in its tokens, as a registered provider's are (Static).
	secondFactor reqctx.MFA
}

// Environment is the deployment's environment as ERP_ENV names it
// (internal/platform/config). It decides what an operator token without a
// roles claim holds (ADR-0027).
type Environment string

// The environments.
const (
	Development Environment = "development"
	Production  Environment = "production"
)

// environmentHint tells the operator what to set when ERP_ENV is missing or
// unknown.
const environmentHint = "set ERP_ENV=development on a developer's machine or in tests, ERP_ENV=production everywhere else"

// CheckEnvironment checks ERP_ENV as read: development or production, and
// nothing else, not even empty. Every process that reads the environment
// (the server, the router, erp-web) checks it here, so they agree on the
// names. It lives here rather than in platform/config, which links the
// database pool, so that erp-web need not (ADR-0052 §7).
func CheckEnvironment(env string) error {
	switch Environment(env) {
	case Development, Production:
		return nil
	case "":
		return errors.New("ERP_ENV is required: " + environmentHint)
	}
	return fmt.Errorf("ERP_ENV %q must be development or production: %s", env, environmentHint)
}

// Verifier checks bearer tokens from the trusted issuers: the static ones
// configured for the deployment, and, with a registry, the identity
// providers tenants registered (ADR-0031).
type Verifier struct {
	issuers   map[string]issuer
	env       Environment
	registry  Registry
	providers *Providers
}

// Static is an issuer trusted with known keys instead of discovery (the
// development issuer).
type Static struct {
	Issuer Issuer
	Keys   oidc.KeySet
	// SecondFactor are the acr and amr values by which the issuer's tokens
	// prove a second factor, as a tenant's provider is registered with
	// them (ADR-0031), for the operations that ask for one (CheckStepUp);
	// its Required is ignored: a static issuer's tokens are not asked for
	// multi-factor on every request.
	SecondFactor reqctx.MFA
}

// New discovers each issuer's configuration and keys endpoint, and trusts
// the static issuers as given, for a deployment in env.
func New(ctx context.Context, env Environment, issuers []Issuer, static ...Static) (*Verifier, error) {
	if len(issuers)+len(static) == 0 {
		return nil, errors.New("authn: at least one trusted issuer is required")
	}
	return build(ctx, &Verifier{issuers: map[string]issuer{}, env: env}, issuers, static)
}

// NewRegistered is New with a registry of tenants' identity providers: a
// token of an issuer the deployment does not configure is trusted when the
// registry resolves its issuer and audience, for the registration's tenant,
// and verified with the keys providers fetches (ADR-0031). It may configure
// no issuer of its own.
func NewRegistered(ctx context.Context, env Environment, registry Registry, providers *Providers, issuers []Issuer, static ...Static) (*Verifier, error) {
	if registry == nil || providers == nil {
		return nil, errors.New("authn: a registry needs its identity providers' keys (Providers)")
	}
	return build(ctx, &Verifier{issuers: map[string]issuer{}, env: env, registry: registry, providers: providers}, issuers, static)
}

func build(ctx context.Context, v *Verifier, issuers []Issuer, static []Static) (*Verifier, error) {
	for _, s := range static {
		v.issuers[s.Issuer.URL] = issuer{verifier: oidc.NewVerifier(s.Issuer.URL, s.Keys, &oidc.Config{ClientID: s.Issuer.Audience}), tenantClaim: DefaultTenantClaim, rolesClaim: DefaultRolesClaim,
			secondFactor: reqctx.MFA{ACRValues: s.SecondFactor.ACRValues, AMRValues: s.SecondFactor.AMRValues}}
	}
	for _, is := range issuers {
		if is.Audience == "" {
			return nil, fmt.Errorf("authn: issuer %s: audience is required", is.URL)
		}
		provider, err := oidc.NewProvider(ctx, is.URL)
		if err != nil {
			return nil, fmt.Errorf("authn: issuer %s: %w", is.URL, err)
		}
		claim, roles := is.TenantClaim, is.RolesClaim
		if claim == "" {
			claim = DefaultTenantClaim
		}
		if roles == "" {
			roles = DefaultRolesClaim
		}
		v.issuers[is.URL] = issuer{
			verifier:    provider.Verifier(&oidc.Config{ClientID: is.Audience}),
			tenantClaim: claim,
			rolesClaim:  roles,
		}
	}
	return v, nil
}

// Verify checks a raw token of a tenant's principal and returns its claims.
// Failures are 401 problems that do not say which check failed beyond a
// short reason.
func (v *Verifier) Verify(ctx context.Context, raw string) (reqctx.Claims, error) {
	claims, s, err := v.verify(ctx, raw)
	if err != nil {
		return reqctx.Claims{}, err
	}
	tenant, err := uuid.Parse(s)
	if err != nil {
		return reqctx.Claims{}, problem.Unauthorized("The token does not name a tenant.").WithCause(err)
	}
	claims.TenantID = tenant
	return claims, nil
}

// VerifyOperator checks a raw token of a platform operator: the same checks
// as Verify, from a verifier built on the operator issuers, but the token
// must name no tenant, so a tenant's token is never an operator's.
func (v *Verifier) VerifyOperator(ctx context.Context, raw string) (reqctx.Claims, error) {
	claims, s, err := v.verify(ctx, raw)
	if err != nil {
		return reqctx.Claims{}, err
	}
	if s != "" {
		return reqctx.Claims{}, problem.Unauthorized("An operator token must not name a tenant.")
	}
	// The control planes' listeners see no operator's certificate, so a
	// bound token cannot be checked there: refused, not taken as a bearer
	// token (ADR-0033).
	if claims.CertThumbprint != "" {
		return reqctx.Claims{}, problem.Unauthorized("Certificate-bound operator tokens are not accepted on the control planes.")
	}
	return claims, nil
}

// verify checks signature, issuer, audience and expiry, and returns the
// claims without a tenant and the tenant claim as the token carries it.
func (v *Verifier) verify(ctx context.Context, raw string) (reqctx.Claims, string, error) {
	iss, auds, err := unverified(raw)
	if err != nil {
		return reqctx.Claims{}, "", problem.Unauthorized("The bearer token is malformed.").WithCause(err)
	}
	is, ok := v.issuers[iss]
	if !ok {
		return v.verifyRegistered(ctx, raw, iss, auds)
	}
	tok, err := is.verifier.Verify(ctx, raw)
	if err != nil {
		return reqctx.Claims{}, "", problem.Unauthorized("The bearer token is invalid or expired.").WithCause(err)
	}
	var claims map[string]any
	_ = tok.Claims(&claims) // the payload was decoded during verification
	s, _ := claims[is.tenantClaim].(string)
	var rs []string
	if raw, present := claims[is.rolesClaim]; present {
		rs = roles(raw)
	} else if v.env != Development {
		// Outside development an absent claim holds no role (ADR-0027,
		// amended): a production issuer that stops emitting roles must not
		// widen access. Nil, every role, is development's alone.
		rs = []string{}
	}
	c := reqctx.Claims{Issuer: iss, Subject: tok.Subject, Roles: rs, MFA: is.secondFactor}
	facts(&c, tok, claims)
	if err := confirmation(&c, claims); err != nil {
		return reqctx.Claims{}, "", err
	}
	return c, s, nil
}

// roles reads a present roles claim: a JSON array of strings, or one string
// of space-separated roles (the scope style). Only an absent claim means
// every role (ADR-0027); a malformed one (null, a number, an object, an
// array holding anything but strings) fails closed as no role at all, never
// nil, so a broken issuer cannot widen access.
func roles(v any) []string {
	out := []string{}
	switch c := v.(type) {
	case []any:
		for _, r := range c {
			s, ok := r.(string)
			if !ok {
				return []string{}
			}
			if s != "" {
				out = append(out, s)
			}
		}
	case string:
		out = append(out, strings.Fields(c)...)
	}
	return out
}

// unverified reads `iss` and `aud` to choose the verifier or the
// registration; nothing else is trusted before the signature is checked.
func unverified(raw string) (string, []string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", nil, errors.New("not a JWS compact token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", nil, fmt.Errorf("authn: decode token payload: %w", err)
	}
	var c struct {
		Iss string          `json:"iss"`
		Aud json.RawMessage `json:"aud"`
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return "", nil, fmt.Errorf("authn: parse token payload: %w", err)
	}
	var one string
	if json.Unmarshal(c.Aud, &one) == nil {
		return c.Iss, []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(c.Aud, &many); err != nil {
		return "", nil, fmt.Errorf("authn: token audience: %w", err)
	}
	return c.Iss, many, nil
}

// Middleware authenticates every request as a tenant's principal and puts
// the claims in its context. Requests without a valid bearer token get 401.
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return middleware(v.Verify, next)
}

// OperatorMiddleware authenticates every request as a platform operator
// (VerifyOperator) and puts the claims in its context.
func (v *Verifier) OperatorMiddleware(next http.Handler) http.Handler {
	return middleware(v.VerifyOperator, next)
}

// Bearer is the token of an Authorization header of the Bearer scheme,
// whose name is case-insensitive (RFC 9110 §11.1): the cell and the
// router read a header alike, so a request one takes the other takes too.
func Bearer(header string) (string, bool) {
	scheme, raw, ok := strings.Cut(header, " ")
	return raw, ok && strings.EqualFold(scheme, "Bearer") && raw != ""
}

func middleware(verify func(context.Context, string) (reqctx.Claims, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := Bearer(r.Header.Get("Authorization"))
		if !ok {
			problem.Write(w, r, problem.Unauthorized("A bearer token is required."))
			return
		}
		claims, err := verify(r.Context(), raw)
		if err != nil {
			problem.Write(w, r, problem.From(err))
			return
		}
		next.ServeHTTP(w, r.WithContext(reqctx.WithClaims(r.Context(), claims)))
	})
}
