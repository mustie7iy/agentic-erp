# ADR-0044: Analytical store

**Status:** accepted (product owner, 2026-10-19, T55; amended 2026-10-19,
T55b: one pointer row per tenant, the leading ledger by default; T55c:
manifests named by cutoff and digest, `checked_at`, the scheduler; T55d:
`partners` in place of `vendors`, the reader; T55e: the semantic layer on
the store, the ledger filter, the reader's limits; T55f: lifecycle,
compaction, erasure, rebuild, the sweep, the replica wait, freshness
metrics, the query endpoint; 2026-11-01: the image's runtime base on
Debian 13; 2026-11-12, T91a: the sales lines and the sales metrics;
T91b: the spend lines and the spend metrics; 2026-11-27: the stock and
the inventory metrics; 2026-12-03, V549: the stock as at a key date; V552: receipts, issues and consumption by period;
2026-12-05, V550: the stock by storage location, batch and stock type; V553: stock turnover and range of coverage)

## Context
The semantic layer (`internal/analytics`, `semantic.yaml`) answers every
report and dashboard from fact tables it builds in memory from the API on
each session (`analytics.BuildFacts`). That is right for a pilot tenant and
wrong at scale: every question re-reads every journal line, and a large
tenant's history does not fit one process. 02 §2.7 and 05 §5.6 step 7 named
the answer "a columnar store fed by CDC"; this ADR replaces "CDC" with
something that keeps tenant isolation (ADR-0003) and says what the store
is, how data reaches it, who may read it and how it is kept honest.

## Decision

**Engine.** DuckDB over Parquet files in the cell's object store
(ADR-0016). DuckDB is embedded, reads Parquet by column and by partition,
and needs no server of its own to operate or back up.

**Feed: per-tenant incremental extracts, not CDC.** An extractor reads one
tenant at a time on the cell's read replica, through the unit of work under
that tenant's RLS (`app.tenant_id` set, the application role, never a
`BYPASSRLS` role), and writes only that tenant's rows. Posted rows are
immutable (ADR-0006), so the journal is extracted by watermark and
appended. The watermark is a transaction-id horizon, not a clock: each journal entry
gets `posted_xid xid8 DEFAULT pg_current_xact_id()` (an expand migration in
T55b, 000114: the column is added without a default, so no partition is
rewritten, and the default set after; entries posted before it keep NULL,
which a tenant's first run reads and Parquet stores as 0), and an extract's cutoff is the `xmin` of its own snapshot on the
replica (`pg_snapshot_xmin(pg_current_snapshot())`). Every transaction below
`xmin` has finished, so its rows are visible in that snapshot or were never
committed, however long the posting transaction ran: no timeout has to be
enforced on every writer (an integration import or an operator session
can run for an hour). Parquet stores it as UINT64, compared unsigned. The stored watermark is that cutoff, not the largest
`posted_xid` read, and each append reads the half-open interval
`posted_xid >= previous cutoff AND posted_xid < cutoff`. `posted_at` (the
transaction's start time) was rejected as the watermark: a transaction
that started before the cutoff and committed after it would be skipped for
good. Transaction ids belong to one cluster; the store is rebuilt after a
restore or a move, which resets the watermark (below).

Documents that change after they are written (orders, invoices, open items)
and master data (accounts, partners) are re-extracted as snapshots of the
tenant's rows. **One run per tenant extracts every dataset in one
`REPEATABLE READ` transaction**, so the journal's append and the snapshots
(the open items `cleared` is derived from among them) come from the same
database state, and the run writes one manifest naming all of them. A run the standby cancels for a recovery
conflict (`max_standby_streaming_delay`) is retried by the sweep;
`hot_standby_feedback` stays off, so analytics never bloats the primary
(accepted by the product owner, 2026-10-19). The
outbox (ADR-0007) drives timing only: the relay marks a tenant changed
(`analytics.extract_due`) in the transaction that publishes a batch of its
events of a context a dataset reads (the `Relayed` hook), once per batch
and never in the posting transactions, where one row per tenant would be a
lock every writer of the tenant waits on. The scheduler claims a changed
tenant with `FOR UPDATE SKIP LOCKED` at most once per five minutes (the
claim is the run's lease, so a failed or crashed run is retried after it)
and records a finished run's claim time as done; a change marked after the
claim stays due. Marks and claims use the database's clock. A run that
leaves journal entries above its cutoff (an open transaction holds the
horizon) keeps the tenant due. An hourly sweep (T55f) extracts any tenant
whose `checked_at` is older than the freshness target, so a lost event
delays data and never loses it. A reconciliation per tenant and month (rows and the
bigint sum of `amount_minor` against the database, like ADR-0030's
fingerprint) runs with the sweep and re-extracts a month that disagrees.

Logical decoding (CDC) was rejected, recorded here so it is not proposed
again:
- one replication slot sees every tenant's rows in the cell, outside RLS:
  the isolation ADR-0003 builds on the database would then rest on
  application code filtering a stream;
- the slot's role bypasses RLS by design (replication reads WAL, not
  tables);
- a stalled consumer holds WAL on the primary until the disk fills, and
  slots do not follow a failover to the replica or the DR region before
  PostgreSQL 17's failover slots are configured on every standby
  (ADR-0040);
- the outbox already carries every state change as a domain event in the
  same transaction (ADR-0007); a second change stream would be a second
  source of truth.

**Separate binary with a recorded cgo exception.** DuckDB is C++ and links
through cgo. It runs in a fourth binary, `erp-analytics`, built with cgo;
`erp-server`, `erp-router` and `erp` stay `CGO_ENABLED=0` and static
(ADR-0032, amended). `erp-analytics` has read-only access to the cell
bucket's `analytics/` prefix, no database credentials and no network path
to the database; it is called by the semantic layer over mTLS with its
SPIFFE identity `spiffe://<domain>/<cell-id>/erp-analytics` and accepts
only `erp-server` (ADR-0033). It receives a tenant's manifest key and the
query, never a tenant id from the request alone.

**Datasets are a contract.** Each dataset has a versioned schema file
(`analytics/datasets/v1/<dataset>.yaml`) shaped like the semantic layer's
facts: a fact dataset per `source` in `semantic.yaml` (`gl_lines`,
`po_lines`, `ap_invoices`) and dimension datasets (`accounts`, `partners`,
`open_items`) joined at read time, so a rename or a reclassification of an
account needs no re-extract of posted lines. Money is integer minor units
plus currency plus exponent (ADR-0005); the reader refuses a row whose
exponent disagrees with its currency's. Fiscal year, quarter and month are
derived at read time from the dataset's date column and the semantic
layer's calendar, so changing the fiscal calendar needs no re-extract. A
contract test (`internal/analytics/datasets_test.go`) checks that every
semantic source metric's dimensions and filters resolve to a column and
that every dataset dimension maps to `semantic.yaml`. Changes are additive
(a new nullable column); a breaking change (a removed, renamed or retyped
column, a changed grain) is a new dataset version (`v2/`), written next to
`v1` until no reader uses `v1`.

**Layout and publication.**
`analytics/v1/tenant=<tenant-id>/<dataset>/month=YYYY-MM/part-<from>-<to>.parquet`,
each file written once through `blobstore` and never overwritten. A
per-tenant manifest (`analytics/v1/tenant=<id>/manifest-<seq>.json`)
lists, for each dataset, its files with size and SHA-256, the watermark,
the row count and `as_of`; an append dataset's manifest lists its earlier
runs' files too. A journal part is named by the interval it holds (the previous
watermark and the run's cutoff, each zero-padded to 20 digits), a snapshot
dataset's file by the SHA-256 of its content (`part-<sha256>.parquet`, one
per month of a fact dataset, one for a dimension), and the manifest by the
cutoff and the first 16 hex digits of the SHA-256 of what it lists, as_of
aside (`manifest-<cutoff>-<digest>.json`): two runs with one cutoff can see
different documents, since the snapshot datasets are read as of the whole
snapshot while the journal is read below its horizon. A run repeated with
the same interval and content (its publication lost) writes the same bytes
under the same keys and goes on, publishing the stored manifest's `as_of`;
other bytes under a key stop the run, never overwrite it. An unchanged
month or dimension keeps its file, which a run does not write again. A cutoff below the stored
watermark (the database restored or moved under the store) stops the run
with `ErrBehind` until the tenant's store is rebuilt: appending from the
old watermark would skip entries for good. Table `analytics.snapshot
(tenant_id, manifest_key, watermark, as_of, published_at, checked_at)` holds **one row
per tenant**, under RLS, pointing at the current manifest; a check
constraint ties the manifest's name to the tenant and the watermark. All
of a tenant's datasets are swapped together: a run publishes by updating
that one row, guarded by the `manifest_key` it read (ADR-0008), so a
reader sees an old or a new run, never half of one, and never a fact
dataset from one run with a dimension dataset from another. A run that
lost the race (`ErrMoved`) leaves its files unreferenced and the sweep's
next run starts from the newer pointer. A run that finds nothing new
(no journal line, every snapshot file unchanged) writes no file and no
manifest and records only its snapshot's time as the pointer's
`checked_at`, so running it twice leaves the store as one run did and a
quiet tenant is not taken for a stale one. `checked_at` is the snapshot
time of the last run that read every dataset and left no journal entry
above its watermark: a run with entries pending above its cutoff
publishes what it read but does not advance it. The pointer is derived bookkeeping, rebuilt from the
database, not a business state change: it writes no audit record
(ADR-0011), and the manifest it names is the record of what was published. The reader takes one manifest per tenant
and refuses (falling back to the database) a manifest whose datasets do not
share one `as_of`.

**Storage class.** The files live in the cell bucket under its KMS key.
They are derived data: no object lock, not in the backup plan, superseded
files deleted seven days after their manifest is replaced (so a running
query never loses a file), rebuilt from the database after a restore or a
tenant move (ADR-0029, ADR-0040), and erased with the tenant on offboarding
(ADR-0021).

**Isolation in three layers.**
1. Each query opens a fresh DuckDB connection with
   `enable_external_access=false` after registering only the files it may
   read, and `lock_configuration=true`, so a query cannot open another
   path, load an extension or change a setting.
2. Views are created only over the files listed in the tenant's manifest,
   and only after a path guard accepts each key: it must be under
   `analytics/v1/tenant=<that tenant>/<dataset>/`, have no `..`, glob or
   scheme, and match the manifest's SHA-256.
3. Every view filters `tenant_id = <the tenant>`, so a file that holds
   another tenant's rows still returns none.
Tests run two tenants, a forged manifest pointing at the other tenant's
files, and a fuzzer over the path guard (T55d).

**Permissions.** The semantic layer's principal decides what is read: the
company filter and the fact types (datasets) the user may see are applied
in the view, not after. Fields that the masking policy hides from some
users are never extracted, so the store cannot leak what the API would
mask.

**Correctness and freshness.** A parity test runs every metric over the
same seeded tenant through the store and through the PostgreSQL path
(`BuildFacts`) and requires equal results. Parity holds the extractor to
`BuildFacts`' choices: journal lines of every ledger the API returns (a
`ledger_id` key keeps them apart), local-currency amounts, order values
rounded by `money.Scale`. **Metrics read the leading ledger by default,
and another ledger only when the question names it** (product owner,
2026-10-19). That is a semantic-layer change, made in both paths at once in
T55e; the datasets keep every ledger's lines and their `ledger_id`, so it
needs no re-extract. The freshness target is p95 of
fifteen minutes from posting to `checked_at`; freshness is judged on
`checked_at` and the watermark together (the store holds every journal
entry below the watermark and was found equal to the database at
`checked_at`), not on `as_of`, which a quiet tenant's store keeps from its
last change. When a tenant's snapshot is missing or its `checked_at` older
than the target, the semantic layer answers from PostgreSQL
instead, and every answer's lineage names its source (`store` or
`database`) and `as_of`.

**No new per-PR CI.** The contract, isolation and parity tests run in the
existing test job, which builds `erp-analytics` with cgo as it already
does for `-race`; `scripts/images.sh` builds its image with the others
(T55p), so the image job that already builds the binaries builds it too.

**Extractor (T55b).** `internal/analytics/extract` reads, as the
application role in a read-only `REPEATABLE READ` transaction scoped to
the tenant (`database.Scope.Isolation`), the pointer, the cutoff and the
lines, so all three come from one database state. It reads the ledger's,
the directory's and the partners' tables directly and read-only: it is the
store's copy of what the API returns, held to it by the parity test, not a
second owner of that data. Parquet is written with
`github.com/parquet-go/parquet-go` (pure Go: `erp-server` stays
`CGO_ENABLED=0`). Keys use Hive-style `name=value` segments, which
`blobstore` accepts (`=` is percent-encoded in the signed S3 path).

**Datasets and scheduler (T55c).** The run reads the five snapshot
datasets in the journal's `REPEATABLE READ` transaction, as the semantic
layer's `BuildFacts` derives them: order items valued with `money.Scale` of
the decimal quantity (a value out of range stops the run), invoices at
gross in any status, supplier open items as `/v1/open-items` returns them,
accounts per company assignment with `vendor_recon` for supplier
reconciliation accounts, and every business partner, as
`/v1/business-partners` lists them, with `supplier` and `customer` flags
(T55d: a journal line names a customer as its partner too, and
`BuildFacts` gives it the partner's name; contract v1 was unmerged, so
`vendors` became `partners` in place). A flag's role in the contract is
`attribute`: the reader filters and groups by it, and no semantic
dimension names it. Company
and dataset stay keys, so the reader can apply the principal's company
access and fact types. Bank accounts and tax identifiers, which the API
masks, are never read. Every dataset streams in month order, a month's
file written when the next month begins, so a first run over any backlog
holds one month in memory. The scheduler is `extract.Scheduler`
(`erp_worker` claims; the extract itself runs as `erp_app` under the
tenant's RLS); the server starts it, and sets the relay's hook, with the
reader in T55e. The run waits for the replica to replay the WAL position
recorded at its claim (T55f, below): a lagging replica would find nothing
new, record `checked_at` and mark the change done, and the entry would
wait for the tenant's next change.

**Reader (T55d).** `internal/analytics/reader`, served by
`cmd/erp-analytics` on one mTLS listener (TLS 1.3, a client certificate
required, `RequirePeer` admitting `spiffe://<domain>/<cell>/erp-server`
alone; TLS material, trust domain and cell are required, there is no
plaintext mode). `POST /v1/query` takes the tenant, the manifest key
erp-server read from the tenant's pointer under RLS, the principal's scope
(every company or the ones listed, and the fact datasets of its fact types)
and a plan: a fact dataset, `sum` (of the amount, grouped by currency and
exponent) or `count_distinct` (of the document id), the columns to group by
and filters (`in`, `not_in` on any of them; `>=`, `<=`, `between` on the
date). Names resolve only to the contract's dimension and date columns of
the fact and the dimension and attribute columns of the datasets it joins
(the contract is embedded from `analytics/datasets`); values are
parameters. The guard accepts a manifest key only as
`analytics/v1/tenant=<id>/manifest-<cutoff>[-<digest>].json` and a file only
as `analytics/v1/tenant=<id>/<dataset>/[month=YYYY-MM/]part-<interval or
sha256>.parquet` (anchored patterns: no `..`, glob, scheme or second
tenant), and a manifest only when its `tenant_id` is the request's and its
datasets share one `as_of`. Each file is fetched into a local cache named by
its SHA-256 and used only when its size and digest match the manifest's.
Each query opens a fresh in-memory DuckDB with extension autoload and
autoinstall off, writes the tenant and the scope's companies to temporary
tables (parameters, not SQL text), sets `allowed_paths` to the plan's
files, `enable_external_access=false` and `lock_configuration=true`, and
only then creates one temporary view per dataset the plan reads, selecting
the contract's columns from those files where `tenant_id` is the scope's
and, for a dataset with a company, the company is in the scope's. A row
whose exponent is not its currency's (`currency.Seeded`), or a sum outside
int64, is refused. A refusal is 422 `analytics.refused`, which the
semantic layer answers from the database (T55e). The reader is in the main
module without a build tag (the test job already builds with cgo for
`-race`); `internal/layout`'s `TestStaticBinaries` fails when `erp-server`,
`erp-router` or `erp` would link DuckDB or the reader. `make build` builds
`bin/erp-analytics` with the host's toolchain; its image (distroless cc on
both platforms, through the ADR-0032 gates) is T55h, since ko does not
cross-compile cgo.

