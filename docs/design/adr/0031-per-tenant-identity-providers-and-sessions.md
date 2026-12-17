# ADR-0031: Per-tenant identity providers and sessions

**Status:** accepted (2026-10-16)

## Context
ADR-0010 lets tenants bring their own identity providers, but trust is
deployment-wide: every `ERP_OIDC_ISSUERS` entry may name any tenant through
a claim, which the issuer-and-subject binding (ADR-0010, amended
2026-10-14; F7) only contains. Tenant providers are discovered at startup,
so one unreachable provider stops a cell, and go-oidc's key set refetches
on every unknown key id without a timeout. Nothing enforces multi-factor
authentication, session lifetime or idle time. Principals that 000046 bound
to the development issuer `erp-dev` are refused outside development and
cannot be re-bound (T37).

## Decision
- **Registry.** Each tenant registers its identity providers in its own
  schema (`identity.identity_provider`, row-level security), administered
  by operators on the control plane; tenants do not administer them
  through the public API. An active (issuer, audience) belongs to one
  tenant: the registration, not a token claim, decides a token's tenant,
  and a registered tenant claim is a cross-check. Issuer and audience never
  change (a change is a new registration), a retired registration stays
  retired, and a tenant keeps at least one active provider. The router
  reads a projection (`directory.issuer`) that the cell writes as a claim
  at registration and reconciles in rounds; the claim makes the pair unique
  across cells. Lookups are cached for 30 s, so a retired provider may
  authenticate for up to that long.
- **Discovery and keys** are fetched lazily per issuer and cached:
  discovery 24 h, keys 1 h or the response's `Cache-Control` max-age within
  5 min to 24 h. An unknown key id refreshes at most once a minute per
  issuer, concurrent requests sharing one fetch; every fetch has a 5 s
  timeout and a 1 MiB limit; issuers are https, and in production no
  fetch reaches a loopback, private or link-local address. An unreachable
  provider with no cached keys is 503, not 401; old keys stay until a fetch
  succeeds.
- **Multi-factor.** The tenant's policy (`identity.auth_policy`) says
  whether people must prove multi-factor; each provider says how it proves
  it, by `acr` values or `amr` values (RFC 8176). A policy requiring it
  while a provider can prove neither is refused. A person's token that
  proves neither is answered with the step-up challenge of RFC 9470.
  Services and agents are exempt.
- **Sessions.** A session is one authentication at the provider: its `sid`,
  or its subject and `auth_time`. Its absolute lifetime runs from
  `auth_time` (or its first sighting); its idle time from a server-side
  `identity.session` row, touched in a transaction of its own at most once
  a minute per replica. An ended session never resumes, so a refreshed
  token cannot revive it. A person's token with neither `auth_time` nor
  `sid` is refused. Session starts and ends are audited; sessions publish
  no events and are not exported, imported or fingerprinted. Defaults:
  12 hours absolute (15 minutes to 24 hours), 30 minutes idle (5 minutes to
  8 hours, never above the lifetime), multi-factor not required.
- **Operators** need `erp:admin` to register, change or retire providers,
  change the policy and bind principals; `erp:read` lists and reads them.
  An operator binds an unbound principal (one whose issuer is no active
  provider of its tenant, `erp-dev` included) to a provider and subject,
  one principal at a time.
- **Startup.** Production refuses `ERP_OIDC_ISSUERS` (trust for every
  tenant), requires `ERP_OPERATOR_ISSUERS`, and refuses to start while an
  active tenant has no active provider. Development keeps the shared
  issuers and `erp-dev`.

## Alternatives
- **Registry in the global directory only:** outside the tenant's export
  and audit chain; cells would depend on the directory to authenticate.
- **Global issuers with a per-tenant allow-list:** one trust list for every
  tenant still, and the tokens of enterprise providers, which carry no
  tenant id of ours, could not be routed.
- **Stateless sessions only:** cannot enforce an idle timeout. Opaque
  tokens with introspection: a call to the provider on every request.
