# ADR-0021: Offboarding lifecycle: export to locked storage, grace period, erasure

**Status:** proposed

## Context
Offboarding has been a status since T11: the tenant's requests are refused
and nothing is deleted (03-data-model: lifecycles instead of deletes). A
tenant that leaves still has a right to its data and a right to have it
removed; a cell should not carry departed tenants' rows and objects
forever; and the platform's own rules (append-only tables, forced
row-level security, a hash-chained audit trail) must survive the one
deletion they were built to prevent.

## Decision

**Three stages, recorded on the tenant row.** Offboarded → exported
(`exported_at`, `export_ref`, `erase_after`) → erased (`erased_at`). The
tenant row never goes: it is the record that the tenant existed and what
became of its data.

**Export first, to locked objects.** The offboarding worker writes every
table of the tenant (every table with a `tenant_id`, partitioned parents
rather than partitions) as JSON Lines under
`tenants/<id>/exports/<offboarding time>/`, with a manifest listing each
table, its rows and the hash of its file, and the audit chain head at the
time. Objects are locked for the retention period like audit anchors. The
export is keyed by the offboarding time and written once: a round that
stored objects but did not get to record itself finds them and describes
what is stored.

**A grace period, then erasure** (`ERP_OFFBOARD_GRACE`, default 30 days):
the worker erases tenants whose `erase_after` has passed; an operator
erases earlier through `POST /control/v1/tenants/{id}:erase`, guarded by
`If-Match` and recorded as the operator.

**Erasure is one database function and one prefix.**
`platform.erase_tenant(uuid)` runs as the owner, the only role that may
delete, in the tenant's scope so forced row-level security applies, and
deletes from every tenant table but the audit schema, in passes so foreign
keys resolve themselves. Insert-only tables let the erasure through: the
function names the tenant being erased in a transaction-local setting the
mutation guard checks. In the store, every object under the tenant's prefix
goes but the locked ones (exports, audit anchors), which stay until their
retention ends.

**The audit trail stays.** What happened in the tenant, hash-chained and
anchored, is the one record that must outlive the data it describes; the
export's and the erasure's own entries are its last. The outbox events
`TenantExported` and `TenantErased` are published like any other change.

## Alternatives
- **Erase at offboarding.** No export, no grace: a mistaken offboarding
  would be unrecoverable, and the tenant's right to its data unmet.
- **Keep everything.** Cells accumulate departed tenants, and the right to
  erasure is unmet.
- **Erase row by row from the application.** The application role has no
  `DELETE` grants by design; giving it some to erase would weaken the
  rule for every request. One owner-run function keeps the exception in
  one place.
- **Erase the audit trail too.** The trail is the evidence of what the
  tenant did and of the erasure itself; retention of financial records
  outlives the tenant.

## Consequences
- Four columns on `tenancy.tenant`, one function, one worker, one control
  operation, `List` and `Delete` on the store port (the only deletion).
- Audit entries keep their details after the erasure; minimizing what
  entries carry about erased objects is a separate design.
- Large tenants export table by table in parts of bounded size
  (`ChunkRows`), and an import reads them a part at a time (ADR-0029 As
  built); multipart uploads are for when one part exceeds what a replica
  holds.

## Amendment (2026-10-16, ADR-0031)

A tenant's identity providers and authentication policy are tenant data and
are exported, imported and fingerprinted with it. Its sessions
(`identity.session`) are not: they are ephemeral, end when the tenant moves,
and their idle-time writes would change the fingerprint while a move is
verified (ADR-0030). They are skipped like the outboxes.

## As built (2026-11-16, batch 76 review)

- **An export reads each table in its primary key's order** (the row's text
  for a table without one, which none has today). A resumed export keeps the
  parts an earlier round stored, so the rows behind part *n* must be the same
  in every round: read in whatever order the plan of the day returned them, a
  resumed export wrote some rows twice and others never, and the erasure
  after it lost those for good.
- **The erasure deletes the rows in the transaction that records it.** The
  worker reads that the tenant is erasable, deletes its objects, then in one
  transaction deletes its rows as the worker role and records the erasure as
  the application role in the tenant's scope (`database.Rescope`), so the
  rows it records are those deleted. Before, the rows went in a transaction
  of their own: a round whose object deletion or record then failed left the
  next round nothing to count, and the erasure was recorded with no rows. The
  objects counted are those deleted and kept by the round that completes the
  erasure: a store failing part-way may already have deleted others, and an
  object store keeps no record of that round.

## As built (2026-11-17, batch 77 review)

- **The erasure keeps the export and the audit anchors by itself, not by the
  store's lock** (coordinator 2026-11-17, ERP practice). It never deletes a
  key under the tenant's `exports/` or `audit/anchors/` and counts each as
  kept (`objects_kept`). The lock could not keep them readable: Object Lock
  needs a versioned bucket, where a DELETE without a version id is not
  refused but writes a delete marker, so the export vanished from reads
  (no reinstatement, ADR-0029) and the verifier found the anchors gone and
  reported the chain tampered; and a store without retention
  (`ERP_OBJECT_RETENTION=0`) deleted them outright. `S3.Delete` therefore
  never answers `ErrLocked`; `Dir` still refuses a locked object, which the
  erasure counts as kept. Production refuses `ERP_OBJECT_RETENTION` of 0 or
  shorter than `ERP_OFFBOARD_GRACE`, so an export stays locked at least until
  the tenant is erased. The S3 test double is versioned as the bucket is: a
  DELETE writes a delete marker and keeps the version, locked or not.