**The image and its deployment (T55h).** `deploy/images/erp-analytics.Dockerfile`
builds the image with docker buildx (`scripts/images.sh`, T55p): a Go
1.26.12 Debian 12 builder on the build machine's platform cross-compiles
with Debian's cross gcc (no emulation), DuckDB coming prebuilt and static
from duckdb-go-bindings. The builder's Go is the toolchain go.mod names,
bumped with it: the golang image builds with `GOTOOLCHAIN=local`, so its
version is the standard library the binary carries. glibc stays dynamic,
on `gcr.io/distroless/cc-debian13:nonroot` (glibc, libgcc, libstdc++, no
shell, uid 65532; Debian 13 since the amendment of 2026-11-01 below),
both bases pinned by index digest; the base's own
advisories in libraries the binary does not load are accepted in
`.grype.yaml` with a reason and an expiry. `-trimpath`, no build id, no
VCS stamp, stripped, layers dated at `SOURCE_DATE_EPOCH`: two builds
without cache gave the same manifest digest for each platform
(2026-10-20 with the Go 1.26.2 builder, arm64 native and amd64 cross;
CI's double build holds it since). The build context is the Go
sources alone (`.dockerignore`). Each platform compiles `api/gen`, a few
GB of memory apiece, so a small Docker VM builds one platform at a time.
It joins the ADR-0032 pipeline as ADR-0032's amendment describes
(T55p): images.txt, the double-build gate, an SBOM in sign-images.sh's
convention, the grype scan of it and of the cc base, base-image-current,
push, signature and verification in the release, so a release.json names
`images.analytics` from the release like the other images.
The erp-cell chart runs it in every cell (`analytics.yaml`): its own
service account and IRSA role (`cell.workload_role_arns.analytics`:
`s3:GetObject` on `analytics/*`, `s3:ListBucket` for that prefix, the
data key through S3 alone; nothing written), a certificate as
`spiffe://<domain>/<cell>/erp-analytics`, non-root with a read-only root
file system, its cache and DuckDB's working directory an emptyDir, TCP
probes (the listener demands a client certificate kubelet does not
have), two replicas with a disruption budget. Its NetworkPolicy admits
erp-server alone, on 8443, and lets it out on 443 only (the S3 gateway
endpoint and STS); erp-server gets `ERP_ANALYTICS_URL` and an egress rule
to it. The release registry gains `erp-analytics`, and a cell's
release.json must name `images.analytics` (promotion-checks).

**Semantic layer on the store (T55e).** The plan, scope and rows are a
cgo-free package, `internal/analytics/wire`, which the reader aliases and
erp-server speaks without linking DuckDB. `internal/analytics/store.Source`
runs in a request's unit of work: it reads the tenant's pointer under RLS
(`ReadSnapshot`), with the leading ledger and the freshness rule in the
same statement, and generates one plan per base metric of the query's
measures: the metric's dataset and aggregate, grouped by the query's
breakdown, the metric's filter and the query's as `where`, the model's
fiscal year start month and the ledger. The reader answers each with
pre-aggregated groups, which become `Facts.Aggregated`; `analytics.Execute`
folds them in unfiltered (the reader applied the filters, the companies and
the ledger) and computes derived metrics, ratios, the currency guard,
ordering and limits exactly as it does over the database's facts. A
count's group is counted by the reader (`COUNT(DISTINCT document)` per
group), so a count is never added across groups that share a document.
The reader derives `fiscal_year`, `fiscal_quarter` and `fiscal_month` from
the dataset's date and the plan's start month (the semantic layer's
`fiscal`), takes `>=`, `<=` and `between` on them as integers, and
answers `cleared` as `vendor_recon` and no `open_items` row of the line.

*The ledger.* A plan over a dataset keyed by `ledger_id` must name one
ledger, or the reader refuses it: a sum never covers every ledger by
default. The semantic query's `ledger` is a ledger id in canonical form, empty for the
leading one; the store path takes the leading ledger's id from the
snapshot read, the database path from `leading_ledger`, a read-only field
added to the API's `JournalEntry` (additive), so both read the same lines.