- **Session revocation through the API:** deferred; the session table can
  end a session as revoked when it is needed. *Amended by T73b (ADR-0052
  G9):* `endCurrentSession` (`POST /v1/sessions/current:end`) ends the
  token's own session as `revoked`, audited, and its tokens get 401
  `identity.session_revoked`; every person holds its permission
  (`identity.session.end`, `authz.PersonsOwn`). The replica that ends it
  forgets having seen it; the others refuse it at their next look at the
  session, within `TouchEvery` (a minute). Ending another person's
  sessions stays an administrator's question for later.

## Consequences
- One cached lookup per request on the cell (as `erp_control`) and on the
  router; about one session write per minute per active person per replica.
- Tenants' providers must put `auth_time` or `sid` in people's tokens.
- The (issuer, audience) unique index is the one key in a tenant schema not
  led by `tenant_id`: the pair decides the tenant. The registry, like the
  rest of the identity context, has no foreign key into `tenancy`.
- Amends ADR-0010 (trust per tenant), ADR-0015 and ADR-0027 (operations
  and their roles), ADR-0021 (sessions not exported) and ADR-0022 (the
  router resolves the tenant by issuer).
- Built in steps T37a–T37h (07-transition §7.6).

## Amendment (2026-10-16, T37d)

A token's issuer and audiences are looked up before its signature is
checked, so the verifier first refuses (401, no lookup) any that no
registration could hold: an issuer that is not an http(s) URL of at most
512 characters, or other than one to eight audiences of 1 to 255
characters. The cell resolves the rest against its registrations and the
router against the directory's claims, each behind a cache of 30 s that
holds at most 10,000 answers (expired ones dropped first). An issuer no
tenant registered still costs one lookup per cache period, where it cost
none before; the rate limits apply only after authentication.

## Amendment (2026-10-16, T37e)

The tenant's multi-factor rule and session rule reach the verifier with
the cached registration, so a change of the policy, or of a provider's
`acr`/`amr` values, takes effect within the cache period (30 s per
replica), like a retirement. A shared lookup of the registry is bounded by
its own deadline (5 s), so a lookup stuck on a connection fails the
requests waiting on it in time. `acr` and `amr` values are printable ASCII
without spaces, since `acr_values` is a space-separated list (RFC 9470).

## Amendment (2026-10-16, T37f)

The session check runs before the request's transaction and finds the
token's principal in a transaction of its own, so a request never holds
one connection while it waits for another; a replica remembers a sighting
per tenant, principal and session, never per session key alone. A session
nobody returns to is ended by the sweeper once it is idle longer than any
tenant allows (8 hours), audited, so every session's end is recorded.
Ended sessions are deleted after a week, except those keyed by `sid`
alone: a token refreshed at the provider carries the same `sid` and no
`auth_time` to tell it is old, so the ended row, kept 90 days, is what
refuses it. A provider that keeps a `sid` alive longer must put
`auth_time` in its tokens. An `auth_time` ahead of the cell's clock starts
the session no later than now.

## Amendment (2026-10-16, T37g and T37h)

A registration is checked before its issuer is fetched, and the probe of
the discovery document runs inside the registration's transaction, after
its key is claimed, so a retry replays without probing; the probe's
timeout (5 s) must stay well within the write timeout (1 minute).
Provisioning claims the issuer in the global directory last, right before
its commit, so the claim grace (5 minutes) covers it. Production refuses
`ERP_OIDC_ISSUERS`, requires `ERP_OPERATOR_ISSUERS`, and refuses to start
while an active tenant has no active identity provider, naming them.

**Amended 2026-10-16 (T38d, ADR-0033).** A registration says whether the
provider binds its tokens to the client's certificate
(`certificate_bound_tokens`, migration 000058, false by default); in
production agents are accepted only from a provider that does.

## As built (idpbind, 2026-12-15)

The product owner decided on 2026-12-15 that the workspace lets a tenant
administrator bind a person to the tenant's identity provider (the open
question of ADR-0085 As built (batch 123)). Decided by default, for him to
overrule:

- **Tenant API, contract first.** `bindPrincipal` (`POST
  /v1/principals/{id}:bind`, provider and subject), `unbindPrincipal`
  (`POST /v1/principals/{id}:unbind`, with a reason) and
  `listIdentityProviders` (`GET /v1/identity-providers`: the active
  providers' id, issuer and registration time, under
  `identity.access.read`; audience, claims and web client stay the
  operators'). The writes are `x-agent: false`, need `If-Match` and an
  `Idempotency-Key`, and are audited and published in their transaction
  (`PrincipalBound`, and the new `PrincipalUnbound` with the previous
  issuer; neither carries a subject).
- **Its own permission.** `identity.principal.bind` (migration 000586),
  granted to no role by the migration: binding decides who signs in as
  whom, more than managing access does. A tenant provisioned from now on
  gets it in its first administrator's role, which holds every
  permission, so the walkthrough's and the try-out's Ada has it; an
  existing tenant grants it deliberately.
- **People only.** Agents and services stay the operators' to bind (422
  `identity.not_a_person`).
- **Nobody binds or unbinds themselves** (409 `identity.cannot_bind_self`),
  stricter than the control plane, whose operators are not principals.
- **No escalation.** The caller may not bind or unbind a person holding,
  today or later, a permission the caller may not use today (not held
  through an active role, or barred by a segregation-of-duties rule in
  force pairing it with another the caller holds, as authorization bars
  both), or company access the caller lacks (403
  `identity.bind_exceeds_access`): binding a more powerful person's
  sign-in to a subject the caller controls would give the caller that
  power. A grant made meanwhile to the person's existing roles is not
  serialized with the binding.
- **No second approver.** Nor may the caller bind or unbind a person
  holding, today or later, a permission that decides approvals (403
  `identity.bind_approver`): bound to a subject the caller controls, that
  person would let the caller approve their own requests, beating every
  four-eyes rule that compares principals. Approvers stay the operators'
  to bind.
- **What the check does not cover (for the product owner).** It runs when
  the binding changes. Whoever also manages access can bind a person
  holding nothing and grant them roles afterwards; that is no new power:
  `createPrincipal` already lets such an administrator create a person
  with any subject at their own issuer and grant roles. A segregation-of-
  duties rule between `identity.principal.bind` and
  `identity.access.manage`, an approval of the binding by a second
  administrator, or a notice to the person bound would narrow it; none is
  built, and the step-up below does not close it. The product owner chose
  the rule (2026-12-17; As built: binding apart from access, below): it is
  the tenant's to make, as every rule is, and the story makes it.
- **Only the caller's tenant.** The provider and person are read under the
  tenant's row-level security; another tenant's provider is 422
  `request.reference_not_found`, another tenant's person 404. A subject
  is unique per tenant and issuer (`principal_issuer_subject`), so 409
  `identity.subject_taken` says nothing of other tenants.
- **The domain code is the control plane's.** `identity.BindPrincipal`
  gained an `ifMatch` hook, run on the locked row, through which the
  tenant API adds its checks; the lock order (provider, then principal,
  `FOR UPDATE`) is unchanged. Unbinding locks the principal alone.
- **Unbinding clears subject and issuer.** 000586 drops 000002's check that
  a person or service has a subject; its down migration refuses while an
  unbound one exists. The control plane lists such a person as unbound;
  binding them again restores sign-in.
- **No approval.** The write takes effect at once, on a fresh sign-in
  with a second factor: `bindPrincipal` and `unbindPrincipal` are marked
  `x-step-up` (As built: step-up, below).

The Users page shows how a person signs in, with **Bind to an identity
provider** (or **Replace the binding**) and **Remove the binding**, a
danger with its reason; walkthrough step 171 (`step_signin_binding`)
registers the try-out's sign-in stand-in as Maple's provider, binds a new
person, reads the binding back, removes and restores it, and is refused
binding Ada herself and Carla, who decides approvals.

## As built: step-up before access changes (2026-12-15, product owner)

The product owner decided (2026-12-15, security posture) that granting a
role, blocking a user and changing the AI policy need a fresh sign-in with
a second factor. The API enforces it (ADR-0052 §5 and §7: the web only
reacts):

- **Marked in the contract.** `x-step-up: true` on `createRoleAssignment`,
  `blockPrincipal`, `updateAiPolicy`, (batch 126, once idpbind was
  built) `bindPrincipal` and `unbindPrincipal`, and (product owner
  2026-12-17, batch 128) `endRoleAssignment`, `endCompanyAccess`,
  `grantRolePermission`, `endRolePermission`, `createSodRule` and
  `endSodRule`; `api/spec.go` reads it
  (`Operation.StepUp`) and refuses it without `x-agent: false`. Marking
  another operation is one line.