## As built (2026-12-04, A007: legal holds)

- **The erasure is refused while a legal hold of the tenant stands**
  (product owner 2026-12-04, A007; ADR-0079 §13). Every entry that starts
  or continues it goes through `Worker.Erase`: the operator's `:erase`,
  the worker's round after `erase_after`, a retry after a crash (a new
  round) and a restored cell's erasure again (ADR-0040). The refusal is
  409 `tenancy.legal_hold`, its detail naming how many holds stand and
  never their reasons or what they cover; it is audited
  (`tenancy.tenant.erase`, outcome `refused`, with `active_legal_holds`
  and the operator or the restore's reason) in a transaction that has
  deleted nothing, and publishes no event.
- **One transaction now erases**, of the application role in the
  tenant's scope, the path the export reads the tenant's data by: it
  counts the active holds through the records context's published read
  (`offboarding.Holds`, `records.TenantHolds`), taking the tenant's
  advisory lock `records.legal_hold` exclusively, then checks the tenant
  erasable, deletes its objects, deletes its rows as the worker role
  (`database.Rescope`) and records the erasure as the application role,
  and commits. A hold placed between the request and the deletion is
  counted, or, placed after the count, waits for the erasure to end.
  Before, a read-only check ran as the worker role, the objects went, and
  a second transaction erased the rows: a hold committed between them
  would have found the objects gone. The objects are deleted with the
  transaction open, as the export stores its parts with its read-only
  transaction open; a store failing still stops the erasure before any
  row goes.
- **The worker waits, as for any refused erasure.** A held tenant is
  tried again every round, and the round goes on with the other tenants
  (before, the first failure ended the round). Its refusal is audited
  once while the tenant's latest audit entry is the worker's refusal for
  as many holds, so a round a minute does not fill the trail; an
  operator's refusal, a request of its own, is audited each time.
  Releasing the last hold lets the next round, or `:erase`, erase the
  tenant by the normal path; nothing else starts it.
- **Not built, deliberately:** an operator's override ("erase anyway"),
  which would be the product owner's decision; holds that outlive the
  tenant; a partial erasure around held data.
- **Open (product owner, security posture):** an offboarded tenant's
  requests are refused at the door, so a hold standing when the tenant is
  offboarded cannot be released through the API afterwards, and the
  tenant waits unerased (ADR-0079 Questions). Answered on 2026-12-05:
  As built A010.

## As built (2026-12-05, A010: offboarding refused while a legal hold stands)

- **A tenant is not offboarded while a legal hold of it stands**
  (product owner 2026-12-05, A010, option (a) of A007's question,
  security posture), so no hold is left that nobody can release: once
  offboarded, the tenant's requests are refused at the door and its
  records administrator could no longer release it. Every entry that
  offboards a tenant goes through `controlplane.Service.Transition`: the
  operator's `POST /control/v1/tenants/{id}:offboard` (and `erp tenants
  offboard`, its client; the evaluation harness's throwaway tenants
  through it too) and a restored cell's offboarding again (drverify,
  ADR-0040), which lists the refusal among the reconciliation's problems
  and leaves the restored tenant in the status the restore left it.
  Nothing else writes the status `offboarded`. Such a tenant (say, a hold
  released after the restore point and active again by the restore) stays
  active in its cell while the global directory keeps it `offboarded`
  (its sync never moves an entry back from `offboarded`) and the router
  refuses its requests, so the hold cannot be released through the API
  either; the reconciliation reports it on every run, and resolving it
  is by hand, outside the product: not built.
- **In the transition's own transaction** (the application role in the
  tenant's scope, the tenant row locked), after the status check and
  before the status changes, the active holds are counted through the
  records context's published read (`records.TenantHolds`, through the
  port `offboarding.Holds`, which the composition root wires into the
  control plane as into the worker): no new grant, row-level security on.
  The count takes the tenant's advisory lock `records.legal_hold`
  exclusively; a hold being placed commits first and is counted. A hold
  whose placing waited for the lock finds the tenant offboarded and is
  refused as the door refuses an offboarded tenant's requests (403
  `tenancy.tenant_inactive`; `records.PlaceHold`), so none commits under
  an offboarding that counted none. A suspension meanwhile does not
  refuse it, as it refuses no request already past the door.
- **The refusal** is 409 `tenancy.legal_hold`, the code of the erasure's
  refusal, its detail naming how many holds stand and nothing of them;
  the tenant keeps its status and version, no event is published, and it
  is audited (`tenancy.tenant.offboard`, outcome `refused`, with
  `active_legal_holds`, the status kept and the operator) in a
  transaction that has changed nothing else. A suspended tenant's
  administrators cannot release its holds until the operator resumes it:
  resume, release, offboard.
- **No operator power to release a tenant's hold and no override** are
  built (product owner 2026-12-05). The erasure's refusal (A007) stays as
  the backstop. A tenant offboarded with a standing hold cannot arise
  from the product with this check, and none exists on main on
  2026-12-05, which has no legal holds yet (V494 is not there); were one
  found (a restore, a hand edit of the database), its
  erasure is refused every round and by `:erase` while the hold stands,
  and resolving it is by hand, outside the product: not built.