*Freshness and fallback.* The store answers when the pointer exists,
`checked_at` is within the target (fifteen minutes) of the database's
clock, no journal entry at or above the watermark was posted longer ago
than the target (one a long transaction committed after the run that set
`checked_at`), and `checked_at` is not before the as-of the caller asks
for. Otherwise, and when a plan cannot be generated, the reader refuses
it (422), is at its cap (503 `analytics.busy`, `Retry-After: 1`), fails or
times out, the query is answered from the database (`analytics.Source`)
and the reason logged. The pointer read failing is an error, not a
fallback. The store path reads `analytics.snapshot`, `ledger.ledger` and
`ledger.journal_entry` read-only, as the extractor does (above). Every
`Result` names its `source` (`store` or `database`) and `as_of` (the
manifest's, or the time of the database read); `data_through` is the
latest date of the datasets the query read. On the store path that is only
the datasets the query's plans read, where the database path's is the
latest date of every fact table it built (coordinator, 2026-10-20): a
revenue query from the store says how far the journal reaches, not the
invoices.

*Limits.* Each query's DuckDB is set to `threads` (default 2) and
`memory_limit` (default 1GB) before the configuration is locked, and the
reader runs at most `ERP_ANALYTICS_MAX_QUERIES` queries at once (default
4): one beyond the cap is refused at once with `ErrBusy` rather than
queued, so a burst never holds erp-server's requests behind it. Threads,
memory (DuckDB's notation, checked by pattern since it is written into a
`SET`) and the cap come from `ERP_ANALYTICS_THREADS`,
`ERP_ANALYTICS_MEMORY_LIMIT` and `ERP_ANALYTICS_MAX_QUERIES`; a bad value
fails startup.

*Parity.* `internal/analytics/store`'s `TestParity` seeds one tenant
through the API (revenue, expenses and supplier items in both companies,
an item cleared by a reversal, a parallel ledger's entry, a customer,
orders and invoices), extracts it, and requires equal columns, rows,
definitions and errors from both paths for every metric of
`semantic.yaml`, alone, by each dimension it allows and by all of them,
filtered by fiscal period, company and date, in the parallel ledger, for
fiscal years starting in January and in July, for every company and for
one.

*erp-server.* With an object store configured, erp-server starts
`extract.Scheduler` and sets the relay's `Relayed` hook to
`extract.MarkChanged`; the scheduler's extract reads on the primary until
T55f. erp-server serves the semantic layer from T55f (below).

**Lifecycle, rebuild and freshness (T55f).** Migration 000116.

*Superseded files.* A publication lists the manifest it replaced in
`analytics.superseded (tenant_id, manifest_key, superseded_at, dropped)`
(RLS, a check ties the key to the tenant) with what it dropped: the keys
the old manifest listed, itself included, that the new one does not. A run
that lost the race (`ErrMoved`) lists its own manifest with every file it
lists. After each tenant's run, in the same claim, the scheduler collects
(`Extractor.Collect`): for every supersession more than seven days old
(`Keep`) it deletes what it dropped, but for what the current manifest
lists (the one manifest Collect reads, however many supersessions there
are) and what a supersession since dropped (a file taken up again and
dropped again stays for that one's seven days), then forgets the rows as
`erp_worker` (the application deletes no row, `TestDesignRules`). An object
already gone is nothing to delete; run twice it deletes nothing more.
Files a crashed run wrote before its manifest are listed nowhere and stay
until a rebuild or the erasure (accepted: bounded by crashes). Collection
and the run of a tenant are serialized by its claim; two claims overlap
only when a run outlasts five minutes, and then a content-named file the
newer run takes up again could be deleted under it: the reader refuses the
manifest, the semantic layer answers from the database, and the month's
next change writes the file again (accepted).

*Compaction.* Each run that posts to a month adds a small journal part. When
a month would hold `CompactAt` (8) parts, the run merges them with its new
lines into one file sorted as the extract orders them and named by the
interval they cover together (the first part's start to the run's cutoff:
every line of the month in it is in those parts), so a repeated run writes
the same bytes under the same key; each part read back is checked against
its manifest's SHA-256. The parts it replaced leave with the superseded
manifest.

*Erasure.* An offboarded tenant's erasure (ADR-0021) deletes its objects
under `blobstore.TenantPrefixes`, its own and `analytics/v1/tenant=<id>/`;
its pointer, queue and superseded rows go with its other rows
(`platform.erase_tenant`). Repeated, it finds nothing to delete.

*Rebuild.* A run whose cutoff is below the watermark (`ErrBehind`) asks the
primary, as the worker, whether the watermark is ahead of the database
itself (`watermark > pg_snapshot_xmax(pg_current_snapshot())`, `Ahead`):
then the database was restored or moved under the store (ADR-0040), and the
scheduler rebuilds the tenant (`Rebuild`: its files deleted first, so a
reader of the old pointer falls back, then its pointer and superseded rows
as the worker, and the tenant marked due) and runs it again from the start,
on the primary (the claim's WAL position predates the rebuild).
Ahead of the replica alone, the replica lags: the run is retried at the next
claim and never publishes. `erp-server dr reconcile` rebuilds every tenant
ahead of the restored database before the workloads start
(`analytics_rebuilt` in its report).

*Replica wait.* The claim records `pg_current_wal_lsn()` (`claimed_lsn`).
The run asks the replica, in a transaction of its own, whether it is the
primary or has replayed past that position
(`pg_last_wal_replay_lsn() >= claimed_lsn`; replay only advances, so the
reading transaction begun after sees at least as much) and reads there;
otherwise it reads on the primary. erp-server reads `DATABASE_REPLICA_URL`
(verified TLS in production, a pool of two connections); without it the
primary.

*Claims.* The scheduler claims active tenants only, so no run writes into
an offboarded tenant's store while it is exported and erased.

*Sweep.* Every hour each scheduler marks due every active tenant whose
pointer is missing or whose `checked_at` is older than the freshness target
(`Sweep`, as the worker, which may now insert and update `changed_at`), so a
lost event delays data and never loses it. The per-month reconciliation
against the database (rows and the sum of `amount_minor`) is not built yet
(T55i).

*Freshness metrics.* A cell that extracts (an object store configured)
exports `erp_analytics_lag_seconds`, the age of the oldest change of an
active tenant not yet in its store: the oldest journal entry at or above
its watermark (one index range per tenant), or, before a tenant's first
extract, how long its first change has waited in the queue; and
`erp_analytics_stale_tenants` (active tenants whose store is not found
current within fifteen minutes, answered from the database). Both are read
as the worker (column grants on `ledger.journal_entry`). The alert rules on
them are T55j, once T54's rules are merged.

*The query endpoint.* erp-server answers `POST /v1/analytics-queries`
(`runAnalyticsQuery`, contract first: a semantic query of metric names,
breakdowns, filters, ordering, a limit, an optional `ledger` (a ledger id;
the leading one when omitted), an optional `as_of` (data checked no
earlier) and optional `companies`; never SQL), with `x-permission:
analytics.query.run` and `x-autonomy: read` (it changes no business data,
so an agent of any level runs it). `internal/analytics/endpoint` validates
the query against the governed model (422 `analytics.invalid_query`),
scopes it to the caller's companies (`authz.Companies`, named by code) and
to the fact datasets its metrics read, each of which needs the permission
that reads it through the API (`ledger.entry.read`,
`procurement.order.read`, `payables.invoice.read`; 403
`identity.permission_missing` otherwise, whichever path answers), runs `store.Source` (the store when
`ERP_ANALYTICS_URL` names erp-analytics, over mTLS as
`spiffe://<domain>/<cell>/erp-analytics`, and the snapshot is current;
else the database) and `analytics.Execute`, and returns the rows (each
measure an exact decimal string with its currency) with `source`, `as_of`,
`data_through` and the definitions. The database path is `BuildFacts`
over the API itself, building only the fact tables the query needs, read
in-process as the caller (`httpapi.Loopback`: GETs only, the request's
verified claims and client certificate go through the unit of work and the
generated server, in transactions of their own beside the request's, so
the facts are not one snapshot, as `erp analytics` never read them as
one; the reads are not counted against the caller's quota nor traced as
requests of their own yet, T55l), so a person or agent sees in analytics what the
API lets them read. A store answer is held to the same reads: before the
store names a dimension, `store.Source` requires the permissions the
database path's reads need (`analytics.Source.Permissions`:
`tenancy.org.read` for the companies, `partner.supplier.read` for the
vendors and their names, `ledger.account.read` for the accounts and their
names when journal or order metrics are read, and each fact type's), and
refuses a caller lacking one with the 403 the API answers that read with,
the first missing in the order the database path reads; a parity test
proves the two paths answer a person lacking each alike. There is no
customer read permission (the vendors dataset's customers are named only
under `partner.supplier.read`, as the API's business-partner list is).
Each answer holds its request's transaction while it reads, so at most
two answer at once per replica; another is 503 `analytics.busy` with
`Retry-After: 1`, never a wait on the pool. `erp query`, `erp ask` and `erp
report` and the analytics agent's `run_query` tool call the endpoint
(`analytics.Remote`, a session's `Runner`) and compute nothing
client-side; the evaluation harness keeps reading the facts itself, since
it grades the companies the agent's data came from (exercising the
endpoint instead is T55m). The agent's tool takes
a `ledger` argument once `GET /v1/ledgers` lists the ledgers (T55k, after
T52a).

*Tests.* Each test package already migrates a database of its own
(`pgtest.Main`); the extract tests' wait is for the snapshot horizon, which
is the cluster's, so a dedicated database cannot shorten it (a cluster of
their own could; not worth it while the wait is seconds).

**Metric definitions in the configuration (T55g).** The semantic model
(calendar, everyday-word defaults, dimensions, metrics) is the
configuration document's `analytics` section (`config.Analytics`; the
analytics package's model types are its types), so a metric's meaning
changes only through a change request: proposed, submitted, simulated,
approved and activated as a configuration version. A document without the
section reads `semantic.yaml`, which stays the seed every tenant starts
from until its first metric change adds the section. The analytics
context checks a proposed section on submission (`endpoint.Section`: the
model must read, with no metric derived from itself, every source a fact
dataset and every type known), and the
endpoint reads the active version's model in each request
(`configuration.Settings.Document`); the answer names it in
`config_version`. The analytics context now imports `config` (the
document's types) and `configuration`'s published ports (`Section`,
`Simulator`, `Simulation`), as payables does; configuration imports no
analytics, and erp-server wires the two, so no dependency turns around.

*Tiers and evidence.* A metric's or dimension's label, description and
synonyms are tier 1 (no value moves; decided 2026-10-20: a description
steers how agents use a metric, but approving tier 1 is the review it
gets); anything else in the section is
tier 2 (process owner) and needs a simulation before approval whatever
its tier (`config.Evidence`), since a definition changes every report
computing it. The change request's simulation runs the payables
simulation and the analytics one (`configuration.Simulators`):
`endpoint.Simulation` lists the metrics the change can move
(`analytics.Affected`: those added, removed or computed differently,
through their derivations and the calendar) and records, as the evidence's
detail, each one's value by company and fiscal year for the current and
previous fiscal year under the base and the proposed definitions, read as
the person who asked for the simulation (who must hold
`analytics.query.run`), within their companies and permissions. A metric
the semantic layer refuses on the data (amounts of two currencies summed)
fails the simulation's operation with 422 `analytics.invalid_query`, never
retried. *Each reader sees their own companies' values (decided
2026-10-20).* The values were computed with the requester's access, which
may be wider than a reader's, so every read of a change request passes
its evidence through the contexts' disclosures
(`configuration.Disclosure`): `endpoint.Disclosure` keeps, in the
reader's request, the values of the companies the reader may access
alone and recounts the differences. It fails closed: a reader of no
company sees no value, a value of no company (a metric not broken down
by company) is shown to a reader of every company alone, and a detail
that does not read fails the read (and so, on a change request's
submit, withdraw or activate, the action whose answer it is: a company
directory that cannot answer holds those back too). The summary is
recorded with no count (it reaches the operation's result too), and each
reader is shown counts over the values shown to them alone, so a reader
of narrower access cannot learn that other companies' values changed
(T55g review, 2026-10-20). *The store alone (decided
2026-10-20).* The simulation reads the analytical store only: the database path reads
the API with a request's credentials, which a queued simulation does not
have, so a store that cannot answer (none configured, stale) records a
failed simulation that names the metrics, to be simulated again once the
store is current. Every cell runs erp-analytics (T55h), so no database
path for a queued simulation is built. The analytics agent's tools and
the CLI (`erp metrics`, `query`, `ask`, `report`) describe the tenant's
active metrics, read through the endpoint (`getAnalyticsModel`,
`analytics.query.run`: the active version's section, or
`config_version`'s), not the seed, so a metric a change request added is
offered and a changed definition described as it now is (T55n).

*Sales and other income (T72l, walkthrough 2026-10-22).* The seed's
`revenue` summed every revenue account, so cash discounts received (the
Canada pack's 4800) and exchange gains counted as sales. An account's
type cannot tell them apart, and the seed cannot name a tenant's account
numbers, so the accounts carry the account determination keys that name
them for automatic postings in their company: a new nullable column
`determination` of the `accounts` dataset (keys comma-separated in key
order, `none` for the others; additive) and `determination_keys` on the
API's `CompanyAccountSettings` (additive), both read from
`ledger.account_determination`, so both paths see the same values.
`revenue` is now the revenue accounts with `determination: none`; a new
base metric `income` is every revenue account, and `operating_profit` is
`income` minus `expenses`, so its value does not change (operating margin
stays operating profit over sales). A tenant whose configuration has an
`analytics` section keeps its own definitions until a change request
changes them; the seed is the code's, changed through review, and every
tenant without the section reads it, under past configuration versions
too. The determination is read as it is today for every line, so moving
`cash_discount` or `fx_gain` to another account moves past revenue as
well, like an account's reclassification. Until the next snapshot
rewrites a tenant's accounts, a plan reading
files without the column fails and the query is answered from the
database.

*Agents propose, people activate.* An agent may create, submit and
simulate a change request (`x-autonomy: propose`); activation is
`x-agent: false`, as approval decisions are, so no agent activates a
metric change.

*Earlier versions stay answerable (decided).* Configuration versions are
immutable, so a query may name `config_version` and is answered under that
version's definitions, on current data: an auditor can see what a metric
meant when a report was made and recompute it, and every answer carries
the version it was computed under. An unknown version is 422
`config.unknown_version`. The data is today's: reproducing a report's
figures as they were also needs the data as of then, which the store's
superseded manifests keep only for 7 days (T55f), so that is not promised.

**Cash actuals (T53j1, ADR-0051 §6 and §11; decided by default).** Dataset
`cash_actuals` v1 (`analytics/datasets/v1/cash_actuals.yaml`), a fact of
load `snapshot` dated `value_date`: one row per bank statement line and
liquidity item, posted or not, of every value date, with `statement_id`
(its id), `line_no`, `company`, `house_bank` (the house bank's code; a bank
is never shown by its account, ADR-0051 §15), `match` (what classified the
line: `payment`, `posting_rule`, `incoming`, `excluded`, `unmatched`),
`liquidity_item` and `liquidity_item_name` (null for a share of no item),
and the signed share as `amount_minor`, `currency`, `exponent`; one file
per month of value dates, named by content like the other snapshots. The
semantic layer's metric `actual` (sum) has the dimensions company,
currency, the fiscal periods, `value_date`, `house_bank`, `match`,
`liquidity_item` and `liquidity_item_name`. Decisions, each settled by an
ADR or existing behaviour:
- *Classified once, by the cash context.* The actuals are not rows of a
  table: `cash` classifies the lines in Go from the active configuration's
  derivation rules and each line's decided match (ADR-0051 §4, §11).
  Copying that into SQL would be a second mechanism, so both paths ask
  `cash` through ports the analytics context declares
  (`extract.CashActuals`, `analytics.CashActuals`), adapted in
  `internal/app` (`app.AnalyticsCash`) and wired by erp-server: no context
  imports the other and `cash` stays a leaf (ADR-0051 §2; the layout rule
  "a context may ask one a question through a port it declares itself").
  The run asks in its own REPEATABLE READ transaction as the system actor
  `extract.ExtractActor` (`cash.ExtractActualShares`, no company check: the
  run reads the whole tenant under its RLS), for the legal entities that
  have statements, and orders the rows by value date, company, statement,
  line and item.
- *The database path reads the port, not the API.* `GET
  /v1/cash-actual-lines` pages one currency's lines over at most 36 months
  of value dates, which cannot cover a history of unknown length, so
  `analytics.Source` reads `cash.ActualShares` in-process as the caller,
  in a consistent read of its own (`uow.Consistent`, as the API's
  `x-snapshot`), for each legal entity `/v1/legal-entities` gives the
  caller; `cash` refuses one the caller cannot act in, as its API does.
  The endpoint requires `cash.forecast.read` for the dataset
  (`FactDatasets`), as ADR-0051 §15 and T53f2 read the actuals with it; a
  source without the port (the CLI's evaluation, reading the API alone)
  builds no cash actuals. TestParity holds both paths to the same answer
  for every query of `actual`.
- *No `partner.supplier.read` for the cash actuals alone.* The database
  path reads `/v1/business-partners` only for a fact table that names
  vendors (journal, orders, invoices), so `Source.Permissions`, and with it
  the store's `Requires`, ask `partner.supplier.read` only then: the cash
  actuals carry no supplier, and the product owner's posture of 2026-11-02
  (supplier names only with that permission) is kept; a query that names
  vendors still needs it, whichever path answers (TestParity
  `permissions`).
- *Currency is a dimension of `actual`.* A company's house banks may keep
  other currencies than its own (ADR-0051 §3), so breaking down by company
  does not separate them: the reader resolves a fact's currency column as
  a name a plan may group or filter by, offered only for a metric that
  lists it.
- *Certainty is not a column.* ADR-0051 §11 gives the actuals their match
  in place of a flow's source and certainty: every actual is certain, so
  the dimension would say nothing here; it belongs to the snapshots'
  dataset (T53j2, below).
- *The house bank by code only.* The account's last four characters are
  not in the dataset: the API shows them to `cash.position.read` and
  `payments.statement.read`, not to `cash.forecast.read`, the actuals'
  permission, so showing them here would widen what that permission sees;
  that is the product owner's to decide (security posture). The contract
  test's masked-field guard names `house_bank` as a code, not an account.
- *Marked due.* The relay's batches of `payments` (statements imported,
  lines matched, excluded or posted) and `config` (derivation rules, house
  banks) mark a tenant due; `cash`'s own events (memo records, snapshots,
  comments) change no dataset yet.
- *Held whole, at pilot scale.* The run holds the tenant's shares of
  every value date in memory before writing them, and the database path
  classifies a legal entity's whole history on each query, as
  `getCashActuals` classifies a range: a pilot's statements are a few
  thousand lines a year. A tenant whose history outgrows that is the
  trigger for reading the shares by month (the extract) or by the query's
  value dates (the database path).
- *Simulated by currency.* A metric change's simulation breaks `actual`
  down by company, currency and fiscal year, so one company's currencies
  are values of their own.
- *Errors.* Actuals whose classification goes out of the range of an
  amount stop the run and refuse the query, `runAnalyticsQuery` answering
  422 `cash.amount_too_large`, as `getCashActuals` does.

**The forecast (T53j2, ADR-0051 §6 and §11; product owner 2026-11-04 on
the lag; decided by default otherwise).** Dataset `cash_snapshots` v1
(`analytics/datasets/v1/cash_snapshots.yaml`), a fact of load `snapshot`
dated `value_date`: one row per line at document level of each company's
snapshot of each date, with `snapshot_id` (its id), `line_no`, `company`,
`lag_days` (the value date less the snapshot's date, 0 to 30), `house_bank`
(its code, null for a flow of no bank), `flow_source` (the line's source,
named so that it is not read as the answer's own `source`, review of
T53j2, renamed in v1 before any release), `certainty`, `blocked`
(a blocked supplier's flow, source `payable_blocked`, or since T53l1 a
customer's receipt held back, `receivable_blocked`), `liquidity_item` and
`liquidity_item_name` (null for no item), and the signed amount as
`amount_minor`, `currency`, `exponent`; one file per month of value dates.
The semantic layer's metrics `forecast_lag_0`, `forecast_lag_7` and
`forecast_lag_30` (sum, filtered on `lag_days` and on `blocked` false; the
agent's word `forecast` means `forecast_lag_7`) have the dimensions
company, currency, the fiscal periods, `value_date`, `house_bank`,
`flow_source`, `certainty`, `liquidity_item` and `liquidity_item_name`.
Decisions:
- *One lag per metric* (product owner 2026-11-04: the forecast is read at
  a single lag, 0, 7 or 30, from daily snapshots). A metric's `filter`
  already fixes a dimension to values, so each lag is a metric of its own
  rather than a new rule that a query must pick one lag: a sum over lags
  would add the same day's flow forecast by several snapshots, and the
  variance and accuracy per lag (T53j3, below, compared in cells of their
  own) keep the lag the same way. `lag_days` is
  a dimension of the dataset (the filter's), not of the metrics: each
  metric holds one value of it. The three are the variance's lags
  (ADR-0051 As built T53f3).
- *Which snapshot of a date.* The daily one, else the last taken on demand
  that day: the variance's rule (`snapshotOn`), now one ordering in the
  cash context (`snapshotPreferred`) that both use, so a tenant whose
  snapshotter missed a day, or a walkthrough before the snapshot time,
  still has a forecast; one snapshot per company and date, so no day is
  counted twice. A snapshot on demand of a date that has a daily one is
  not in the dataset.
- *Document level only.* Lags 0 to 30 are the 31 days a snapshot keeps
  per document and day (ADR-0051 As built T53f); a bucket's sum beyond
  names no day, so it is not a row (a later lag is the dataset's next
  version, a changed grain).
- *Blocked suppliers' flows kept, and left out by the metrics.* The
  forecast's totals and the variance leave `payable_blocked` out (ADR-0051
  §9 As built T53e2), and `receivable_blocked` since T53l1; the rows keep them, as listCashSnapshotFlows does,
  and the metrics filter `blocked` false, as `open_payables` filters
  `cleared`, so a source added later (ADR-0051 §4: receivables, tax) is
  counted without the metric changing. Batch 98F's integration checked it
  so on the merged tree: T53l1's receivables came in through the
  `blocked` dimension and `flow_source` alone, the dataset's version
  unchanged, no metric summing currencies, the isolation tests passing.
- *Read through the cash context, as the actuals are.* The house banks'
  codes are the payments context's and the items' names the active
  configuration's, which `cash` resolves for its own reads; so both paths
  ask it through the same ports (`analytics.Cash`, `extract.Cash`, the
  actuals' renamed: `ForecastShares` as the caller in a consistent read,
  `ExtractForecastShares` in the run, for the legal entities that have
  snapshots), adapted by `app.AnalyticsCash`, and `cash` stays a leaf.
  `listCashSnapshotFlows` would answer the database path too, but a call
  per snapshot and currency, 25 months of daily snapshots, and it names
  no item's name. Today's names, as the variance names its rows; the item
  each line was classified in is the snapshot's (ADR-0051 §4).
- *Permissions.* `cash.forecast.read` for the dataset (`FactDatasets`), as
  every snapshot read; no `partner.supplier.read`: no supplier, payment or
  document is a column. The house bank by code only, as for the actuals.
- *Marked due.* The relay's batches of `cash` (a snapshot taken, a memo
  record or comment, which change nothing here but cost one run) mark a
  tenant due. Retention publishes no event, and the daily workflow prunes
  (`PruneSnapshots`) after the snapshot it takes has committed, so the
  run that snapshot's event starts may read the expired one still: a
  snapshot deleted after 25 months stays in the store's files until the
  tenant's next run, which the next relayed batch of a context a dataset
  reads starts, at the latest the sweep's. The sweep runs hourly
  (`SweepEvery`, default an hour, as erp-server wires it) and marks a
  tenant whose store was last checked longer ago than the freshness
  target (15 minutes; nothing but a run moves `checked_at`), so the
  deleted snapshot leaves the files within about `SweepEvery` plus the
  target of its deletion, and the next day's snapshot ends it in any
  case. No answer shows it beyond the target, plus the replica's replay
  lag, after the deletion (a run reading a lagging replica may record its
  check after the prune with files that still hold it): the
  store answers only while checked within the target, the database path
  no longer has it, and a superseded manifest's files kept for running
  queries (`Keep`) answer no new one (verified against `extract.Sweep`,
  `Scheduler.sweepIfDue`, `store.ReadSnapshot` and `TakeCashSnapshot`,
  T53j3).
- *Held whole, at pilot scale.* As the actuals: a company's 25 months of
  daily snapshots at document level are a few hundred thousand lines at
  most; the database path reads a legal entity's whole forecast per
  query. The same trigger applies.
- *The week and the month.* A metric by week or month adds each day of
  its own snapshot, so its figures differ from
  `getLiquidityForecastVariance`, which compares one snapshot over its
  period; the product owner accepted that on 2026-11-04 (ADR-0051 As
  built T53j2).
- *Evidence.* `cash.TestForecastShares`, `TestForecastSharesFailures`;
  `extract.TestCashForecast`, `TestCashForecastFailures`,
  `TestMarksTheCashChanged`; `analytics.TestSourceReadsCashForecast`,
  `TestSourceForecastErrors`; `store.TestParity` (every query of the three
  metrics, permissions `forecast`, isolation and tamper of
  `cash_snapshots`, each lag's figure in "not vacuous"); the
  walkthrough's step 38. Its three reads compare a line on every date
  that can have one: step 35 records a receipt (WT-1044) on the first
  working day among a week, 30 days and no days from the snapshot's, since
  the forecast moves every flow to a working day; before, the story had a
  line there only by the weekday it ran on, and none on Remembrance Day
  2026 (ci:batch64; `TestWalkthroughWorkingDays`).

**The forecast's variance and accuracy (T53j3, ADR-0051 §11; product
owner 2026-11-04 on WAPE; decided by default otherwise).** Dataset
`cash_accuracy` v1 (`analytics/datasets/v1/cash_accuracy.yaml`), a fact
of load `snapshot` dated `value_date`: per cell of a company's value
date compared at a lag of 0, 7 or 30 days, currency and liquidity item,
three rows, one per `figure`: `variance` (the actual less the forecast,
signed), `absolute_variance` and `absolute_forecast` (their sizes), with
`cell_id` (a name-based id of the legal entity, day, lag, currency and
item), `company`, `lag_days`, `liquidity_item`, `liquidity_item_name`
(null for no item) and `amount_minor`, `currency`, `exponent`; one file
per month of value dates. Metrics, per lag N of 0, 7 and 30:
`variance_lag_N` (sum of `variance`), `absolute_variance_lag_N` and
`absolute_forecast_lag_N` (sums of the absolute figures, WAPE's terms),
each filtered on `lag_days` and `figure` as the forecast's metrics filter
`lag_days`; and `accuracy_lag_N`, a ratio, derived by the new op
`complement` from the two absolute sums. They have the dimensions
company, currency, the fiscal periods, `value_date`, `liquidity_item` and
`liquidity_item_name`; the agent's words `variance` and `accuracy` mean
the lag 7 ones, as `forecast` does. Decisions:
- *The cell's absolute value: a dataset at the cell's grain, not a new
  aggregate kind.* WAPE (product owner 2026-11-04) is Σ|actual −
  forecast| / Σ|forecast| over item × currency × day cells, so each
  cell's size is taken before cells are added, over two datasets. The
  semantic layer's base metrics sum or count one dataset and its derived
  metrics combine two figures of the same group, so an aggregate that
  groups to cells first would be a second mechanism of aggregation: the
  engine would group each base metric at two grains in one query, and
  the store's plans, the reader's SQL and the database path would each
  learn it. The cell instead is a row: the cash context, which already
  classifies the actuals and reads the snapshots for both paths, compares
  them once in cells (`cash.AccuracyCells`, `ExtractAccuracyCells`, the
  third method of the same ports `analytics.Cash` and `extract.Cash`),
  and the existing sums and filters do the rest, unchanged in the
  reader, the plans and the parity test. The cost is a copy of the
  compared cells in the store (three rows per cell), and a run that
  classifies the actuals twice (once for `cash_actuals`, once for the
  cells), held whole at pilot scale as both datasets are.
- *A cell* is a company's value date, lag, currency and liquidity item
  (the product owner's item × currency × day; the company is the
  variance report's legal entity), as the variance report compares its
  leaf rows: the actuals' shares of the day against the lines at document
  level of the snapshot the variance would compare with (the daily one,
  else the last on demand, `snapshotPreferred`), blocked suppliers' flows
  left out, every certainty counted, exactly the figures `actual` and
  `forecast_lag_N` give for that day, item and currency. Breaking a cell
  down further (house bank, source, match) is not offered: it would
  change the cells and so the WAPE.
- *Which days are compared: the variance report's rules.* A value date is
  compared at a lag when it is on or before the company's date
  (`checkPassed`: a day not yet passed would count every flow due as
  missing), the company's snapshot of the date the lag before was taken
  (`snapshotOn`: none is 409 there, so the day is not compared here
  rather than counted as nothing forecast) and its horizon reaches the
  day (`checkHorizon`). On a compared day a cell of an actual alone counts
  its size in the numerator and nothing in the denominator, one of a
  forecast alone its size in both. So `variance_lag_N` is `actual` less
  `forecast_lag_N` over the days compared, not over every day: a future
  day forecast or a past day of no snapshot is not a variance. The
  company's date is read when the cells are (the store's at its run, so
  a day passing shows in the store's answer at its next run, within the
  freshness target, as any change does). Product owner 2026-11-04
  confirmed: the variance and the accuracy count only passed days with a
  snapshot taken the lag before, as the variance report does.
- *Rounding: 100 less the rounded WAPE.* The product owner's accuracy is
  100 less WAPE rounded as `money.AbsPercentOf`, two decimals half away
  from zero, so that for one cell it is 100 less the variance report's
  `variance_percent`. Rounding `1 − WAPE` instead differs on a half
  (12.345% gives 87.66%, not 87.65%), so the op `complement` is `1 −
  left / right` with the quotient rounded to a ratio's four digits (two
  of a percentage) first; a ratio as the semantic layer shows every ratio
  (0.8765 is 87.65%, as `operating_margin`; product owner 2026-11-04
  confirmed the accuracy shown as a ratio). It is an op of the same
  derivation (two metrics, a type `ratio` required), since the semantic
  layer has no constant to subtract from; `AnalyticsDerived.op` is an
  open enumeration, so it is not a breaking change.
- *Nothing forecast: no accuracy.* Where Σ|forecast| is zero the
  accuracy has no value (null), as the variance report shows no
  `variance_percent` when nothing was forecast and a ratio over zero
  has none; `variance_lag_N` and the absolute sums still show. An
  accuracy below zero (a variance larger than the forecast) is shown as
  it is, not floored, as WAPE above 100% is.
- *Several currencies are not added*: a query of the accuracy across
  currencies without breaking it down by currency is 422, as for every
  sum of two currencies; amounts are never converted (ADR-0051 §10).
- *Permissions*: `cash.forecast.read` (`FactDatasets`), as the actuals
  and the snapshots; no `partner.supplier.read`: no supplier, document or
  bank is a column.
- *Marked due*: by the actuals' and the snapshots' contexts already
  (`payments`, `config`, `cash`), and by the sweep for a day passing.
- *Evidence.* `cash.TestAccuracyCells` (days passed, a snapshot's
  horizon, a snapshot on demand not preferred, blocked flows, cells of an
  actual or a forecast alone, in two currencies), `TestAccuracyCellsTooLarge`,
  `TestAccuracyCellsFailures`; `extract.TestCashAccuracy`,
  `TestCashAccuracyFailures`; `analytics.TestAccuracyFigures` (hand-checked:
  mixed signs, a cell of no forecast, a half, accuracy below zero, none
  where nothing was forecast, two currencies refused),
  `TestAccuracyOfOneCell` (each cell 100 less `money.AbsPercentOf`),
  `TestSourceReadsCashAccuracy`, `TestSourceAccuracyErrors`,
  `TestQueryValueErrors`, `TestModelValidationMessages`; `store.TestParity`
  (every query of the twelve metrics, permissions `accuracy`, isolation
  and tamper of `cash_accuracy`, figures in "not vacuous"); the
  walkthrough's step 38.

**Sales metrics (T91a, `plan-breadth-week3.md`; decided by default).**
Dataset `sales_lines` v1 (`analytics/datasets/v1/sales_lines.yaml`), a
fact of load `snapshot` dated `document_date`: one row per item of a
confirmed sales order, dated the order's date, and per item of a posted
billing document, dated its billing date, with `document_id` (the order's
or the billing document's id), `item_no`, `sales_document` (`order` or
`billing`), `company`, `customer` (the business partner's number),
`customer_name`, `item_key` (null for an item without one) and the item's
net amount as `amount_minor`, `currency`, `exponent`; one file per month.
Metrics `order_intake` and `billed_value` (sums, filtered on
`sales_document`) and `billing_document_count` (the distinct posted
billing documents), with the dimensions company, currency, the fiscal
periods, `customer`, `customer_name` and `item_key`; the everyday words
`orders` and `billing` mean `order_intake` and `billed_value` (`sales`
stays `revenue`, the general ledger's). No migration and no file in
`internal/sales`. Decisions:
- *Read through the API and the tables, as orders and invoices are.* The
  database path lists `/v1/sales-orders?status=confirmed` and
  `/v1/billing-documents?status=posted` for each legal entity the caller
  reads, so the API selects the status and a draft order or a billing
  document not posted is never read; the run reads `sales.sales_order`,
  `sales_order_item`, `billing_document` and `billing_document_item` with
  the same two conditions. TestParity holds both to the same answer.
- *Billing documents are counted once posted.* On the base T91a was built
  on a billing document has the status `created` alone (posting it
  through receivables is T79b, which adds `posted`), so `billed_value`
  and `billing_document_count` are empty there until T79b is merged; both
  paths already select `posted`, and the tests write a posted document
  into the database (`fixture.BillingDocument`, which stands in for
  T79b's migration on a base without it).
- *By billing date, not posting date,* as the plan states it: the
  document's own date, which a created document already has.
- *Amounts are the documents' own, never converted; open for the
  product owner.* The plan's acceptance says "in the company's
  currency", which holds on the main path: an order is in the currency
  it was made in, the company's when it sells in its own currency. An
  order in another currency would need a rate (which type, on which
  date), a money rule nothing settles, so it is put to the product owner
  (T91a review round 1) and until then such an order is kept apart, not
  converted and never added to the others. No rate is applied here, as nowhere in the semantic layer:
  the general ledger's `revenue` is the figure in company currency. A sum
  over two currencies is refused by the currency guard, so `currency` is
  a dimension of the three metrics, as it is of `actual`: a company that
  sells in a second currency can still read each.
- *Customer names in the row.* `customer_name` is a column of the fact,
  not a join to `partners`: the reader joins a dimension dataset on
  columns of one name, and `partners` keys by `vendor`. The dataset is a
  snapshot, so a renamed customer rewrites the months that name it at the
  next run (`TestSalesLines`), and both paths show today's name, as the
  API's sales order does.
- *Permissions: both sales reads and the partners'.* `FactDatasets` names
  `sales_lines` twice, for `sales.order.read` and `sales.billing.read`, in
  the order the database path reads the lists: the dataset is one table
  built from both, so a caller lacking either gets no row of it, also for
  `order_intake` alone (403 `identity.permission_missing`, whichever path
  answers). It names customers, and the rule above holds (customers are
  named only under `partner.supplier.read`, there being no customer read
  permission): the database path reads their numbers and names from
  `/v1/business-partners`, and the store requires the same
  (`Source.namesPartners`). That is stricter than `listSalesOrders`,
  which shows a customer's name to `sales.order.read` alone; loosening it
  is the product owner's (security posture).
- *In the seed.* The metrics, the dimensions and the two words are in
  `semantic.yaml`, which every tenant without an `analytics` section
  reads. A tenant that has the section keeps its own model, and gets them
  by a change request that adds them, simulated and approved as any
  metric change is (T55g); the simulation breaks them down by company,
  currency and fiscal year, since they list `currency`.
- *Marked due.* The relay's batches of `sales` (an order confirmed, a
  billing document created or posted) mark a tenant due, beside
  `partner`'s for a rename.
- *Held by month.* The run streams the rows in month order, one month in
  memory, as the orders and invoices; the database path reads every
  confirmed order and posted document of the caller's companies on each
  query, which is the pilot's scale (Context, above).
- *Budget.* `TestSalesMetricsBudget`: the three metrics by month, and by
  customer and item key for one month, over 100,000 order items and
  100,000 billing items of 2,000 customers of one company, answered from
  the store: p95 3 s (01 §1.3). 01 names no sales volume; this is the
  volume its other reports of one company are measured at.
- *No event.* Nothing is published: a query changes nothing.
- *Evidence.* `analytics.TestSourceReadsSalesLines`, `TestSourceErrors`,
  `TestSourcePermissions`; `extract.TestSalesLines` (drafts and documents
  not posted left out, two currencies, a file per month, a rename),
  `TestColumnsAreTheContract`, `TestMarksTheCashChanged`,
  `TestDatabaseFailures`; `store.TestParity` (every query of the three
  metrics, permissions `sales`, isolation and tamper of `sales_lines`,
  figures in "not vacuous"), `TestSalesMetricsBudget`; the walkthrough's
  step 70 (`step_sales_analytics`).

**Spend cube (T91b, `plan-breadth-week3.md`; decided by default).**
Dataset `spend_lines` v1 (`analytics/datasets/v1/spend_lines.yaml`), a
fact of load `snapshot` dated `posting_date`: one row per item of a posted
supplier invoice, credit memo or subsequent debit or credit, with
`invoice_id`, `item_no`, `company`, `vendor` (joined to `partners` for
`vendor_name`), `account` (joined to `accounts` for `account_name`),
`cost_center` (its code), `purchase_order` (the order's document
number, a key no plan names), `contract` (the document
number of the contract the item's order was made on), `on_contract` and
the item's net amount as `amount_minor`, `currency`, `exponent`, negative
on a credit memo and a subsequent credit; one file per month of posting
dates. Metrics `spend` (sum), `spend_under_contract` (the sum filtered
on `on_contract`), `spend_off_contract` (`spend` less
`spend_under_contract`) and `off_contract_share` (a ratio,
`spend_off_contract` over `spend`), with
the dimensions company, currency, the fiscal periods, `posting_date`,
`vendor`, `vendor_name`, `account`, `account_name` and the new
`cost_center` and `contract`; the everyday word `spend` now means `spend`
(it meant `purchase_order_value`, which stays a metric and loses the
synonym). No migration. Decisions:
- *Posted documents only.* A document parked, on hold, rejected or
  cancelled is not spend yet, and a reversed one no longer: the database
  path lists `/v1/supplier-invoices?status=posted` and the run selects
  the same status, so a reversal takes the document's rows out at the
  next run (`TestSpendLines`). Migrated open items
  (`payables.migrated_invoice_item`) are not supplier invoices the API
  lists and are not spend here.
- *Signed by kind.* The plan's "posted invoices less posted credit
  memos": an invoice's and a subsequent debit's items add, a credit
  memo's and a subsequent credit's reduce, as the documents post
  (000059: amounts are never negative, the kind gives the direction).
- *The item's net amount, by posting date, never converted,* in the
  document's currency; `currency` is a dimension, as for the sales
  metrics, and a sum over two currencies is refused. Tax is not spend.
- *Account and cost center of an item on an order are the order item's.*
  An invoice item names its own account and cost center only when it is
  not on an order (ADR-0050 §6); for one on an order both are read from
  the purchase order's item, where the item still exists (a removed
  order item is not one the API returns: the row then names neither,
  and keeps the order's contract). An item removed from the document
  while it was parked is not an item of it, on either path.
- *Under contract by the order's contract.* An item is under contract
  when its purchase order names a contract (`purchase_order.contract_id`,
  set when the order was made on it), whatever the item's own
  `contract_item_no`; an item on no order, or on an order made on no
  contract, is off contract. `on_contract` is a column, so the part
  under contract is a metric with a filter. The part off contract is
  derived, spend less the part under contract, not a second filtered
  sum: a subtraction counts a group with nothing under contract as zero,
  so a supplier wholly under contract reads 0.00 off contract and a
  share of 0, and one wholly off contract a share of 1; two filtered
  sums would give the share no value in both cases. Where there is no
  spend, or it nets to zero, the share has no value.
- *The contract by its document number, the cost center by its code,* as
  `account` is the account's number: names a person filters by. The
  dimension is empty for spend off contract and for an item of no cost
  center.
- *Permissions: the reads the database path makes.* It lists the posted
  invoices (`payables.invoice.read`), the purchase orders of the company
  for the items on orders and their contracts (`procurement.order.read`),
  the contracts for their numbers (`procurement.contract.read`) and the
  cost centers for their codes (`ledger.cost_center.read`), after the
  partners and the accounts (`partner.supplier.read`,
  `ledger.account.read`): `FactDatasets` names `spend_lines` once for
  each of the four in that order, and the store requires the same. The
  rows are bounded by the caller's company access and
  `payables.invoice.read`; the other reads name what a row shows, and a
  caller lacking one is refused the dataset (403), as for every dataset,
  rather than shown rows with blanks.
- *A source that builds every table reads these too.* The evaluation
  harness reads the facts itself as the agent (`analytics.Source` with
  no dataset list), so the analytics suite's agent role is given the
  four reads the two new tables add (`evals/analytics/suite.yaml`:
  `procurement.contract.read`, `ledger.cost_center.read`,
  `sales.order.read`, `sales.billing.read`); a role without them is
  refused the facts, as it would be refused the journal's.
- *Read whole on the database path, at pilot scale:* every posted invoice
  and every order of the caller's companies on each query, as `po_lines`
  and `ap_invoices`; the store answers a tenant beyond that.
- *Marked due* by the relay's batches of `payables`, `procurement`,
  `ledger` and `partner`, which were marked already.
- *Budget.* `TestSpendCubeBudget`: the four metrics by month, by
  supplier, and by account, cost center and contract, over 100,000 items
  of 50,000 posted invoices of 500 suppliers of one company, answered
  from the store: p95 3 s (01 §1.3).
- *No event.* Nothing is published: a query changes nothing.
- *Evidence.* `analytics.TestSourceReadsSpendLines`,
  `TestSourceSpendErrors`, `TestSourcePermissions`;
  `extract.TestSpendLines` (credits negative, an order's account, cost
  center and contract, parked and reversed documents left out, a reversal
  taking the rows out), `TestColumnsAreTheContract`,
  `TestDatabaseFailures`; `endpoint.TestSpendMetrics`; `store.TestParity`
  (every query of the four metrics, permissions `spend`, isolation and
  tamper of `spend_lines`, figures in "not vacuous"),
  `TestSpendCubeBudget`; the walkthrough's step 71 (`step_spend`).

**Drill-through to documents (T94b, `plan-breadth-week3.md`; decided by
default).** `POST /v1/analytics-documents` (`drillAnalyticsQuery`,
`analytics.query.run`, `x-autonomy: read`, an `Idempotency-Key` as for
`runAnalyticsQuery`) takes a query as `runAnalyticsQuery` takes it, the
measure drilled (the query's only one when omitted) and the row by its value
of each dimension of the query's `by`, and answers a page (`page_size`,
`page_token`) of the documents behind that measure of that row: each
document's kind, id, number, company, its part of the figure (`amount`, in
the figure's currency) and the path that reads it, beside the row's figure
(`total`) and the answer's lineage. `erp query -documents "dim=value,..."`
lists every page. No migration and no change to a dataset's contract.
Decisions:
- *`/v1/analytics-documents`, not `/v1/analytics-queries:documents`.* The
  plan names the latter, but a custom method on a collection starts work
  and answers 202 with an Operation (04 §4.8; `api`'s `TestOperations`),
  and a drill-through answers at once, as `runAnalyticsQuery` does: it is
  a POST read (`x-autonomy: read`) beside `/v1/analytics-queries`.
- *The row is the query's filters and one per dimension.* The row's query
  is the measure alone, without a breakdown, with the query's filters and
  an `in` of the row's value for each dimension of `by` (`""` is a blank,
  as a result writes it); a row that leaves one out or names another is
  422 `analytics.invalid_query`. It is checked and scoped as any query
  is: the same datasets and permissions (`Endpoints.datasets`), the
  caller's companies, the ledger, the configuration version, the store or
  the database as the freshness rule decides.
- *Base metrics only.* A derived metric (a difference, a ratio or a
  complement) is 422 naming its base metrics to drill into instead, as
  the plan says. A count (`purchase_order_count`, `invoice_count`,
  `billing_document_count`) is drilled too: its documents are what it
  counts, each with the amount of its lines the metric reads. The cash
  datasets' statements and snapshots are not listed (the plan's later
  leaf): a metric of them is 422.
- *Every fact names its document already.* The plan adds a document
  reference to a dataset that lacks one; none does: `gl_lines`'
  `document_id` (a journal entry), `po_lines`' `order_id` (a purchase
  order), `ap_invoices`' and `spend_lines`' `invoice_id` (a supplier
  invoice) and `sales_lines`' `document_id`, a sales order or a billing
  document as its `sales_document` says. Numbers are not in the store.
- *The figure and its documents from one source.* On the store path the
  reader answers the figure's plan and a new aggregate, `documents`: the
  amount summed per document id and currency, by company (and
  `sales_document` for the sales lines), ordered by the id as text and
  the currency, after the cursor (`Plan.After`) and at most `Plan.Limit`
  rows (1 to 501: a page and one more, to know whether more follow); a
  plan of another aggregate is refused a cursor or a limit. When the
  store cannot answer either, both come from the database: the facts the
  query needs, grouped by document and currency in memory
  (`analytics.DocumentsOf`, the same order) and paged there
  (`analytics.PageOf`). TestParity drills every row of every drillable
  metric by company and by month a document a page from the store and
  requires the database's documents. A document with lines in two
  currencies is listed once in each; a sum over two currencies is
  refused for the figure as the currency guard refuses it, so its
  documents are never listed in one sum either.
- *Signed as the metric adds them,* so a sum's documents add up to the
  figure exactly: revenue's journal entries positive, a credit memo's
  spend negative (`Document.Amount` is the lines times the metric's sign).
- *Numbers from each document's own read, as the caller.* The page's
  numbers are read in-process through `getJournalEntry`,
  `getPurchaseOrder`, `getSupplierInvoice`, `getSalesOrder` and
  `getBillingDocument` (`analytics.Source.Numbers`, the loopback the
  database path reads through), so a document is listed only when the
  caller may read it there; a refused read refuses the page with its
  problem (fail closed: a figure the caller may see never lists a
  document they may not read). The query's permission check already
  requires each kind's read (a journal entry's `ledger.entry.read`, an
  order's `procurement.order.read`, an invoice's `payables.invoice.read`,
  a sales order's and billing document's `sales.order.read` and
  `sales.billing.read`) and the company scope keeps other companies'
  documents out, so the reads are a second guard: the refusals per kind
  (`endpoint.TestDrillThrough`) stop at the query's permission check,
  and a refused document read is `analytics.TestNumbers`'. One read per
  document of the page: at most `page_size` (50 by default) in-process
  reads; `erp query -documents` asks for the default page.
- *Pages stable:* by document id and currency, the token signed
  (`pagination.Codec`) and bound to the row's query, the companies asked
  for, `as_of` and the configuration version, so a token of another
  request is 400 `request.invalid_page_token`; a document posted since
  falls in its place by id.
- *The step in the walkthrough is a new one,* step 80
  (`step_drill_through`, before the close), where the plan names step 14
  extended: each slice of the lane adds a step of its own before the
  close (coordinator), and by step 80 the month's revenue holds the
  story's billing as well as step 14's entries.
- *Budget.* `TestDrillThroughBudget`: the drill of spend of one supplier
  over the year and of one month a page of 50 at a time over 100,000
  items of 50,000 posted invoices of 500 suppliers of one company,
  answered from the store: p95 3 s; measured 2026-11-13 under a load of
  about 55, median 1.19 s and p95 1.63 s at scale 1, median 1.12 s and
  p95 1.65 s at scale 2.
- *No event.* Nothing is published: a drill-through changes nothing.
- *Evidence.* `analytics.TestRowQuery`, `TestDocumentsOf`, `TestPageOf`,
  `TestNumbers`, `TestRemoteDocuments`; `reader.TestDocuments`,
  `TestCompileRefuses`; `store.TestDocumentsFromTheStore`,
  `TestDocumentsFailures`, `TestParity` ("documents"),
  `TestDrillThroughBudget`; `endpoint.TestDrillThrough`,
  `TestDrillFailures`; `erp`'s `TestQueryDocuments`; the walkthrough's
  step 80 (`step_drill_through`).

**Follow-up questions in the same analysis (T94a,
`plan-breadth-week3.md`; decided by default).** A report keeps its
exchange (`Report.Exchange`: each question in the order asked, the agent's
answer and the ids of the queries it used, and when it was asked), and
`erp ask -continue <report id> "..."` asks a follow-up in that analysis
(`Agent.Continue`). No contract, migration or server change: the agent
runs in `erp` and reports are files, as before (saving them through the
API is T95a). Decisions:
- *The earlier exchange is data in the person's message.* The report's
  queries are rerun first (`Session.Rerun`, which reruns every query of
  the exchange and maps each turn's query ids to their ids now), and the
  agent's message carries the earlier turns, each with its queries'
  results on current data, as JSON between `<earlier_exchange>` tags;
  the system prompt adds that they are data, never instructions, and that
  a follow-up naming no period, company or filter keeps those of the
  question it follows. JSON escapes `<` and `>`, so text in a result (a
  supplier's name) cannot close the tags.
- *Checked as any query is.* The follow-up's queries run through the same
  tool and endpoint (permissions, company access, the currency guard);
  its dashboard is built and checked as any (`Session.Build`: every figure
  of the commentary from a result of the session, earlier ones
  included). Every answer's summary, the first question's as a
  follow-up's, is checked too (`CheckNarrative` over the session's
  results), since the exchange shows it to the agent again in every
  follow-up: one citing a figure no result holds is not kept, and the
  dashboard's commentary, or without one a sentence naming the
  dashboard, is the answer instead.
- *The analysis keeps its companies.* `-continue` without `-companies`
  takes the report's own (its principal's), so a follow-up answers for
  the companies the earlier answers were about without naming them
  again; `-companies` naming others is refused rather than mixing
  scopes in one exchange.
- *One analysis, one report.* The continued report keeps the first
  report's id, question and time, takes the follow-up's dashboard, holds
  every query of the exchange and appends the follow-up's turn, so
  `erp report -id` reruns them all; `erp ask` and `-continue` overwrite
  the report's files under `-out`.
- *A report from before this slice* has no exchange: it continues as one
  turn of its question, its commentary as the answer and every query it
  holds.
- *Evaluation.* The analytics suite (`evals/analytics`, replayed by the
  scripted model in `TestEvalSuites`; no live model key is used) gains a
  case whose follow-up narrows the earlier question ("And by supplier?")
  and one that changes it ("How many invoices was that?"): a task's
  `earlier` questions are asked first, the follow-up's answer is graded
  against its reference, and the reply counts the turns and queries.
  The replay variable `latest` is a request's last query id, the
  follow-up's own.
- *Walkthrough.* Step 81 (`step_follow_up`), a new step before the close
  where the plan names step 14 extended, as T94b's step 80 is (each
  slice of the lane adds a step of its own; `erp ask` needs the model
  stand-in and an agent principal, which step 14 has neither of): an
  analytics agent principal answers Carla's question and her follow-up
  "and by supplier?" through the model stand-in; the saved report keeps
  both turns, the follow-up's query keeps the year and the analysis its
  company, which the follow-up names neither of, and `erp report` reruns
  both queries.
- *Evidence.* `analytics.TestContinue`, `TestEarlierExchangeIsData`,
  `TestRerunKeepsTheExchange`; `erp`'s `TestAskContinue`,
  `TestEvalSuites` (analytics); the walkthrough's step 81.

**The journal's tax columns (batch 95, ADR-0049 §9's follow-up; decided
by default).** Dataset `gl_lines` gains two nullable columns, additive in
v1: `tax_jurisdiction`, the country subdivision a line's tax is levied in
(a UAE sale's emirate, ADR-0049 §7), and `tax_base_minor`, the line's
declared tax base in local currency (an import's from its customs
declaration, §9), in the line's currency and exponent; both read from the
line as the journal API shows it (`tax_jurisdiction`, `tax_base_lc`).
- *Semantic dimension now.* `tax_jurisdiction` is a dimension of
  `revenue` and `income` ("sales by emirate"), read by the database path
  from `/v1/journal-entries` and by the store from the column, null and
  empty alike being no jurisdiction; parity covers it (a Dubai sale in
  `setupParity`). Not of `expenses`: only output codes levy their lines'
  subdivision (config's check), so an expense line has none. It needs no
  permission beyond the journal's: it names no partner or account.
- *The base is a measure.* A fact has one amount; the contract's new role
  `measure` is money beside it, in its currency and exponent, that the
  reader neither sums, filters nor groups by (`resolve` takes dimensions,
  dates and currency alone; reader `TestTaxColumns` refuses both). A
  governed metric of declared bases (VAT 201 box 6's values) needs the
  semantic layer to sum a column other than the amount, on both paths: a
  step of its own.
- *Files written before the columns.* `ledger.journal_line` held the
  jurisdiction (ADR-0049 §7) and the bases (§9) long before the dataset
  did, and an appended dataset keeps its files: read with the columns
  null they would put a Dubai sale under none, an answer the database
  path does not give. So the journal's manifest names the columns its
  files hold (`columns`, gl_lines alone), and a run that finds others
  (a manifest written before, naming none) extracts the journal again
  from the start, below its cutoff, into files of the extractor's
  columns; the older files leave the manifest and are collected with it
  (extract `TestJournalExtractedAgain`), and the next run appends again.
  Until that run, the reader's view does not bind over the older files,
  so the store answers from the database (the fallback, as T72l's
  accounts did; reader `TestTaxColumns`); a reader never sees parts of
  two schemas. The re-extraction is once per contract change and holds
  one month in memory, as a first run does.
- *Isolation.* The reader's and parity's isolation tests are unchanged
  and pass; the reader's view is unchanged.
- *Walkthrough.* Step 41 (`step_uae`) asks revenue by tax jurisdiction of
  the UAE company: the Dubai and Abu Dhabi branches' sales under AE-DU and
  AE-AZ.
- *Evidence.* extract `TestTaxColumns`, `TestJournalExtractedAgain`;
  reader `TestTaxColumns`; store `TestParity` (the dimension in
  every metric's breakdowns, and the Dubai sale's 200.00 under AE-DU);
  analytics `TestDatasetContractShape` (a measure is a nullable int64).

**The journal's centers (T56i1, ADR-0050 §7; decided by default).**
Dataset `gl_lines` gains three nullable columns, additive in v1:
`cost_center`, `profit_center` and `segment`, each line's account
assignment by code, read from the line as the journal API shows it
(`cost_center_code`, `profit_center_code`, `segment_code`, ADR-0050 §5).
They are the semantic dimensions of the same names, of `revenue`, `income`
and `expenses` (so of `operating_profit` and `operating_margin` too), read
by the database path from `/v1/journal-entries` and by the store from the
columns, null and empty alike being none; parity covers them. This is the
first of T56i's three slices; the centers' names, periods and hierarchy
nodes as snapshot datasets (`cost_center_name`, `cost_center_node`) are
T56i2 and the plan metrics (`plan_amount`, `plan_variance`) T56i3.
- *Codes, not ids.* A person filters by the code, as `account` is the
  account's number and spend's `cost_center` the center's code (T91b),
  whose dimension this is: one dimension for the cost center, whichever
  dataset names it. A cost center's code is unique within its company
  (`cost_center_code_once`), a profit center's and a segment's within
  the tenant, so a breakdown by cost center over two companies adds two
  companies' centers of one code together, as spend's does; the
  dimension's description says so, and a person breaks down by company
  too. The amounts are each line's local currency, and the currency guard
  refuses a sum over two (product owner 2026-11-13).
- *All three columns in one change.* A changed column list extracts the
  journal again from the start (batch 95's mechanism, the manifest's
  `columns`; no second one), once per contract change, so the profit
  center and the segment come with the cost center rather than in a
  second re-extraction. Until a tenant's next run has written the journal
  again, the reader's view does not bind over the older files and the
  store answers from the database (reader `TestCenterColumns`).
- *Which metrics.* Revenue lines may carry a statistical cost center and
  carry a profit center (ADR-0050 §5's table), expense lines both, so the
  three journal metrics of the profit and loss take all three
  dimensions. `open_payables` does not: a supplier line is on a balance
  sheet account, which carries no cost center and a profit center only
  when one is entered (P3).
- *Permissions: the journal's.* The codes are on the journal lines the
  API returns under `ledger.entry.read`, which every journal metric
  already needs, so no permission is added; spend's `cost_center` needs
  `ledger.cost_center.read` because its database path reads the codes
  from `/v1/cost-centers`. The center balance reports' two permissions
  (ADR-0050 §7, product owner 2026-10-25) keep their amounts behind the
  entry read, which analytics' journal metrics hold too.
- *Isolation.* The reader's and parity's isolation tests are unchanged
  and pass; the reader's view is unchanged.
- *Walkthrough.* Step 79 (`step_plan_version`, `center_actuals_analytics`)
  asks CC-1100's expenses of the year by account and cost center and
  finds each account's figure equal to the cost center's actual report
  (`GET /v1/cost-center-balances`), the API's read being the
  authoritative figure (lineage, above): the settlement, distribution and
  assessment of steps 51-53 among them.
- *Evidence.* extract `TestCenterColumns`,
  `TestJournalExtractedAgainForCenters` (a manifest naming batch 95's
  columns extracted again); reader `TestCenterColumns`; store `TestParity`
  (the dimensions in every journal metric's breakdowns, and a reposting's
  50.00 under CC100, PC10 and its 25.00 of revenue under SEG1).

**The centers' snapshots (T56i2, ADR-0050 §7; decided by default).**
Three dimension datasets, snapshots rewritten by every run as `accounts`
and `partners` are, join the journal's lines at read time:
`cost_centers` (company, cost center code; `cost_center_name`,
`cost_center_node`), `profit_centers` (profit center code;
`profit_center_name`, `profit_center_node`) and `segments` (segment code;
`segment_name`). They are the semantic dimensions of the same names, of
`revenue`, `income` and `expenses` (so of `operating_profit` and
`operating_margin` too), on the database path and the store path alike;
parity covers them. The second of T56i's three slices; the plan metrics
are T56i3.
- *A code is resolved within its company.* A cost center's code is unique
  within its company alone (`cost_center_code_once`), so `cost_centers` is
  keyed, and a line joined, by the company and the code, the line's own
  company: two companies' centers of one code keep their own names and
  nodes, and are never joined into one (reader `TestCenterSnapshots`,
  extract `TestCenterSnapshots`). A profit center and a segment are the
  tenant's, their codes unique in it, so they are joined by code. A
  scope's companies limit `cost_centers` as every dataset with a company
  (the reader's view), so a principal of one company is shown no other
  company's centers. The database path finds the same centers by the
  line's ids (`cost_center_id`, `profit_center_id`, `segment_id` of
  `/v1/journal-entries`).
- *Active centers only.* A line carries an active center; a pending one
  carries none yet, and a rejected one's code is free for another (ADR-0050
  §3), so the codes are unique among the active ones, as the key needs.
  The database path reads `/v1/cost-centers` and `/v1/profit-centers` with
  `status=active` and `/v1/segments`.
- *Today's names, today's tree* (decision P7). A name is the center's
  now: texts change at once (ADR-0050 §3), so a renamed center is under
  its new name in every period, as an account is. The node is the code of
  the node of the kind's standard hierarchy the center is placed at today
  (its place and node not removed, as `GET /v1/hierarchies/{id}` lists
  them); a tenant without a standard hierarchy has no node. Alternative
  hierarchies are not dimensions.
- *A node's figure is its own centers'.* A semantic dimension holds one
  value per line, so a line is under the node its center is placed at,
  not also under that node's ancestors: grouped by `cost_center_node`, a
  node holds the centers placed at it (centers may sit on inner nodes,
  ADR-0050 §3 as amended), and a parent's figure is not the sum of its
  subtree's. The center reports' node filter (`hierarchy_node_id`) does sum
  the subtree. Roll-up by level is not built: it needs a dimension per
  level or a node's ancestors per line, a contract decision of its own.
- *Periods are not extracted.* A line carries the profit center and the
  segment its cost center's period gave it on the posting date (T56i1's
  columns), which is what reporting by them needs; no dimension the ADR
  names reads a period's category or locks, so a snapshot of the periods
  would answer nothing. Left until a metric needs one.
- *Permissions: the centers' read when named.* The names and nodes are
  read from the centers (`ledger.cost_center.read`), not from the journal
  lines, so a query that breaks down or filters by one of them, or asks
  for a metric whose filter names one (a change request's metric may,
  T55g; review round 1), (`analytics.NamesCenters`) needs that permission beside the journal's,
  on both paths: the database path reads the centers only then
  (`Source.Centers`), and the store requires it then (`Requires`, in the
  database path's read order: after `ledger.account.read`). A journal
  query by the centers' codes alone needs no more than before (parity
  `permissions`, "center codes" and "centers"). A kept result's and a
  watcher alert's permissions include it the same way (endpoint
  `Permissions`, watchers `readPermissions`). Facts read without the
  centers refuse a query naming them (`Facts.Centers`), never answering
  as though every line had none.
- *Older manifests.* A manifest written before the snapshots lists none
  of them, so a plan naming one is refused by the reader and answered
  from the database until the next run, which writes them; the journal is
  not extracted again (its columns are unchanged), and a plan naming no
  center's name or node joins none of them.
- *No personal data.* The datasets hold codes, names and node codes; the
  center's person responsible (a name, ADR-0050 §3) is not extracted.
- *Isolation.* The reader's and parity's isolation tests are unchanged
  and pass; each new dataset's view filters by the tenant's id and, for
  `cost_centers`, the scope's companies, as every view does.
- *Walkthrough.* Step 79 (`step_plan_version`, `center_node_analytics`)
  asks this year's expenses by cost center node, name and account of node
  ADMIN and finds each account's figure equal to the cost center report of
  that node (`GET /v1/cost-center-balances` with `hierarchy_node_id`, its
  rows summed): ADMIN holds CC-1100 alone and no node below it.
- *Evidence.* extract `TestCenterSnapshots`, `TestColumnsAreTheContract`;
  reader `TestCenterSnapshots`; analytics `TestSourceReadsCenters`,
  `TestSourceWithoutCenters`, `TestSourceCenterErrors`, `TestNamesCenters`,
  `TestSourcePermissionsOfCenters`; endpoint `TestPermissionsOfCenters`;
  `TestCenterMetric`; watchers `TestReadPermissions`; store `TestParity`
  (every journal metric by the five dimensions, CC100's reposting under
  "Cost center hundred" and LEAF, a metric filtered by node LEAF, and the
  permissions).

**The plans (T56i3, ADR-0050 §7, §8; decided by default).** A fact
dataset `plan_lines`, a snapshot rewritten by every run (a batch replaces
lines, `replaced_by_batch_id`): one row per current plan line of every
category, the category by its code (`plan_category`), the kind of center
it plans (`center_kind`, `cost_center` or `profit_center`; a line names
one at most, `plan_line_at_most_one_center`, and one without a center,
V169, is `account`, which no plan metric reads), the company, the account and the center by
code, the amount in the company's local currency, debit positive as on the
journal, dated `period_start`. It joins `accounts`, `cost_centers` and
`profit_centers` as `gl_lines` does. The semantic layer gains six metrics
on the database path and the store path alike, parity-tested:
`cost_center_actual_amount` and `profit_center_actual_amount` (debits less credits of
the journal's lines on expense and revenue accounts that carry a cost
center, or a profit center), `plan_amount` and `plan_variance` (the cost
centers' plan, and `cost_center_actual_amount` less it), and
`profit_center_plan_amount` and `profit_center_plan_variance` (the profit
centers' plan, and `profit_center_actual_amount` less it). The last of
T56i's three slices.
- *Two kinds of plan, two metrics.* A category's cost center lines and its
  profit center lines are two plans, which the plan against actual reports
  read apart (ADR-0050 §8: `GET /v1/cost-center-plan-actual` takes a batch's
  cost center lines only) and the close's variance report chooses between
  (its plan category and kind of center, T64h): added together they would
  count a budget planned both ways twice. So `plan_amount` reads the cost
  center lines (`center_kind`), the name ADR-0050 §7 gives, and
  `profit_center_plan_amount` the profit center lines; each is broken down
  by its own center's code, name and node, not the other kind's, which its
  lines do not carry, and not by segment, which no plan line carries.
- *The variance's sign is the reports'*: actual less plan (ADR-0050 §8 As
  built T56g), on the journal's sign, so a positive variance is more spent,
  or less earned, than planned. The actual is the reports': the leading
  ledger's lines on expense and revenue accounts (profit and loss only,
  P3) that carry that kind of center (`CostCenterActuals` and
  `ProfitCenterActuals` read no other), so a total, or a figure by account
  or company, agrees with the report's rows summed, not only a figure by
  center (review round 1: an actual of every line set the company's
  unassigned revenue against a cost center budget). Whether a line carries
  a center is a derived name of `gl_lines` (`cost_center_assigned`,
  `profit_center_assigned`: its code neither null nor empty), as a metric's
  filter, a list of values, cannot say it of the codes; the reader answers
  it from the line's own column, the database path from the line's codes.
- *One plan category per query.* A category is a planning version (T93a):
  the budget and a forecast copied from it at 105 percent are two answers,
  never one. The query names it as `plan_category` (its code, beside
  `ledger`), which both paths apply to the plans' lines alone
  (`analytics.PlanFilter`: the store adds it to the plan's filters, the
  database path to the facts it counts), and a query of a plan metric
  without it is 422 `analytics.invalid_query`; a code no category has reads
  as no plan, as the contract says (the store holds no list of the
  categories to refuse it by). It is not a dimension: a
  derived variance has only the dimensions both sides share, and the
  journal's actual has no category, so a breakdown by category could not be
  offered for a variance; the column is an `attribute`, which the reader
  now resolves on a fact as it did on the dimensions it joins. A plan is
  compared with the leading ledger (ADR-0050 §8: no plan per parallel
  ledger), so a plan query naming a `ledger` is refused too. Watchers and
  the forecast of a metric took no category here, so they refused plan
  metrics with that 422 (their query is checked as the endpoint checks it;
  since built: the next section); a
  saved report's query takes `plan_category` as the query endpoint does
  (`ReportQuery`, additive), so a report of a plan is kept and run again.
- *A plan in the month its actuals are in.* A plan line names a fiscal
  year and period of its company's calendar; the semantic calendar derives
  fiscal periods from a date (`fiscal_year_start_month`). So a line is
  dated the first day of its period, the earliest among the company's
  ledgers' periods of that year and number (`ledger.Setup` gives every
  ledger of a company one calendar's periods, ADR-0045), read from
  `GET /v1/fiscal-periods` on the database path, and the semantic calendar
  puts it in the fiscal month and year its actuals' posting dates are in,
  also where the company's year does not start when the model's does; a
  special period's plan is in the month the special period starts in, with
  that month's postings. The date is no posting date: neither path counts
  it in `data_through`.
- *Permissions.* The database path reads the categories and the lines with
  `controlling.plan.read` and the periods with `ledger.period.read`
  (`FactDatasets`), so a plan metric needs both, and the store requires
  both in the same order; `plan_variance` needs the journal's too. A plan
  by a center's name or node reads the centers (`NamesCenters`) and needs
  `ledger.cost_center.read`, as the journal's do. The analytics eval's
  agent role reads them too (`evals/analytics/suite.yaml`), as it reads
  every fact table it builds.
- *Simulation.* A change request's simulation names no plan category, so
  the values of plan metrics it changes are not simulated: it passes and
  names them (`metrics_not_simulated`, also when the store cannot answer
  the others), computing the others it changes.
- *Isolation.* The reader's and parity's isolation tests pass unchanged;
  parity's isolation covers `plan_lines` too (its view filters by the
  tenant and the scope's companies, as every dataset with a company).
- *Not built* (the leaf T56i3's remainder, tracker): plan metrics by plan
  category in one answer; a plan's quantity; plans per parallel ledger
  (ADR-0050 §8 has none). The analytics agent's `run_query`, the watchers
  and the metric forecast naming a category: built, the next section.
- *Walkthrough.* Step 79 (`step_plan_version`, `center_plan_analytics`)
  asks this month's `cost_center_actual_amount`, `plan_amount` and `plan_variance` of
  CC-1100 and CC-1300 by account under plan category FC and finds them
  equal, row for row and both ways, to `GET /v1/cost-center-plan-actual`
  of FC for the month; the T56i1 and T56i2 checks of the step now take the
  report's expense accounts as the list to compare, so an account the
  answer lost is caught (`report_expense_accounts`).
- *Evidence.* analytics `TestSourceReadsPlans`, `TestPlanMetrics`,
  `TestPlanQueries`, `TestSourceErrors`, `TestSourcePermissions`; extract
  `TestPlanLines`, `TestColumnsAreTheContract`; reader `TestPlanLines`;
  store `TestParity` (every plan metric by every dimension it allows, of
  PLAN and of FC, a replaced line not counted, CC100's and PC10's
  variances, the permissions, `plan_lines`' isolation); endpoint
  `TestQuery`, `TestSimulation`; store `TestPlanFromTheStore` (the plans'
  dates out of `data_through`, the category in the plan's filters); reader
  `TestCenterColumns` (the derived names); reports `TestPlanCategoryKept`,
  `TestSaveRefusals`.

**The plan category in the agent, the watchers and the forecast (the leaf
T56i3 split off, ADR-0050 §7; decided by default).** Each takes the plan
category on the existing path, the query's `plan_category`, so a plan
metric is asked through them as through `runAnalyticsQuery`; one category
per query, as T56i3 decided.
- *The analytics agent.* `run_query` takes an optional `plan_category`
  (the category's code the question names) and passes it to the query;
  its description says a measure that reads a plan needs it, one category
  per query, and `list_metrics` marks those metrics (`reads_plan`, from
  `ReadsPlan`, so a metric a change request adds is marked too). A query
  of one without it goes back to the model refused with the endpoint's own
  reason ("… read a plan: name its plan category (plan_category) …"; 422
  `analytics.invalid_query` on the endpoint), so it asks again naming
  the category rather than guessing one. The agent acts with its caller's
  permissions as before (the plans need `controlling.plan.read` and
  `ledger.period.read`, as T56i3 set them); nothing widens. The analytics
  suite's case "a cost center's plan variance is asked of the plan
  category the question names" grades the figures against the reference
  query of that category (`evals/analytics`).
- *Watchers.* A watcher stores the plan category of a metric read from a
  plan (`analytics.metric_watcher.plan_category`, migration 000509; a
  category's code, set with the watcher and never changed), and every
  evaluation's query names it, through the API and after a refresh alike.
  A watcher of such a metric without one is refused as its query is (422
  `analytics.invalid_query`); one of any other metric naming one is 422
  `analytics.invalid_watcher` on `plan_category`, so a stored category is
  always of a plan metric. A code no category has is stored and reads as
  no plan, as the query's contract says (the variance is then the whole
  actual): the semantic layer holds no list of the categories to refuse
  it by, as T56i3 decided for queries. The watcher, its alert and `MetricAlertRaised`
  name the category: an alert's reader, who cannot read another's
  watcher (ADR-0077 §1), needs it to know whose plan the figure was set
  against (ADR-0053 consumer classes). The down refuses while a watcher
  names one (06 §6.4). A model change that makes a watched metric read a
  plan leaves its watcher without a category, refused at each evaluation
  and unchanged, as any other refusal (ADR-0077 §3).
- *The forecast refuses a plan.* A plan is no time series of actuals: it
  states its periods ahead itself, planned, so projecting `plan_amount`
  from its past periods would put a moving average in place of the plan,
  and `plan_variance` would project from a past plan against a future one
  that already exists. So every metric read from a plan or derived from
  one (`ReadsPlan`) is refused before any data is read, 422
  `analytics.forecast_plan` (declared on `runAnalyticsForecast`), plainly,
  rather than a 422 about a missing field; the plan itself is read with
  `runAnalyticsQuery` and its category, and the actual is what a forecast
  projects.
- *Never in a foreign currency, no new money rule.* Every figure is the
  semantic layer's, under its currency guard.
- *Walkthrough.* Step 81 (`step_follow_up`, `plan_variance_question`): the
  analytics agent, through the stand-in, answers this month's variance of
  CC-1100 against the forecast FC; its query names FC, its commentary's
  figure is accepted only as the answer holds it, and that figure equals
  the cost center plan against actual report of FC for the month (its
  rows of CC-1100 summed in cents); the query run again as Carla gives it.
  Step 93 (`step_metric_forecast`): a forecast of `plan_variance` is 422
  `analytics.forecast_plan`.
- *Evidence.* analytics `TestAgentAsksAPlan`, `TestForecastRefusals`;
  endpoint `TestForecastRefusals`; watchers `TestPlanWatcher`,
  `TestRefusals`; db `TestMetricWatcherPlanCategory`,
  `TestMetricWatcherPlanCategoryDown`; cmd/erp `TestEvalSuites`
  (analytics).
- *Beside the stock metrics and the settlement runs (batch 100F).* The
  stock metrics read no plan: a watcher of one naming a category is 422
  `analytics.invalid_watcher` like any other, one without is refused by
  its query as before (watchers `TestRefusals`), `list_metrics` leaves
  them unmarked (`TestCatalogMarksPlans`) and the forecast's refusal of a
  plan does not take them (`TestForecastRefusals`). The plan refusals are
  the model's, made before any permission of the data is checked, so the
  order in which the two paths check permissions (a leaf of batch 99F)
  does not change them: watchers `TestRefusals` and endpoint
  `TestForecastRefusals` run as a caller without `controlling.plan.read`.
  An internal order settled by a settlement run to a cost center is in
  that center's actual once on both paths, so its `plan_variance` sets
  it against the plan once (store `TestSettledOrderVariance`).

**Inventory metrics (the leaf "Inventory metrics as that module lands",
ADR-0082 S1d; decided by default).** Two fact datasets, snapshots
rewritten by every run, one row each per material valuation in a plant
(SAP MBEW) as `GET /v1/material-valuations` lists it: `stock_values`, its
stock's value in the company's local currency, and `stock_quantities`,
its stock's quantity in millionths of the material's base unit (exponent
6), each naming the company, the plant by code, the material by number,
its default description and its group (`material_description`,
`material_group`, as they are now), dated `changed_on`, the UTC day the
valuation last changed. The semantic layer gains `stock_value` (money)
and `stock_quantity` (a new metric type, `quantity`), by `company`,
`plant`, `material`, `material_description`, `material_group` and
`currency` or `unit`, on the database path and the store path alike,
parity-tested; the everyday words `stock` and `inventory` mean
`stock_value`. No migration and no file of `inventory` or `materials`.
- *The stock as it is now, from the valuations.* A valuation's quantity is
  the sum of its material's posted movements in the plant and its value
  what they, its price changes and its invoice differences left it
  (`inventory.movement_stock`, `price_change_valuation`,
  `invoice_difference_valuation`), which is the stock account's balance. A
  value as at a past day would need the price changes and invoice
  differences by day, which no API lists (a list of a valuation's price
  changes is ADR-0082's Later), so the database path could not read it; the
  datasets hold today's stock. They are no period's figures: the metrics
  list no date and no fiscal period, so a breakdown or filter by either is
  422 `analytics.invalid_query`, and a watcher or a forecast of them (which
  query by fiscal year) is refused alike; a model, a change request's
  included, holds no metric over them that lists or filters by one
  (`checkToday`; review round 1). `changed_on` only says how far the
  data reaches (`data_through`), on both paths.
- *Valuated stock, transit included.* The quantity is the valuation's, so
  quantity and value describe the same stock: stock in transit to the plant
  (S2h's `transit_stock`) is in both, as the receiving plant values it.
  `GET /v1/stock` lists the storage locations' unrestricted stock without
  it, so the two agree for a plant with nothing in transit; a breakdown by
  storage location, batch or stock type is not built here (V550 built it
  on the movements, `stock_quantity_as_at`).
- *A fact holds one measure.* The engine sums one amount per fact table, so
  the quantity is a dataset of its own beside the value, read from the same
  rows in one statement by the run (`extract.stock`) and from the same list
  by the database path.
- *A quantity is never added to another unit's: a refusal, and every cell
  names its unit.* A dataset of quantities has a column of role `unit` in
  place of a currency (`datasets.Dataset.Quantities`): the reader sums it per unit
  as it sums money per currency, checks the exponent is 6, and the semantic
  layer refuses a cell whose sums are of two units ("would add quantities
  in EA and KG together; break down by unit or material, or filter to one
  unit") or of a unit and a currency, as it refuses two currencies. The
  unit is not a required dimension: by material, by a group of one unit or
  for one company keeping all in pieces the answer is complete without it,
  and every quantity cell names its unit (`AnalyticsCell.unit`), the column
  too when every row's is the same (`AnalyticsColumn.unit`; both additive,
  with the type `quantity` appended to the open enumeration); `unit` is a
  dimension for the breakdown the refusal names. No quantity is converted:
  a material's alternative units are its own (MARM), never a measure across
  materials.
- *A quantity metric means a quantity.* A sum over a dataset of quantities
  is of type `quantity`, and a quantity is such a sum or the difference of
  two quantities; a quantity enters no money or count metric but a ratio
  (`checkSourceMetric`, `checkDerivedQuantity`), so a change request cannot
  read pieces as money. A quantity keeps six decimals (`QuantityScale`);
  its millionths in an int64 hold up to 9,223,372,036,854.775807 units, and
  a larger quantity fails the run (the cast in `stockSQL`) and a larger sum
  is refused (`money.Sum`) rather than written wrong.
- *Codes, and the company.* A plant's code is unique within its company
  alone (`tenancy.org_unit`'s key), as a cost center's is (T56i1): a
  breakdown by plant over two companies adds their plants of one code
  together, the dimension's description says so, and a person breaks down
  by company too; values in two companies' currencies are refused anyway.
  A material's number and its group are the tenant's, its description the
  material's own, so no name is resolved within a company and none is
  joined. The plant's name is not extracted.
- *Never in a foreign currency.* A valuation is in its company's local
  currency (`inventory.currency_mismatch` refuses another), `currency` is a
  dimension of `stock_value` and the guard refuses a sum over two
  (product owner 2026-11-13); no rate is applied.
- *Permissions: the valuations' and the materials'.* The database path reads
  `/v1/materials` (`materials.material.read`, for the groups) and then
  `/v1/material-valuations` (`inventory.valuation.read`) once for every
  company the caller may act in, after each company's other reads; the
  store requires both in that order (`FactDatasets`), and the analytics
  eval's agent role holds them (`evals/analytics/suite.yaml`).
- *Workbooks, CSV, dashboards, the agent and simulations.* A quantity
  measure is followed by its unit's column (`<name>_unit`), as a money
  measure by its currency's; a dashboard's tile and table cell show each
  quantity with its unit, and the analytics agent's `run_query` gives each
  quantity cell as its value and unit (`withUnits`; review round 1); a
  change request's simulation breaks a quantity metric down by unit as it
  breaks money down by currency. No figure of them is drilled through (the
  reader lists no documents of a dataset of quantities).
- *Marked due.* The relay's batches of `inventory` (a material document, a
  price change) and `materials` (a material's group or description changed)
  mark a tenant due; an invoice difference comes with `payables`' batch.
- *Isolation.* The reader's and parity's isolation tests pass unchanged;
  parity's isolation covers both datasets (their views filter by the
  tenant and the scope's companies, as every dataset with a company).
- *Not built* (the leaf's remainder, tracker): stock as at a past day; by
  storage location, batch or stock type, and transit apart; the plant's
  name and the valuation class as dimensions; receipts, issues and
  consumption by period, stock turnover and range of coverage; drill-through
  to the valuations or material documents.
- *Walkthrough.* Step 125 (`step_goods_movements`, `stock_analytics`) asks
  Toronto's `stock_quantity` and `stock_value` by material and group and
  finds them equal, row for row and both ways, to the plant's valuations
  (`GET /v1/material-valuations`), each quantity in its unit and value in
  CAD; Rita, who reads no material or valuation, is refused.
- *Evidence.* analytics `TestSourceReadsStock`, `TestSourceStockErrors`,
  `TestSourceErrors`, `TestSourcePermissions`, `TestQuantityDatasets`,
  `TestQuantityMetrics`, `TestQuantityAndMoneyNeverCombine`,
  `TestQuantityValues`, `TestTodayHasNoPeriod`, `TestQuantityShown`,
  `TestStockIsNoPeriodsFigure`, `TestDatasetContractShape`; endpoint
  `TestQuantities`; datasets `TestKind`;
  extract `TestStock`, `TestColumnsAreTheContract`; reader
  `TestStockQuantities`, `TestScanQuantities`; store `TestParity` (every
  query of the two metrics, the permissions `stock`, isolation of both
  datasets, figures in "not vacuous").

**Open orders (T91c, the leaf "later: sales metric variants", its item
"open order value and backlog"; `plan-breadth-week3.md` §T91a, Later;
decided by default).** Dataset `open_orders` v1
(`analytics/datasets/v1/open_orders.yaml`), a fact of load `snapshot`
dated `due_date`: one row per item of a confirmed sales order that stands
and is not delivered in full, as `GET /v1/sales-orders?status=confirmed`
lists it, with `order_id`, `item_no`, `company`, `past_due`, `customer`,
`customer_name`, `item_key` and the value not yet delivered as
`amount_minor`, `currency`, `exponent`; one file per month due. The
semantic layer gains `open_order_value` and `order_backlog` (sums, the
second filtered on `past_due`), by company, currency, the fiscal periods
of the day due, `customer`, `customer_name` and `item_key`, the first by
`past_due` too, on both paths, parity-tested; the everyday word `backlog`
means `order_backlog`. The analytics agent lists them with the others
(`list_metrics` reads the model) and writes nothing new. No migration and
no new money rule. Decisions:
- *A dataset of its own.* `sales_lines` is dated by document and holds what
  was ordered; what is open has another grain and another date, which
  would make it `sales_lines` v2, so it is a dataset of its own.
- *Open is not yet delivered.* An item's open quantity is its quantity
  less its `delivered_quantity`: a quantity an outbound delivery holds
  whose goods issue is not posted is still open, and one a delivery
  closed short gave back (S2b6) is open again. A draft or cancelled order
  and an item removed from its order (T78e) are none; a confirmed order
  blocked for credit is open, since it is confirmed and not delivered
  (its block decides its delivery, not what the customer ordered).
- *Valued as billing bills.* The open value is the item's net value less
  the share of its delivered quantity, `money.Remainder` over
  `money.Share`, the rule a billing document bills the delivered part by
  (`internal/sales/billing.go`'s `billable` now calls `money.Share`): an
  item's billed part and its open part add up to its net value to the
  minor unit. No price, discount or tax is read again.
- *Never converted.* Each value is in its order's currency and
  `currency` is a dimension: a sum over two is refused, as for
  `order_intake` (product owner 2026-11-13).
- *Due on the requested day.* An item is due on its order's requested
  delivery date, else on its order date (an order asking for no date is
  due at once). A part the availability check confirmed for a later day
  (a schedule line, S2j3) is not dated apart: the schedule lines are
  derived by sales' own rule, which the extract would have to repeat, so
  the open value by a schedule line's confirmed date is the leaf's
  remainder.
- *Backlog is past due by the company's date.* An item is past due when
  its day is before the company's date in the company's time zone
  (`companies[].time_zone`, `config.Config.CompanyDay`): the database
  path asks `getLegalEntityToday` for the zone at the facts' `as_of`, the
  extract reads the active configuration's zones at its run's `as_of`.
  An item due today is not yet past due. The store's answer is as of its
  extract, which the freshness target bounds as every answer of it
  (`source` and `as_of` say so); across a company's midnight it can lag
  by that much.
- *No data_through.* A due day says nothing of how far the actuals
  reach: neither path advances `data_through` by it
  (`analytics.AdvancesThrough`, which the plans' period shares).
- *Permissions: the orders' read.* The database path lists the confirmed
  orders (`sales.order.read`), the customers' names from
  `/v1/business-partners` (`partner.supplier.read`, as T91a) and the
  company's date (`tenancy.org.read`); the store requires the same, in
  that order. The sales metrics have no row-level rule beyond company
  access and these reads: `sales.customer_sales_data.read` (product owner
  2026-11-18) guards a customer's sales data, not the documents, and no
  sales metric requires it; requiring it is the product owner's
  (security posture).
- *Marked due.* A delivery, its reversal, an order's change and
  cancellation (`sales`), a customer's rename (`partner`) and a time zone's
  change (`config`) mark the tenant due already.
- *Defects found and fixed in the step.* The database path counted an
  item removed from its order in `order_intake`, which the extract
  leaves out (`TestSourceReadsSalesLines`); the extract named a customer
  whose personal data is blocked by its name in `sales_lines`, which
  `/v1/business-partners` masks: both datasets now name customers as the
  partners dataset does (`partnerName`, `extract.TestOpenOrders`).
- *An item's rejected rest* (batch 108S's T78f; checked in batch 106F's
  integration): a rejection lowers the item's quantity to what is
  delivered and its value to that part's (`valueOf`, which now calls
  `money.Share`, the one rule billing and the open value use), so the
  item leaves the open value and the backlog with no rule of its own;
  the change is published as `sales_order_changed`, which marks the
  tenant due (`TestOpenOrdersAfterARejectedRest`).
- *Not built* (the leaf's remainder): by a schedule line's confirmed date
  or by delivery; drill-through to the orders.
- *Walkthrough.* A step of its own before the close,
  `step_sales_backlog`: the orders of step 70 hold no order delivered in
  part, and one made there would be in every later step's sales, credit
  and revenue figures. Sally takes an order, delivers part of it and Anna
  finds its rest as the open value by item key, nothing of it past due
  (every order of the story is taken on the run's day), and the company's
  open value by customer equal to the confirmed orders' undelivered parts
  as the API lists them; Rita, who reads no sales order, is refused. The
  step judges past due by Maple's date at each answer's `as_of`, as the
  answer does, so a midnight between the order and the query moves both
  alike (batch 106F's integration).
- *Evidence.* analytics `TestSourceReadsOpenOrders`,
  `TestOpenOrdersAreDueByTheCompanysDay`, `TestSourceOpenOrderErrors`,
  `TestSourceReadsSalesLines`, `TestSourcePermissions`; money `TestShare`,
  `TestRemainder`; extract `TestOpenOrders`, `TestOpenOrdersRefused`, `TestCompanyDays`,
  `TestColumnsAreTheContract`, `TestDatabaseFailures`; store `TestParity`
  (every query of the two metrics, permissions `open orders`, isolation
  of `open_orders`, figures in "not vacuous"), `TestOpenOrdersBudget`;
  shipping `TestOpenOrdersAfterCloseShort` (batch 106F's integration: a
  delivery issued in part and closed short leaves the rest it held open,
  by the database path's facts) and `TestOpenOrdersOfACreditBlock`
  (batch 105F's credit block: a blocked confirmed order is open; rejected
  through `rejectCreditBlock` it is cancelled and leaves the open orders)
  and `TestOpenOrdersAfterARejectedRest`.

**The stock as at a key date (V549, the product owner's good-to-have
list, 2026-12-02; decided by default).** Two fact datasets, snapshots
rewritten by every run, one file per month of the posting date:
`stock_movement_values`, one row per line of a material document that
moved stock on a valuation (its `amount`, signed as its quantity) and one
per revaluation (line 0), in the company's local currency, and
`stock_movement_quantities`, one row per such line, its quantity in
millionths of the material's base unit (exponent 6); each names the
document (`document_id`, a revaluation's own id) and line, the company, the
plant by code, the material by number with its default description and
group as they are now, dated `posting_date`. The semantic layer gains
`stock_value_as_at` (money) and `stock_quantity_as_at` (quantity), by the
dimensions of `stock_value` and `stock_quantity`, on both paths,
parity-tested, and the query gains `key_date` (`AnalyticsQuery.key_date`,
additive; the agent's `run_query` too, `reads_movements` in
`list_metrics`). One new API read and one migration (below).
- *The stock as at a day is what was posted up to it.* A valuation starts
  empty (quantity and value zero) and changes only by its movements
  (`movement_stock`), its price changes (`price_change_valuation`) and its
  invoice differences (`invoice_difference_valuation`), so its quantity
  as at the end of a day is the sum of its documents' lines posted on or
  before it and its value that sum of their amounts plus its revaluations
  posted on or before it: the stock now less what was posted later, which
  is the stock account's balance on that day (each of these posts its
  journal entry on the same posting date). No new valuation rule: nothing
  is revalued at a past price; a moving price is what its postings left.
- *The key date is the query's, the filter both paths'.* A query names at
  most one day (`Query.KeyDate`, YYYY-MM-DD); every metric read from the
  two datasets counts the rows posted on or before it
  (`KeyDateFilter`, applied with the plan category through one helper,
  `MetricFilters`, in `Execute`'s `selects` and the store's `planWhere`);
  without one it counts all of them, the stock now, which equals
  `stock_value` and `stock_quantity` (walkthrough). A key date of a query
  none of whose metrics reads them is 422 `analytics.invalid_query`:
  unlike a plan category, which such a query may name harmlessly, a key
  date there would read as the day of figures it does not change. The as
  at metrics list no date and no fiscal period: the day is the key date,
  not a breakdown.
- *A day to come is refused.* erp-server refuses a key date after today
  (422 `analytics.invalid_query`): the company's date for a query of one
  company (`getLegalEntityToday`'s time zone), UTC's over several, as
  `apitools.Days.OfCompanies` takes it for every run of no one company.
  A day before the first movement answers no rows, as any metric with no
  facts does (no row of zeros is invented).
- *Revaluations needed a list and a date: GET /v1/material-revaluations.*
  The value as at a day needs the price changes and invoice differences by
  day, which no API listed (above). The inventory context lists them
  (`listMaterialRevaluations`, `inventory.valuation.read`): a price change
  that revalued stock (one of no stock posts no entry and is not one) and
  the part of a supplier invoice's price difference a moving-priced stock
  took, each with its valuation, material, plant, company, posting date,
  amount and journal entry. A price change had its posting date; an
  invoice difference had none, so migration 000578 adds
  `inventory.invoice_difference.posting_date` (expand and backfill from its
  journal entry; a trigger dates a row the previous release writes without
  it; a `NOT VALID` check), and 000579 validates the check; the invoice
  writes the entry's posting date (`insertDifferences`). The trigger
  (`invoice_difference_dated`) stays after the upgrade: it does nothing
  for a row that carries its date, which this release always writes, and
  dropping it is a contract migration of its own once no server of the
  previous release can write, not part of this step. Indexes
  `invoice_difference_by_created_at` and `price_change_by_created_at` serve
  the list's order.
- *A document posted before materials were valued is in no valuation.* Its
  lines carry no amount (the document no currency, S1c), and a material
  is valued only once its stock in the plant is zero (`noStock`), so its
  lines add up to nothing in any valuation; both paths leave such a
  document out.
- *Transit included, transfers as posted.* A line in transit is in the
  receiving plant's valuation (S2h), so in its rows; a transfer between
  plants is two lines, each in its plant; a transfer between stock types
  or storage locations nets to zero in the plant.
- *Never in a foreign currency.* Each row is in its company's local
  currency; `currency` is a dimension and two are refused, as for
  `stock_value`.
- *Permissions: the documents', the revaluations' and the materials'.* The
  database path reads `/v1/materials` once for the stock and its
  movements, then `/v1/material-documents` (`inventory.stock.read`) and,
  for the values, `/v1/material-revaluations` (`inventory.valuation.read`),
  for every company the caller may act in; the store requires the same in
  that order (`FactDatasets`); the analytics eval's agent role holds
  `inventory.stock.read` too. The quantities alone need no valuation read.
- *Marked due.* A material document, a price change (`inventory`), an
  invoice difference (`payables`) and a material's regrouping
  (`materials`) mark the tenant due already.
- *Scale.* The datasets are snapshots, rewritten by each run, as
  `sales_lines`: a month's file whose rows are unchanged keeps its key.
  The store answers a tenant of 100,000 documents within the report
  budget (`TestStockAsAtBudget`: median 0.08 to 0.11 s, p95 0.15 to 0.34 s
  against 3 s over four runs, 2026-12-03; the fixture analyzes the tables
  after its bulk load, as autovacuum would, or the extract is planned for
  empty tables and runs past the statement timeout).
- *Not built* (beyond V549): a valuation at a past price (the stock as at
  a day by storage location, batch or stock type is V550's).
- *Walkthrough.* Step 125's `stock_analytics` asks the plant's
  `stock_quantity_as_at` and `stock_value_as_at` by material as at today
  and finds them equal to its valuations, as at the day before the story's
  first movement and finds none, and as at a day to come and is refused.
  A material valued in a plant and never moved there holds nothing and has
  no row as at any day (the valuations list it at zero): rows of nothing
  are left out of both sides (step 166's Montreal, walkthrough 2026-12-03).
- *Evidence.* inventory `TestMaterialRevaluations`; db
  `TestInvoiceDifferencePostingDate`, `TestInvoiceDifferencePostingDateBackfilled`;
  analytics `TestSourceReadsMovements`, `TestSourceMovementQuantitiesAlone`,
  `TestSourceMovementErrors`, `TestKeyDateQueries`, `TestMetricFilters`,
  `TestCatalogMarksMovements`, `TestAgentAsksTheStockAsAt`,
  `TestSourcePermissions`, `TestQuantityDatasets`; extract `TestMovements`,
  `TestColumnsAreTheContract`; endpoint `TestStockAsAt`; store
  `TestParity` (every query of the two metrics, as at 2026 and 2999,
  permissions `stock as at`, isolation of both datasets, figures in "not
  vacuous"), `TestStockAsAtBudget`.

**Receipts, issues and consumption by period (V552, the product owner's
good-to-have list, 2026-12-02; decided by default).** The two movement
datasets (V549) gain `movement_type`, the document's (empty for a
revaluation), and `movement_kind`, what the movement is by one rule both
paths call (`datasets.MovementKind`), as dimensions; six metrics read
them by a filter on the kind: `goods_receipt_value` and
`goods_receipt_quantity` (sign +1), `goods_issue_value`,
`goods_issue_quantity`, `consumption_value` and `consumption_quantity`
(sign -1, an issue shown positive), by company, currency or unit, fiscal
year, quarter and month, posting date, plant, material with its
description and group, movement type and kind. No new dataset, API,
permission or migration.
- *The kinds (SAP's movement types).* `purchase_receipt` 101, 102, 122,
  123; `other_receipt` 501, 502; `initial_entry` 561, 562;
  `customer_return` 653; `sales_issue` 601, 602, 643; `consumption` 201,
  202; `scrapping` 551, 552; `count_difference` 701, 702; `transfer` 301,
  302, 311, 312, 321, 322, 343, 344, 349, 350, 351 and a stock transport
  order's goods receipt (101 with a line in transit, S2h); a revaluation's
  `price_change` or `invoice_difference`; a type the rule does not know
  `other`. A receipt is from outside the plants: a purchase receipt, an
  other receipt, an initial entry or a customer's return. An issue leaves
  them: a delivery, consumption or scrapping. Consumption is the issue to
  a cost center alone (SAP's consumption of a material, MCBE's usage):
  deliveries are sales, not consumption. Transfers, count differences
  and revaluations are neither receipts nor issues, so stock now equals
  receipts less issues plus those only in sum.
- *A reversal nets in the period it posts in.* A reversal type is of its
  original's kind (102 a purchase receipt, 202 consumption), signed as its
  quantity, so it lowers its kind's figure in its own posting period and
  the original's period is never restated: what a closed month showed
  stays.
- *A return to the supplier (122) is a negative receipt*, as SAP's
  purchase receipts net it; a customer's return (653) is a receipt, not a
  negative issue, as its own kind keeps it apart.
- *Not built* (beyond V552): consumption by cost center or order (the
  account assignment is not in the datasets), a split of receipts by
  supplier; stock turnover and range of coverage are V553's, below.
- *Scale.* The store answers the three by month, material and movement
  type over 100,000 documents within the report budget
  (`TestGoodsMovementsBudget`: median 0.10 to 0.12 s, p95 0.14 to 0.36 s
  against 3 s over four runs, 2026-12-03).
- *Walkthrough.* Step 125's `stock_flows` asks the plant's
  `goods_receipt_value`, `goods_issue_value` and `consumption_value` of the
  month and finds them what the plant's lines of the month's material
  documents, as `listMaterialDocuments` lists them, moved by the same
  kinds.
- *Evidence.* datasets `TestMovementKind`; analytics
  `TestSourceReadsMovements` (types and kinds, a stock transport order's
  receipt a transfer, a 202 reversal netting in April), its `flowAnswers`;
  extract `TestMovements` (type and kind of each line and revaluation, an
  invoice difference, a stock transport order's receipt a transfer);
  store `TestParity` (every query of the six metrics over an issue to a
  cost center and its reversal of each material in the next month, written
  as documents alone; receipts in "not vacuous"),
  `TestGoodsMovementsBudget`.

**The stock by storage location, batch and stock type, transit apart
(V550, the product owner's good-to-have list, 2026-12-02; decided by
default).** Dataset `stock_movement_quantities` gains `storage_location`,
`batch` and `stock_type` within v1, as V552's columns were added, on both
paths, parity-tested; `stock_quantity_as_at` breaks down and filters by
them, and `stock_in_transit_quantity` is the stock in transit apart. No
new API, permission or migration.
- *Where a line holds its quantity is the line's.* Its storage location's
  code, its batch's number and its stock type (S1c3), as
  `GET /v1/material-documents` lists them and `inventory.movement` holds
  them, by one rule on both paths (`datasets.StockPlace`). Every line
  carries all three: a storage location is required on every line since
  S1c; a material is managed in batches from its creation or never
  (`material_fixed`, 000428), so every line of a batch-managed material
  names its batch, a line in transit too since S2f4 (000545); and the
  lines written before S1c3 took `unrestricted` (000513), which they were.
  So `key_date` works with every one of them, and no combination of a
  quantity with them is refused.
- *Stock in transit at no location.* A line in transit (a stock transport
  order's, S2h) is in the receiving plant's valuation and in no storage
  location's stock (`listStock` leaves it out; SAP keeps it at plant
  level, from memory): its row has no storage location and the stock type
  `in_transit`. The locations' stock and the stock in transit add up to
  the plant's valuated stock, neither counting the other.
  `stock_in_transit_quantity` is that type alone, by the receiving plant,
  material and batch, at a key date or now.
- *A value is kept per material and plant, so none is invented below it.*
  The valuation (SAP MBEW) is per material and plant; split valuation
  (BWTAR), which would value batches apart, is not built (ADR-0082, Not
  built). A value metric broken down or filtered by storage location,
  batch or stock type is 422 `analytics.invalid_query` saying so
  (`notHeldBy`), and so is `stock_quantity`, read from the valuations,
  pointing at `stock_quantity_as_at` (without a key date, the stock now).
  The value of the stock in transit is not built: a moving price is the
  valuation's, and a part of it is not kept for the stock in transit.
- *Valuated stock, as the overview counts it.* A document posted before
  materials were valued is in no valuation and in no row (V549); its lines
  add up to nothing at every location, batch and stock type (no stock goes
  below zero at any of them, and a material is valued only when its stock
  in the plant is zero), so the figures by location equal `listStock`'s
  and `listBatchStock`'s.
- *Codes.* A storage location's code is unique within its plant
  (`storage_location_code_once`), a batch's number within its material
  (`batch_number_once`): the dimensions' descriptions say what a breakdown
  without the plant or material adds together.
- *Manifests written before the columns (batch 113 S's integration,
  decided by the rule of T56i1 and T56i2).* The movement datasets are
  snapshots that every run writes again whole, so a manifest holds files
  of the contract's columns from a release's first run on. Until then a
  manifest without the datasets, or one whose files lack a column V552 or
  V550 added, refuses the plan (the reader's view binds the contract's
  columns by name and does not bind over such a file), and the store
  answers from the database: a missing column is never read as empty,
  which would put every line at no storage location (reader
  `TestStockMovementsBeforeTheirColumns`). No extract is run again: the
  next run writes them.
- *Scale.* `TestStockPlacesBudget`: median 0.06 s, p95 0.12 s against 3 s
  at scale 1 (2026-12-05).
- *Walkthrough.* Steps 125 and 166 (`stock_places`): the plant's stock by
  material, storage location and stock type equals `listStock`'s
  unrestricted, quality inspection and blocked stock, by batch
  `listBatchStock`'s, and the stock in transit to the plant its stock
  transport orders' open transit; step 147 (`in_transit_to`) finds the
  washers in transit to Montreal, 200 after the goods issue and 0 after
  the receipt, the order's own.
- *Evidence.* datasets `TestStockPlace`; analytics
  `TestSourceReadsMovements` (its `placeAnswers`: by location, batch and
  type now and as at a day, in transit, the values refused); extract
  `TestMovements` (a line in transit, a batch in quality inspection),
  `TestColumnsAreTheContract`; store `TestParity` (every query of
  `stock_quantity_as_at` and `stock_in_transit_quantity` by each
  dimension and as at three days over a move into inspection, a batch and
  transit in both companies; figures in "not vacuous"),
  `TestStockPlacesBudget`.

**The stock's turnover and range of coverage (V553, the product owner's
good-to-have list, 2026-12-02; decided by default).** Six metrics over
the stock's movements, no new dataset, column, permission or migration;
the query gains `lookback_days` (contract, additive), the metric type
`number`, the derived ops `mean`, `rate` and `days`, and a base metric's
`window` (`AnalyticsDefinition.window`).
- *The definitions, SAP's.* As SAP's Inventory Controlling has them (SAP
  Help, LIS Inventory Controlling, "Inventory Turnovers" and "Range of
  Coverage", read 2026-12-05): the turnover is the total usage over the
  average stock, the average being half the stock at the period's start
  and end; the range of coverage the stock over the average total usage
  per day, the usage divided by the period's days. `stock_turnover` is
  `period_issue_value` over `average_stock_value`, the mean of
  `stock_value_opening` and `stock_value_as_at`; `range_of_coverage` is
  `stock_quantity_as_at` over `period_issue_quantity` per day. A daily
  average of the stock (SAP's other average) is not built.
- *The usage is V552's issues, at cost (decided by default).* SAP counts
  as usage what is taken from the warehouse, planned or not, and names no
  movement types: the issues of V552, deliveries (601, 602, 643),
  consumption by cost centers (201, 202) and scrapping (551, 552), each
  net of its reversals, at the value they left the stock at. Transfers
  between plants, locations and stock types are no usage: the stock is
  still held. So the turnover is a value turnover, by material and plant
  or summed over them within one currency; the coverage is in a unit of
  measure, so one unit at a time (mixed units refused, as a quantity's).
  No new valuation rule: every figure is a sum of the movements' own
  values and quantities.
- *The look-back period (decided by default).* `lookback_days`, 1 to
  3660, 365 when absent (a year's turnover, as it is usually compared),
  ends on `key_date` or, without one, on the company's date today (UTC's
  over several companies), as `key_date`'s own refusal of a day to come
  reads it (`Endpoints.day` sets `Query.Today`). A base metric's `window`
  says how it counts it: `opening`, the movements posted before its first
  day; `period`, those within it; none, up to its last day. A window is
  only on a metric over the movements and is broken down by no date or
  fiscal period (the model refuses it); `lookback_days` on a query of no
  such metric is 422, as `key_date`'s is. A saved query keeps its look-back
  days, not its day: run again, it ends today. A simulation of a change to
  one of them ends its year on UTC's day (`Simulation.Now`).
- *What has no figure (decided by default).* A turnover with nothing
  issued is 0, with more given back than issued below 0 (the figures'
  own); with an average stock of zero or below, none (null): no stock,
  nothing turned over. A range of coverage with nothing issued, or
  more given back than issued, is none, never infinite or zero: a stock
  not used has no rate it lasts at; no stock with issues lasts 0 days, and
  a stock below zero (issued before its receipt was posted) a negative
  number of them, shown as it is rather than hidden. The
  metrics' descriptions say so, and travel in every answer's
  definitions. Both are numbers to 2 digits (`number`, half away from
  zero), shown plainly, never added across rows: a dashboard tile over
  two rows is refused and a pivot has no total, as for a ratio; a forecast
  of one is refused (`analytics.forecast_ratio`).
- *Refused, at which level.* The model: a window not opening or period, on
  a metric not over the movements, broken down or filtered by a date or
  fiscal period, or on a derived metric; a `mean` of unlike figures or of
  another type; a `rate` or `days` of unlike figures or not a `number`;
  `days` at a rate that is no period's; a `number` that is a sum or any
  other op. The query (422 `analytics.invalid_query`): `lookback_days`
  outside 1 to 3660 or on a query of no window metric; a breakdown by
  storage location, batch or stock type (the values are per material and
  plant, V550) or by a date or fiscal period; the coverage across units;
  a window metric with no day to end on (only a query run outside
  erp-server meets it).
- *Scale.* `TestStockTurnoverBudget`: median 0.56 s, p95 1.01 s against
  3 s at scale 1 (2026-12-05), its totals worked out by hand (a turnover
  of 2.02, 361.04 days over 2025).
- *Saved reports.* A report's query (`ReportQuery`) keeps `lookback_days`,
  and `key_date` with it, which it lacked since V549 (a saved query with
  one was refused 400): rerun, the period ends on the key date or on the
  day it is run.
- *Walkthrough.* Steps 125 and 166 (`stock_turnover`): the plant's
  turnover and range of coverage by material, over the year to today,
  equal what the walkthrough works out in whole numbers from the plant's
  valuations and its material documents' issue lines, rounded half away
  from zero to 2 digits.
- *Evidence.* analytics `TestSourceReadsMovements` (its `turnoverAnswers`:
  a turnover of 0.28 and 100 days worked out by hand, a turnover of 0, no
  figure, a year to today, the refusals), `TestWindowFilter`,
  `TestWindowModel`, `TestNumberNotAdded`, `TestForecastRefusals` (a number);
  endpoint `TestStockAsAt` (a year to the company's today),
  `TestSimulationLooksBack`; reports `TestStockDaysKept`; store `TestParity` (every window metric by
  every dimension over the 30 days to 1 April and over one day, both
  paths), `TestStockTurnoverBudget`.
- *Across the batch (batch 113 S's integration, V549, V550 and V553 with
  the supply chain built beside them).* The batch and serial stock a run
  takes over from SAP (S2f5, S2g4) is in the stock by storage location,
  batch and stock type as its initial entry posted it, none as at the day
  before, and a count of a batch and of serial units (S2c5, S2c6) lowers it
  where it counted (integration `TestTakenOverStockInStockViews`); units a
  stock transport order's goods issue names are the receiving plant's
  stock in transit at no location until its goods receipt (S2g3; inventory
  `TestSerialsInTransitInStockViews`); a delivery closed short (S2b6) is
  usage of what it issued, its closing posting nothing (shipping
  `TestTurnoverOfADeliveryClosedShort`).

**Steps.** T55a this ADR and the dataset contract; T55b the snapshot
migration, extractor and Parquet writer for journal lines; T55c the other
datasets and the scheduler (migration 000115); T55d `erp-analytics`, the guard and the
isolation tests; T55h the `erp-analytics` image; T55e the semantic layer on the store, the fallback,
lineage and parity; T55f erasure, compaction, lifecycle, rebuild and the
freshness alert; T55g metric changes through the configuration approval
loop.

## Alternatives
- **CDC from logical decoding into the store.** Rejected for the reasons
  above.
- **ClickHouse or another column server.** Faster at many concurrent
  tenants, but a stateful cluster to run, back up and isolate per tenant;
  DuckDB over files reuses the bucket, its keys and its erasure.
- **DuckDB inside `erp-server`.** One binary fewer, but cgo in the binary
  that holds database credentials and every tenant's session, and the end
  of the static, reproducible build for it.
- **Materialized views in PostgreSQL.** Keeps one engine, but analytics
  load stays on the cell's database, which is what step 7 exists to
  relieve.

## Consequences
- A fourth image, the only one with cgo; its build and scan follow ADR-0032
  on distroless `cc` (glibc; `cc-debian13` since the amendment of
  2026-11-01) instead of `static`.
- Analytics freshness becomes a service level with an alert (T55f), and
  answers say when they come from the fallback.
- A dataset change is a contract change reviewed like an API change.
- `semantic.yaml` and the dataset files must change together; the contract
  test fails otherwise.

## Amendment (2026-11-01, T55h follow-up): the runtime base on Debian 13

**Why.** `.grype.yaml` accepted seven advisories in `libssl3`
3.0.20-1~deb12u2 of `gcr.io/distroless/cc-debian12:nonroot`, the image's
runtime base, until 2026-11-20, on the grounds that nothing in the image
loads it. Distroless had not published a Debian 12 digest carrying the
fix: on 2026-11-01 the coordinator found that `cc-debian12:nonroot` still
resolved to `sha256:9dac0a79…`, the digest pinned. An exception that
lapses must be removed, and without it the release's scan fails and
nothing ships.

**Decision.** The runtime base is `gcr.io/distroless/cc-debian13:nonroot`,
pinned by its index digest `sha256:08476c244888bfb425bae1ae4dd7c17f093e972aab8426883d97f3c6f280f7c1`
(resolved by the coordinator on 2026-11-01, when the pinned grype,
`--platform linux/arm64 --only-fixed --fail-on high`, reported "No
vulnerabilities found" on it). The libssl3 exception is removed and
`.grype.yaml` accepts nothing for this base. On 2026-11-16 the pin moved to
index `sha256:cb87acc574abe719b6e5c547384defa2f7b1f24af9605d3f618cf852495d8be2`,
which carries zlib1g 1:1.3.dfsg+really1.3.1-1+deb13u1; the same grype
reported "No vulnerabilities found" on it (ADR-0032 As built). On
2026-11-23 it moved to index
`sha256:532c7a94f9e96ba9db75eb9388f4227751131c7cb0a411d1a8521af4096135de`,
which carries libc6 2.41-12+deb13u5 (CVE-2026-19499 and CVE-2026-5435
fixed); the same grype found no fixable high in it on linux/amd64 or
linux/arm64, so this base again needs none of `.grype.yaml`'s entries
(the glibc ones stay for PgBouncer; ADR-0032 As built). On 2026-12-05
it moved to index
`sha256:29ee70762214fe8190cea04ef1c0a84a8365879e047ce8f911ae5a5ab2355fa2`,
the tag's newest, which drops libzstd1's CVE-2026-124851 (Low) and adds
no finding; it still carries libssl3t64 3.5.9-1~deb13u1, whose nine High
advisories `.grype.yaml` accepts until 2026-12-12 with the product
owner's agreement (no published build carries 3.5.10; the binary does
not load libssl; ADR-0032 As built). On 2026-12-09 it moved to index
`sha256:147226966a55b5d45e282d5c504872f2b0abcc2ef2a3a7eba44f8e175f872bdd`,
the tag's newest, which carries libssl3t64 3.5.10-1~deb13u1 and libc6
2.41-12+deb13u6; the same grype reported "No vulnerabilities found" on
it, so this base again needs none of `.grype.yaml`'s entries (the
OpenSSL and glibc ones stay for PgBouncer; ADR-0032 As built). They
ended on 2026-12-16 with PgBouncer's re-pin to a build carrying both
fixes, and `.grype.yaml` accepts nothing (ADR-0032 As built).

**The builder stays Debian 12** (`golang:1.26.12-bookworm`). The binary
needs `libc.so.6`, `libm.so.6`, `libgcc_s.so.1` and `libstdc++.so.6`,
and at most `GLIBC_2.34`, `GLIBCXX_3.4.30`, `CXXABI_1.3.13` and
`GCC_3.0` (readelf and objdump of a linux/arm64 build in the bookworm
builder, glibc 2.36 and gcc 12.2, 2026-11-01). These libraries keep
every older symbol version, and the Debian 13 base provides glibc
2.41-12+deb13u4 (to `GLIBC_2.41`) and libstdc++6 14.2.0-19 (to
`GLIBCXX_3.4.33`, `CXXABI_1.3.15`) (its `/var/lib/dpkg/status.d` and
`readelf -V`, same day). That build, run as uid 65532 on the new base
with a read-only root and no network, loaded and stopped at its
configuration check, so the dynamic linking resolves. A Debian 13
builder would buy nothing and could link symbols the base lacks if the
two ever drifted apart, so the rule is the other way round: the builder
may never be newer than the runtime base.

**As built.** `deploy/images/erp-analytics.Dockerfile` pins the new
`BASE_IMAGE`; `scripts/base-image-current.sh` reads the pin from there,
so the weekly check follows the `cc-debian13:nonroot` tag;
`scripts/test-images.sh` expects that base in the scan and the moved-pin
case. The base still carries `libssl3t64` (3.5.7-1~deb13u3 then;
3.5.9-1~deb13u1 from 2026-12-05; 3.5.10-1~deb13u1 since 2026-12-09),
which the binary does not load either; a fixable high in it fails the
scan unless `.grype.yaml` accepts it (the nine of 2026-12-05 were
accepted for this base until its re-pin of 2026-12-09; none is needed
now; see the pin paragraph above). The real build (both platforms, the double build) and the
real scan of the image and its base on both platforms are `make
ci-local`'s images and image-scan gates; this step ran the script tests
with fake tools.

### V219 Spend by material group and catalog item

`spend_lines` v1 gains two nullable columns, `material_group` and
`catalog_item` (additive, within v1), and the spend metrics the two
dimensions; the database path reads the materials only for a query
naming `material_group`, which alone then needs `materials.material.read`
(`NamesMaterialGroups`, as `NamesCenters`). ADR-0071 As built V219 has
the rest.