- **One check, in the authorizer.** `authz.Authorizer.AuthorizeEntity`
  calls `authn.CheckStepUp` for a marked operation, after the permission
  and segregation-of-duties checks (only a person who may perform the
  operation is sent to sign in again) and before the handler (a refusal
  changes nothing). The unit of work, where `CheckMFA` runs, does not know
  the operation; the authorizer is the one place that does.
- **The rule.** The token's `auth_time` is within the window (it is
  absent, or ahead of the clock beyond the skew: refused), give or take
  two minutes of clock skew (`authn.StepUpSkew`, erp-web's), and its `acr`
  or `amr` is one of the registration's values, whether or not the tenant
  requires multi-factor of every request. Not met: 401
  `identity.step_up_required`, `WWW-Authenticate: Bearer
  error="insufficient_user_authentication", max_age="<seconds>"` and the
  registration's `acr_values` when it has any, as `CheckMFA` answers. A
  registration with neither acr nor amr values can prove no factor: 403
  `identity.step_up_unprovable`, no challenge (fail closed, never a sign-in
  loop); an operator adds the values to the registration.
- **Principals.** A person is held to the rule. Agents and services are
  refused 403 `identity.agent_not_allowed` (the operations are
  `x-agent: false`, and the authorizer refuses them on a step-up operation
  even so). Work in the process acting as a person has no token and is
  refused. The rule applies to tenants' tokens on the public API only; the
  control planes' operator operations are not marked.
- **Configuration.** `ERP_STEP_UP_MAX_AGE`, 1m to 15m, required in
  production (startup fails without it), 5m by default in development; the
  cell chart sets 5m. `ERP_STEP_UP_SECOND_FACTOR=required` (default) or
  `optional`, which production refuses and which in development lets a
  fresh sign-in alone pass for a provider that can prove no factor (no
  script sets it: the try-out runs with `required` since its stand-in
  proves a factor, below). A server wired without a window
  answers the marked operations 500, never a pass.
- **Audit and logs.** The change's audit entries record the sign-in in
  `detail.authentication`: `auth_time` (RFC 3339), `acr`, `amr`
  (`audit.Authenticated`; ADR-0011). A refusal writes no audit row; it is
  logged as `step-up refused` with the operation, code, tenant and
  principal, as a refused certificate binding is.
- **Development.** The development issuer is registered with the amr value
  `mfa` as its second factor, and its tokens show `auth_time` now and
  `amr: ["pwd", "mfa"]` unless the mint request says otherwise
  (`auth_age_seconds`, `amr`; `erp token -auth-age -amr`). The walkthrough
  mints a fresh token right before each step-up operation, as a person
  signs in again.

Decided by default, for the product owner to overrule: "role grant" is
assigning a role to a user (`createRoleAssignment`) only, not ending one
or granting a permission to a role; a provider that can prove no second
factor is refused (fail closed) rather than accepting freshness alone
where the tenant does not require multi-factor; the window is 5 minutes,
fixed per deployment rather than per tenant. The further operations the
plan recommended (ending role assignments, company access, role
permissions, roles, SoD rules, principals, webhooks, connectors,
operators' actions) stay unmarked until he decides. Binding a person to
the identity provider and removing the binding were marked when idpbind
had built them (batch 126): both decide who signs in as whom, as the plan
listed; their 401 and 403 were declared already, so the contract gained
no response. The web keeps the form across the sign-in and returns to
its own page, filled in and not sent (step 2, ADR-0052 As built:
step-up).

Step 3 (batch 126), the try-out and its evidence:

- **The stand-in proves a second factor.** The try-out's sign-in service
  (`signinstub`, on the tests' identity provider `authntest`) asks, when
  an authorization request carries `max_age` or `acr_values`, for the
  second factor on a page of its own after the person is chosen
  (**Confirm second factor**; nothing is checked, as nothing is on the
  picker); confirmed, its tokens show the sign-in at that moment
  (`auth_time`) and `amr: ["pwd", "mfa"]`. A sign-in that asks neither is
  as before, with no `amr`. It issues no `acr`: the try-out's provider is
  registered with amr values only, so the API's challenge never names acr
  values. `scripts/try-it.sh` registers it with `amr_values: ["mfa"]` and
  no longer sets `ERP_STEP_UP_SECOND_FACTOR=optional`: the try-out runs
  the production rule. Nothing in erp-server's or erp-web's configuration
  checks changed; the stand-in stays test support, built by no image.
- **Evidence.** `TestStepUpInTheBrowser` (`internal/web/e2e`) grants a
  role and changes the AI policy in a browser on a stale sign-in under
  the production rule: sent to sign in, the second factor confirmed, back
  on the form's page filled in and not sent, then submitted and done.
- **Long evaluation runs.** A live run of `erp eval` mints the tenant
  administrator's token again once it is 30 seconds old (`liveTenant.Admin`,
  by the run's clock), so a step-up call in a case's setup after the
  window shows a recent sign-in.

## As built: more access changes behind the step-up (2026-12-17, product owner)

The product owner extended the step-up (2026-12-17) to exactly these:
ending a role assignment (`endRoleAssignment`), ending a company access
(`endCompanyAccess`), granting a permission to a role and ending one
(`grantRolePermission`, `endRolePermission`), and creating and ending a
segregation-of-duties rule (`createSodRule`, `endSodRule`). Each was
`x-agent: false` and declared 401 and 403 already, so marking them is
`x-step-up: true` alone: no response changes and nothing goes into
`api/breaking-accepted.txt` (batch 126's precedent for `bindPrincipal`).
Granting company access, creating or updating roles and people,
webhooks, connectors and operators' actions stay unmarked, as decided;
approvers stay unbindable.

- **Web.** The six forms (a person's role end and company end, a role's
  permission grant and end, a new rule and a rule's end) keep their draft
  across the sign-in as batch 126's do (ADR-0052 As built: step-up).
- **Walkthrough.** Step 172 (`step_step_up`, `step_up_changes`) has each
  of the six refused on a pass ten minutes old and made on a fresh sign-in
  with a second factor, on a trial role, Bea's company access and a trial
  rule, every end from tomorrow on; `api` re-mints the caller's token
  before each of them elsewhere in the story.
- **Evidence.** `TestStepUpOperations` (`internal/app`) covers each
  operation's refusals and its audited sign-in; `TestStepUpUserForms` and
  `TestStepUpRoleForms` (`internal/web`) each form's kept draft and its
  "changed meanwhile" case; the browser suite runs the six forms' round
  trips on the step-up stack (`TestRoundTripsOfAccessBehindStepUp`), and
  `TestStepUpInTheBrowser` sends a new rule on a stale sign-in.

## As built: binding apart from access (2026-12-17, product owner)

The product owner asked for a segregation-of-duties rule between binding
a person to the identity provider (`identity.principal.bind`) and
granting roles (`identity.access.manage`, under which every role and
company grant is made). Rules are the tenant's own data (`createSodRule`,
pairs of permissions, ADR-0010); there is no built-in list. Decided by default, for him
to overrule:

- **No rule for a new tenant.** A new tenant's first administrator holds
  every permission (`identity.GrantEveryPermission`), so a rule seeded at
  provisioning would be broken from its first day; nothing is seeded, and
  every tenant has none until it makes its own. The pilot's
  administrators make it as the story does.
- **The story makes it (step 173, `step_bind_sod`).** Ada holds both
  through `tenant_admin`: the rule is refused (409 `identity.sod_conflict`)
  naming her. As step 83 does for payment release, `tenant_admin`'s
  `identity.principal.bind` ends tomorrow and the rule is in force from
  then. A new role, `identity_binder` (the shared reads,
  `identity.access.read`, `identity.principal.bind`), goes to Ivan
  Identity; giving him `tenant_admin` as well is refused naming him, and
  he binds Noor, a person joining with no roles yet. Since the binder may
  bind only people holding nothing beyond his own access (No escalation,
  above), he binds new people before their roles are granted; a person
  holding more is bound by an operator, as approvers are.
- **The try-out.** From the day after the story, Ada binds nobody;
  Ivan Identity does (docs/try-it.md §16).
