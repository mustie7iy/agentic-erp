# ADR-0008: Optimistic locking and idempotency keys

**Status:** proposed

## Context
Many users and agents act on the same documents; networks retry requests.
Double-posting an invoice or payment is unacceptable.

## Decision
- Every mutable aggregate root has `version integer`. Updates use
  `WHERE id = $1 AND version = $2`; the API exposes it as an ETag and requires
  `If-Match` on updates and state transitions (412 on mismatch).
- Every non-safe request requires an `Idempotency-Key` header. The key,
  request hash and stored response are kept per tenant for 7 days in
  `platform.idempotency_key`; a repeat returns the stored response, a key
  reused with a different body returns 422.

## Alternatives
- **Pessimistic locks held across user think time:** blocks others, leaks locks.
- **Idempotency only for payments:** inconsistent client experience.

## Consequences
- Clients must handle 412 by re-reading; agents get it as a tool error.
- Retries are always safe.

## As built: a retryable answer leaves the key free (review:T57f)

The unit of work stores a failed answer with the key only when it is a
business outcome: 404, 409, 410 or 422, the result of running the request
against the current state, which a retry would meet again. An answer that
carries `Retry-After` is not one, whatever its status: it says the same
request may succeed later, so storing it would replay it, forever, to the
very retry it invites. The 409 `request.in_progress` of a lock timeout
(55P03) was such an answer and was stored; it now leaves the key unstored
and rolls back like a rejection of the request itself (400, 401, 403, 412,
413, 428, 429) and a 5xx, so the retry with the same key runs. The same
holds for every problem that sets `RetryAfter`: the 503s of a
serialization failure or deadlock (40001, 40P01), a statement timeout
(57014), a failover (25006), a lost connection or the request's deadline,
the 429s of the rate limits and of the agents' model budget, and any
other answer a handler gives `RetryAfter`. One property decides, in one
place (`uow.businessOutcome`): the answer's `Retry-After` header, which
`problem.Write` sets from `RetryAfter`. A retryable answer records no
refusal (ADR-0046): it refused nothing. `TestRetryableAnswersLeaveTheKey`
covers each class and `TestLockTimeoutRetryRuns` a real lock timeout; a
409 without `Retry-After` is stored and replayed as before
(`TestErrorsKeepTheAnswerNotTheChanges`).

## As built: checks across rows run under a lock that spans them (review:batch77)

A check that reads rows the request does not lock is write skew when two
requests can each pass it before the other commits. Three were found and
now take a lock both requests share before checking, each with a test
racing two transactions (`apitest.Race`): moving an org unit takes the
legal entity's tree lock (`tenancy.org_unit_tree`) before its cycle check,
and holds its own row `FOR NO KEY UPDATE`, as the update takes, so a move
under it (whose foreign key holds it `FOR KEY SHARE`) and its own move do
not deadlock; the agent-approval check of a role
assignment or a permission grant runs after the tenant's
segregation-of-duties lock (`identity.lockGrants`), as the SoD check did;
and blocking a principal locks the principal and the actor in id order and
refuses an actor blocked meanwhile (403 `identity.principal_blocked`), so
two administrators blocking each other leave one active; an actor blocking
itself takes its row `FOR UPDATE` at once (refused 409), since two such
requests sharing the row and then upgrading would deadlock.

## As built: a JSON body is compared in its canonical form (review:batch123)

"The same body" was the same bytes: the hash kept with a key was of the
method, the URL and the body as sent. A client that encodes a free-form
object from a map writes its members in no fixed order (the generated
Go client does, for a connector's settings, a change request's proposed
configuration and the AI policy's routes), so the same request sent
again under its key was refused `request.idempotency_key_reused`
instead of being replayed. The unit of work now compares a body sent as
JSON (`application/json` or a `+json` type) in a canonical form
(`uow.canonicalJSON`): its insignificant whitespace removed and each
object's members in the byte order of their keys as sent. Nothing else
is normalised, so what counts as the same request widens by member
order and whitespace alone: a string or a number keeps its bytes (no
unescaping, no float64 round trip: `1` and `1.0`, or two integers past
2^53 a float64 cannot tell apart, stay different), arrays keep their
order, and a body that is not JSON, is not sent as JSON, is not UTF-8
(a decoder reads different invalid bytes as one U+FFFD), nests deeper
than 32 objects or arrays, or has an object naming a key twice as a
decoder may read keys (escapes decoded, case folded as `encoding/json`
matches a struct's fields) is compared by its bytes, as before. The
depth bound keeps the cost linear: each object level copies its
members into its parent, so a 5 MB body nested 9,000 deep took seconds
of CPU before the unit of work had admitted the caller (review round 1);
no form nests so deep.

The fix is the API's, not the web client's (sorting the generated
client's maps): it holds for every client, an agent's or an
integration's included, and api/gen stays generated.

The canonical hash is taken under a tag no method can spell (a NUL),
so it never equals a hash of bytes. A key is the same request when the
stored hash is either the canonical one or the bytes' one; the bytes'
hash matches only a request byte for byte the same, which was always
the rule. That keeps the keys recorded before the change, whose stored
hash is of the bytes, working: a retry of the same bytes is replayed, a
reordered one refused as before; no migration, and a key recorded after
the change holds the canonical hash. `TestJSONBodyComparedCanonically`,
`TestKeyRecordedBeforeCanonicalHashing`, `TestCanonicalJSON` and
`FuzzCanonicalJSON` (in `make fuzz`) cover it; the web's resend tests
(`TestConnectors`, `TestChangeRequests`, `TestAgentAdminPolicyResent`)
send each form eight times and each failed before. The control plane's
key (`control|`, 04 §4.15) is compared the same way since canon2 (next
section).

## As built: the control plane's key is compared as the unit of work compares it (canon2, po:2026-12-14)

`createTenant`'s `configuration` is a free-form object too, so the
control plane's own key (`control|`, kept with the tenant it created,
04 §4.15) now uses the unit of work's comparison rather than a copy of
it: `uow.FingerprintOf` (method, URL as sent, Content-Type, body) gives
the hash stored with the key and the hash of the bytes, and
`uow.Fingerprint.Same` accepts either, exactly as for a tenant's key.
`controlplane.readBody` fingerprints the request, so the identity
provider's registration, which shares it, compares the same way. The
guarantees are batch 124's: nothing looser than member order and
whitespace (`1` and `1.0` differ), the same fallbacks to the bytes, and
a key recorded before the change, whose stored hash is of the bytes,
still replays a byte-identical request: no migration.

A key in flight across the change: provisioning writes its key only
with the tenant, in one transaction, so there is no in-progress
provisioning row; a key the old code completed holds the bytes' hash
and keeps its old meaning. A registration's key is claimed
`in_progress` first; a retry waits on that row, then compares by
`Same`, so a claim the old code made matches the same bytes. During a
rolling deployment a key the new code recorded from JSON holds the
canonical hash, which the old code (bytes only) refuses as
`request.idempotency_key_reused` even for the same bytes: refused, never
created twice, and gone once the old code is.

A retry under a new key is a new request. A tenant's name was not unique
then (`tenancy.tenant` had no key on it, and there is no slug), so a second
tenant of the same name was created, unless the request named the same
identity provider, whose issuer and audience are unique across tenants
(`identity_provider_issuer_audience`, 409 `identity.provider_taken`).
Since po:2026-12-15 a live tenant's name is unique in the cell, so such a
retry is refused with 409 `tenancy.tenant_name_taken` (ADR-0015 As built,
tenant names).
`TestTenantCreationComparedCanonically` and
`TestTenantKeyRecordedBeforeCanonicalHashing` cover it, and
`TestIdentityProvidersThroughTheControlPlane` replays a reordered
registration. The contract's `Idempotency-Key` descriptions (the API's
and the control plane's) say what is compared.
