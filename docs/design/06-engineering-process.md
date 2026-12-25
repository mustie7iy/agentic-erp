# 6. Engineering process

How work moves from an idea to production. The aim is that design, contract
and data model are agreed **before** code is written, and that every rule in
this design is checked by a machine, not by memory.

## 6.1 Gates

```mermaid
flowchart LR
  A[Requirement] --> B[Design gate<br/>ADR + data model + contract]
  B --> C[Build<br/>generated interfaces, domain, repositories]
  C --> D[Verification gate<br/>tests, coverage, NFR suites]
  D --> E[Release<br/>expand migrations, canary, contract]
```

| Gate | Required to pass | Who signs off |
|---|---|---|
| **Design** | Problem statement and acceptance criteria; ADR for any significant or hard-to-reverse decision; data model change in `03-data-model.md` and a migration; API change in `openapi.yaml` / `asyncapi.yaml`, linted, no breaking changes | Tech lead + one domain (finance/SAP) reviewer + one API consumer for contract changes |
| **Verification** | CI green (§6.5); acceptance criteria demonstrated by tests; NFR budgets met for touched paths | Code reviewer |
| **Release** | Migration is backward compatible with the running version; feature flag or dark launch for risky changes; runbook updated | On-call owner of the context |

A change that touches only the inside of one context (no data model, contract
or ADR impact) skips the design gate and goes straight to review.

Since 2026-10-28 (ADR-0053 c) agents fill the design and verification roles
on the product owner's behalf: `go-reviewer` signs off those two gates and is
the API consumer's review under `REVIEW.md`'s API-consumer classes; the product
owner is not a gate. The release gate and the release approval of §6.9 are
unchanged.

## 6.2 Decision records

- One ADR per significant decision in `docs/design/adr/`, numbered, with
  context, decision, alternatives and consequences.
- Statuses: proposed → accepted → (superseded by ADR-NNNN). Accepted ADRs are
  never edited except to mark them superseded; a change of mind is a new ADR.
  When nothing settles a choice, the agent writes a new ADR, accepted once
  `go-reviewer` has no blocking finding on it, and the digest lists it the same
  way (ADR-0053 d). The one addition to an accepted ADR is an "As built"
  section, where an agent records a choice it took by default because the ADR,
  a design document or existing behaviour settled it (ADR-0053 d); it details
  the decision and never changes it, and the batch's digest lists it for the
  product owner to overrule after the fact.
- Write an ADR when a decision is expensive to reverse, crosses contexts, adds
  a runtime dependency, or relaxes a rule in this design.

## 6.3 Contract-first API workflow

1. Change `api/openapi.yaml` (and `api/asyncapi.yaml` for events) on a branch.
2. CI lints the contracts, runs `api/spec_test.go` (permissions, idempotency,
   `If-Match`, no deletes, problem responses) and diffs against `main` for
   breaking changes.
3. Review by a consumer (UI or integration) and the context owner: since
   2026-10-28 `go-reviewer`, under `REVIEW.md`'s API-consumer classes
   (ADR-0053 c).
4. Merge; server interfaces and clients are regenerated (`make generate`)
   and checked in. Handlers that do not implement the new interface fail to
   compile.
5. Contract tests replay the spec's examples against the running service.

## 6.4 Schema change rules

The database is the foundation, so changes to it are the most controlled.

**Every migration**

- Is a numbered pair `NNNNNN_name.up.sql` / `.down.sql` in `db/migrations/`,
  immutable once merged (fix forward with a new migration). One recorded
  exception: 000665, amended by the product owner's decision of 2026-12-25
  (ADR-0082 As built V329), and no other.
- Keeps the conventions of 03-data-model §3.1, checked by `TestDesignRules`:
  `tenant_id` leads every key, RLS on every table, no cross-context foreign
  keys, no floating-point money, no DELETE grant to the application.
- Comes with a schema test for every new database-enforced rule
  (`db/schema_test.go`): the valid case passes, the invalid case fails with
  the expected error.
- A test of what a migration does to the rows before it (a backfill, a
  contract step) migrates the way there with `migrateBefore`, naming the
  migration by file (`"000211_asset_terms_booked"`), not by number, and
  names its number in its doc comment: integration renumbers a lane's
  migrations, and a number left behind still names some migration
  (batch 54), while a stale name fails `TestMigrationTestsNameTheirMigration`.

**Zero-downtime (expand / migrate / contract)**

Releases are rolling, so the previous and the new application version run
against the same schema at the same time.

| Change | How |
|---|---|
| Add a column | Nullable or with a constant default (no table rewrite); backfill in batches; add `NOT NULL` later via a `NOT VALID` check, then `VALIDATE` |
| Rename a column or table | Never in place. Add the new one, write both, backfill, switch reads, stop writing the old one, drop it in a later release |
| Add an index | `CREATE INDEX CONCURRENTLY` in its own migration file (the runner applies such files outside a transaction) |
| Add an index to a partitioned table | PostgreSQL cannot build one concurrently on the parent. A migration starting `-- migrate:partitioned-index` holds one `CREATE [UNIQUE] INDEX name ON schema.table (...)`; the runner creates it `ON ONLY` the parent, then per partition `CREATE INDEX CONCURRENTLY` and `ATTACH PARTITION`, the parent's lock waits under a `lock_timeout`, and a failed run is picked up where it stopped (000134, T52b). Partitions created later inherit the index. 000055 predates it and built in a transaction |
| Add a foreign key or check | `NOT VALID` first, `VALIDATE CONSTRAINT` in a later migration |
| Change a type | New column + backfill + switch, as for a rename |
| Drop anything | Only after no running version reads it, at least one release later |
| Add a partition | Ahead of need, by the maintenance job; never on the request path |

Long backfills run as operations in batches with progress, not inside a
migration.

**Configuration keys (the tenant's configuration document)**

The document is versioned with the code, and during a rolling upgrade a
newer replica can activate a document with a key the previous version does
not know. So:

- Reading the active document for use (the settings other contexts read,
  the regression capture) tolerates unknown keys (`config.ParseActive`):
  they are ignored, each logged once per process, and the rest of the
  document is used. A document that does not read even so fails the call;
  a reader is never handed a missing document.
- Assessing and storing a change is strict. A submitted proposal is
  validated with `config.Parse`. A change based on a version with a key
  this replica does not know, or a stored proposal with one, is refused
  with 503 `config.unknown_keys` (retry: an upgraded replica takes it),
  because this replica would assess the change without the key, or store
  it without it. Its simulation fails the operation with that problem; the
  user simulates again once the replica is upgraded.
- A key is added before it is required. The release that adds it reads it
  as optional, with a defined meaning when absent (e.g. "no alerts"), and
  only a later release, once every replica knows it, may make validation
  require it. A key required from its first release (T47c's order release
  tiers, T47g's contract expiry notice) works in a mixed cell only because
  older replicas read such documents tolerantly and refuse to change them;
  configuration changes wait until the upgrade completes.
- A key that is a control older replicas would ignore is not activated in
  a mixed cell: an older replica reading the document tolerantly drops the
  control with the key. `companies[].release_dual_limit` (ADR-0038, T72m)
  is one: an older replica's `:release` has no approval check, so a change
  setting or lowering it is activated only after every replica runs the
  version that knows it. The cell refuses such activations itself: every
  replica records its version and the keys its binary knows
  (`config.replica`, every 30 seconds; a replica that crashed stops
  counting 5 minutes after its last record), and an activation, or a
  tenant's first configuration, whose document sets a key some running
  replica lacks is refused with 409 `config.replica_lacks_key`, naming the
  key and the versions, until that replica is upgraded or gone. A key at
  its zero value is not set, since a binary without it reads the document
  the same. The guard holds from the release that brings it: the upgrade
  to that release, whose older replicas record nothing, still activates
  such changes only after it completes; and an older replica started after
  the activation (a rollback, or the old ReplicaSet replacing a pod
  mid-rollout) reads the document tolerantly, as before.

Migrations run as an administrative login that bypasses row-level security
(the superuser in development). `erp_owner` owns the objects but is subject
to it (every tenant table forces it), so a migration that reads or changes
tenant rows begins with `SET LOCAL row_security = off`: under a role that
does not bypass row-level security it then fails, rather than see no rows
and change nothing (000042, 000046).

## 6.5 Continuous integration

Every change passes, before it is merged:

| Step | Tool |
|---|---|
| Format, vet, static analysis | `gofmt`, `go vet`, `staticcheck` (in every Go module, `temporal/` included: `scripts/each-module.sh`) |
| Security | `govulncheck` (in every Go module, as `staticcheck` and `gosec`; a called vulnerability passes only under a dated, unexpired entry of `.govulncheck.yaml`, ADR-0032 As built), secret scanning (`gitleaks`), static analysis (`gosec`, with G104, G115, G304 and G107 excluded by decision: errors ignored on purpose carry a comment, integer conversions are of bounded domain values, paths and URLs come from settings and flags; the generated server excluded; the rest annotated where a finding is a false positive, each with its reason) |
| Contract lint and breaking-change check | `vacuum` (Go), `oasdiff` (Go), and `cmd/enumcompat`: no value leaves an open enumeration (`x-extensible-enum`, which oasdiff does not read) unless `api/breaking-accepted.txt` carries the removal under its reason |
| Schema tests on PostgreSQL 17 | `go test ./db` against a CI service container |
| Unit, functional and non-functional tests with the race detector | `go test -race -shuffle=on -count=3 ./...`: three times in random order, on GitHub in parallel shards (`scripts/ci-shards.sh`), or in `make ci-local`; the walkthrough (`cmd/erp`'s `TestWalkthrough`) once (product owner 2026-11-30: `-skip '^TestWalkthrough$'` there and a run of its own, below) |
| Performance budgets | `scripts/budgets.sh`: every package's `Test…Budget` and `Test…Perf`, found rather than listed, one package at a time; they measure only there (`ERP_MEASURE_BUDGETS`, `nfr.Measure`) and skip in any other `go test`; and `scripts/budget-times.sh`: no budget test takes longer than 240 s in all, its seeding included |
| Coverage gate | `scripts/coverage.sh`, 100% of production statements; on GitHub the tests run in shards and the gate counts their profiles together |
| Fuzz targets | Every target's seed corpus with the tests; `make fuzz` 30 s per target on every pull request and on `main`, 5 minutes weekly |
| Image signing round trip | `make signing-roundtrip` against a registry service: push, sign and attest (SBOM, provenance) with a key pair made for the job, verify, and the refusals (another key, another commit, a tag, no signature, attestations without a signature, uncommitted changes) (ADR-0032). When signing or image inputs change, and weekly |
| Release scripts | `scripts/test-release-scripts.sh`: the version rules and the changelog's grouping on throwaway repositories, with the pinned git-cliff (ADR-0032). When those scripts or their inputs change, and weekly |
| Build and container images | `make build`; `make image-scan`: grype on each SBOM and the pinned base, failing on a fixable high or critical vulnerability; `make images-reproducible` (the four ko images, erp-temporal (ko, from `temporal/`) and erp-analytics built twice, with private caches, and their digests compared; one build at a time, as the three ko binaries that import `api/gen` and erp-analytics each compile it: measured cold, ko peaks at 3843 MiB and erp-analytics's buildx builder at 3784 MiB) when image inputs change, and weekly (ADR-0032) |
| Infrastructure (when the deploy workflow's paths change: `deploy/` but promotions, its scripts, `temporal/`, `scripts/lib/`, any workflow, and the other files its scripts read: `.golangci.yml`, `go.mod`, `go.sum`, `.ko.yaml`, `release/signing-config.json`) | `scripts/deploy-checks.sh`: actionlint on the workflows, `terraform fmt`, `validate` and `test` in every module with tests (mock provider, no credentials), tflint, and the encryption-at-rest policy with conftest: `conftest fmt --check` (scripts/lib/rego-fmt.sh), unit tests, every root and module, and a fixture it must refuse (ADR-0035) |
| Cluster content (the same paths) | `scripts/helm-checks.sh`: the pinned add-ons, the charts and their policies with helm, kubeconform, promtool and conftest (the policies' Rego held to `conftest fmt --check`), then `scripts/admission-checks.sh` (Kyverno's CLI against images signed in a local zot registry); `scripts/test-mirror-images.sh` (the upstream images' copy, a dry run of the real list, and the copies signed and verified as the release does, with their refusals, ADR-0032 amendment of 2026-10-28; it also runs when `sign-images.sh`, `verify-image.sh` or `provenance.sh` change); `scripts/nats-checks.sh` (NATS authorization by SPIFFE identity); `scripts/temporal-checks.sh` (the temporal module's vet, lint, `-race` tests and 100% coverage) |
| Promotion checks' own tests (when they change) | `scripts/test-promotion-checks.sh`, `test-promotion-approvals.sh`, `test-rollback-drill.sh`, `test-restore-drill.sh` |

The checks are split between the author's machine and GitHub (the hybrid
check, since 2026-10-18; since 2026-10-21 every check runs once before a
merge, locally, and GitHub's pull request check is light — PO decision of
2026-10-21; since 2026-10-26 the full suite runs on `main` on demand rather
than on every push — PO decisions of 2026-10-26 and 2026-10-27; since
2026-11-10 the race suite, the coverage gate and fuzzing run on GitHub for
every pull request, as parallel jobs — PO decision of 2026-11-10). The
repository has been public since 2026-11-04, so standard GitHub-hosted
runners cost nothing, and the three gates that took most of a batch's local
time (the race suite three times 58 minutes, coverage 11, fuzzing 10, of
about 2 h 13 min during which the lanes waited) moved there. The static
checks and the performance budgets stay local: a shared runner is too noisy
to time a budget on a pull request. Only standard runners are used, never
larger or self-hosted ones:

- **Lanes and batches (ADR-0053, PO decision of 2026-10-28):** a lane runs a
  fast loop on each step (a slice), the one 07 §7.7 lists, and the full gates
  run once per batch. The whole-suite race run three times in random
  order, the whole-repository coverage gate, fuzzing, the budgets, the images,
  the signing round trip and the infrastructure checks run in `make ci-local`
  below, unchanged, on the batch before every pull request; `make ci-local` has
  the machine to itself, and three lanes run beside each other otherwise.
  Since 2026-11-10 a batch may instead run `make ci-local-light` and leave
  the race runs, the coverage gate and fuzzing to the pull request's GitHub
  jobs (below); no gate is dropped either way. The
  pilot walkthrough (`cmd/erp`'s `TestWalkthrough`, in `make ci-local`) runs on
  every batch and is each slice's acceptance evidence: the slice's step is
  among the steps the summary lists as passed, not skipped, which the
  coordinator reads from a `make walkthrough` run on the batch for the digest
  (the test prints the summary only when it fails). `make walkthrough` exits
  0 only when every step of the story ran and passed or skipped (or the
  steps up to `WALKTHROUGH_UNTIL`, which the summary counts), and its
  summary ends "none failed" only when all of them ran; anything else that stops it, an
  unbound variable included, exits non-zero (2026-11-04 below). The coordinator records the
  cause of every `make ci-local` failure; if more than one batch in three fails
  on something the full lane gates would have caught, the lanes return to them.
- **Locally, before a pull request is merged:** `make ci-local`
  (`scripts/ci-local.sh`) runs every step of the table — every check
  GitHub runs on `main`, on demand or on a push, the deploy workflow's
  included — at the versions the workflows pin, with the race suite
  three times in random order (07 §7.7; the walkthrough once, below), on a committed tree rebased on
  the latest `main`. The path-conditional steps (the image reproducibility
  gate, the signing round trip, the release scripts, the deploy workflow's
  jobs, the promotion self-test) run on the classes `scripts/ci-changes.sh`
  gives GitHub, so a change skips locally exactly what `main`'s push run
  skips, except the image reproducibility gate: no push run holds it
  (`main`'s manual runs build twice every time, as does `weekly.yml`'s
  images job, on Sundays and on a dispatch of `all` or `images`), so
  locally it runs on the same classes; the report lists every step as
  ok, skip or FAIL, with the classes it used, and is named after the tree
  it tested in the repository's git directory. The Go tools come from
  `scripts/ci-tools.sh`; the released binaries (terraform,
  actionlint, helm, kubeconform, kyverno, zot, syft, promtool, git-cliff)
  and the deploy workflow's Go-built ones (tflint, conftest, cosign,
  crane) from `scripts/ci-local-tools.sh`, which reads their versions from
  the workflows and checks each archive against a hash recorded per
  platform. What a laptop does differently from a runner: the images are
  built for linux/amd64 alone (cross-compiled, as pull requests always
  built them; the weekly run builds and signs both platforms), the signing
  round trip's registry is a local `registry:2` container and PostgreSQL
  and Temporal are local rather than service containers, and
  `scripts/free-disk.sh` (a runner's disk) does not apply. The go command
  never switches toolchains, as under setup-go's `GOTOOLCHAIN=local`: the
  gates run with `GOTOOLCHAIN` naming the root's release, and every step
  that enters a module below the root (`scripts/each-module.sh`, ko's
  build of erp-temporal, `scripts/helm-checks.sh`,
  `scripts/temporal-checks.sh`) names that module's own
  (`scripts/lib/module-go.sh`; `scripts/test-each-module.sh` refuses a
  script or workflow that enters `temporal/` otherwise). With the default
  `auto` a laptop switched to `temporal/`'s Go 1.27.5 by itself and passed
  what `main`'s run 50559378625 failed (batch 136, review:batch136). Measured on
  2026-10-21 under load: a change to image inputs adds the double image
  build (445 s), the scan (29 s) and the signing round trip (255 s),
  about 12 minutes; other code changes build once and scan (not yet
  measured); a change to the deploy
  workflow's paths adds about 5 minutes (infrastructure 72 s, Helm and
  admission 100 s, temporal 111 s, mirroring and NATS seconds).
- **Locally, the light form (PO decision of 2026-11-10):**
  `make ci-local-light` (`CI_LOCAL_FORM=light`) runs every step of
  `make ci-local` but three: the race suite three times in random order,
  the whole-repository coverage gate and fuzzing, which GitHub runs on the
  pull request. In their place the suite runs once, whole, without the race
  detector, in short mode as the coverage gate and GitHub's `short` job run
  it (about 8 minutes with the machine to itself; the same tests instrumented, the coverage step, took 9.5 on batch 65), followed by the two things short mode skips that
  the race step held: the walkthrough (`cmd/erp`'s `TestWalkthrough`) and
  the browser suite (`internal/web/e2e`). So the walkthrough, the browser
  suite and the author's platform are still held before a merge. The suite
  is not cut down to the changed packages, because the whole of it fits and
  a selection would be one more thing to get wrong; and it is not run
  without `-short`, which would add `internal/nfr`'s load and soak tests:
  they time the machine and fail beside the lanes (a trial on 2026-11-11
  failed `TestLoad` alone, at load 50), and run weekly. The static checks, the budgets, the images
  and the deploy checks run as in the full form. The report, in the same
  place, names the form on its second line (`Form: light …` or
  `Form: full`). `make ci-local` itself is unchanged and remains the form
  for a batch when GitHub is unavailable.
- **Screens-only changes (product owner's decision of 2026-12-09,
  ADR-0053 As built):** the web screens on the existing API are built in
  December 2026 in one stream of up to eight lanes that merges several
  times a day, and a change to the screens alone takes lighter gates;
  every other change keeps the gates above, unchanged.
  - *The class* is `scripts/ci-changes.sh`'s (`screens=true`), decided
    from the changed paths and nothing else: every path is under
    `internal/web/ui/`, `internal/web/static/css/`, `internal/web/i18n/`
    or `internal/web/e2e/`, or is a Go file directly in `internal/web`,
    or is documentation (`docs/`, Markdown). Not screens, whatever is
    beside them: `internal/web/session/`; `internal/web/static/vendor/`
    (the pinned htmx); `internal/web/static/js/` (the design system's
    own script, ADR-0085); any other directory or non-Go file of
    `internal/web`; the files of `internal/web` that hold its security
    and its wiring — `server.go` (the handler chain, the headers, the
    CSP, the sign-in's routes), `signin.go` and `oidc.go`, `csrf.go`,
    `config.go`, `api.go` (the person's token and address on each call),
    `assets.go` (the static files and the script's pin), `home.go` (the
    API's 401 and step-up), `me.go`, `refusal.go`, `capture_relay.go`,
    `approval_draft.go` (the sealed cookies), their tests, and the tests
    that hold every screen to the rules (`routes_guard_test.go`,
    `stack_test.go`, `web_test.go`, `forward_test.go`,
    `inventory_test.go`, `operations_test.go`,
    `capture_deadline_test.go`) — and any file of `internal/web` named
    `server*`, `signin*`, `oidc*`, `csrf*`, `config*`, `session*`,
    `auth*`, `security*` or `cookie*`, in any letter case (a naming
    convention for a second file of such a kind, which the batch's review
    backs up: a file named otherwise is a screen); the browser suite's
    harness and its pinned axe-core (`internal/web/e2e/e2e_test.go`,
    `e2e/testdata/`); `cmd/erp-web`; a `go.mod`, `go.sum` or `go.work`
    anywhere, a screen's directory included (one in `internal/web/e2e`
    would take the browser suite out of `./internal/web/...` unseen, so
    the gates also name that package); a change that reaches the deploy
    workflow's or the promotion self-test's paths (documentation under
    `deploy/`, say), whose checks the screens' gates do not run; and
    every path outside `internal/web`. The list errs
    towards the full gates, and `scripts/test-ci-changes.sh` holds it
    case by case, each guarded name being a file the package has. The
    comparison lists both names of a renamed file (`--no-renames`), so
    code moved into a screen's path, or into documentation, is still
    seen where it left; before 2026-12-09 a file moved into `docs/` read
    as documentation alone. So that a new screen touches no guarded
    file, the screens' routes are in `internal/web/routes.go`
    (`screenRoutes`, moved out of `server.go`) and the upload forms' CSRF
    checks in `csrf.go` (moved out of `bank.go` and `capture.go`), both
    unchanged; `TestScreenRoutesAreGuarded` walks every route
    `screenRoutes` registers through the real server: each names GET or
    POST, sends a browser that is not signed in to sign in, and refuses a
    signed-in POST without the session's CSRF token.
  - *Why lighter gates lose little:* nothing imports `internal/web/...`
    but `cmd/erp-web`, and `internal/layout` keeps it from importing a
    context, the unit of work or the database, so a screens-only change
    cannot change the result of any other package's tests. The gates
    below run everything it can change. What they leave to the nightly
    run on `main`: the rest of the suite and its three shuffled runs (the
    web tests run with the race detector once), fuzzing, govulncheck, the
    other packages' budgets, the walkthrough and the images. The budget
    tests of `internal/web` are the screens' own since batch 117: its
    reports' pages had gone over ADR-0052 §10's 100 KB of HTML with the
    design system's tables (batch 116) and the navigation's new rows
    (batch 117), and only main's full run measured them.
  - *Locally:* `make ci-local-screens` (`CI_LOCAL_FORM=screens`) refuses,
    exit 2, a change the script does not call screens-only (or
    documentation alone), before any gate runs. Otherwise: gofmt,
    `go vet`, the whole-tree lint (which holds the changed code too),
    staticcheck and gosec in every module, gitleaks, `make generate`
    leaving no diff (templ's code included), the tracker's and the
    layout's tests, `go test -race -shuffle=on -count=1` of
    `internal/web/...` and `cmd/erp-web` (not short, so the browser suite
    of `internal/web/e2e` runs, and fails rather than skips without a
    browser), 100% statement coverage of `internal/web/...` by its own
    tests (`scripts/coverage.sh of ./internal/web/...`: only those
    packages instrumented and counted, generated templ code included, the
    same exclusions and minimum), the budget tests of `internal/web`
    without the race detector (`scripts/budgets.sh of internal/web`),
    `make build` and the scripts' own
    tests. Its report's second line is `Form: screens …`.
  - *On GitHub:* for a pull request with `screens=true` the `screens` and
    `screens-race` jobs run in place of `short`, `shards`, `race`,
    `coverage-shard`, `coverage` and `fuzz`. `screens`: format, vet, the
    whole-tree lint, the generated code, the build, the layout's tests,
    the web coverage and the web budgets. `screens-race`, a matrix of seven
    jobs beside it: the web tests with the race detector (`go test -race
    -shuffle=on -count=1 -timeout 30m`, the browser suite on the runner's
    Chrome), one part per runner (`scripts/screens-race.sh`, review:batch120):
    `internal/web/e2e` in five parts (`e2e-1` to `e2e-5`), `internal/web`
    alone, and every other package of `internal/web/...` with
    `cmd/erp-web` (`rest`). In one go test on one four-CPU runner the
    packages shared its CPUs, and on PR #200 the browser suite, 1040–1517 s
    alone before, was stopped at its 30 minutes with `internal/web`
    (1305 s) and `internal/web/ui` (589 s) beside it. Alone it outgrew the
    30 minutes too (cisplit2, 2026-12-13): stopped at 1804 s on PR #206's
    first attempt, 1739 s on its third. So its test functions, sorted, are
    dealt in turn to parts (`ci-shards.sh tests … all`, the race shards'
    dealing), each a go test with `-run`; no limit was raised and no test
    left out. Three parts until 2026-12-18 (batch 131), five since: a race
    run of the suite took up to 2962 s on a runner, and
    `scripts/ci-shard-weights.txt` plans it at 3954 s once the form
    ledger's 69 forms still to come have round trips, some 790 s a part.
    The parts are computed from `go list` and the suite's test files,
    `rest` being the whole less the other two packages, so a new package
    lands in it and a new browser test in a browser part unnamed; each
    job first runs `screens-race.sh check` (the parts partition the
    packages, the browser parts hold each of the suite's test functions
    once, and the matrix names each part), and a browser part asks the
    compiled suite for its tests (`go test -list`) and fails when one is
    in no part, before it runs its own.
    `scripts/test-screens-race.sh` tests both, and `scripts/ci-local.sh`
    runs it. Locally `make ci-local-screens`
    keeps one go test, on a machine with more cores. `ci-ok` requires
    `changes`, `tracker`, `screens` and `screens-race` then; it
    reads the class from the `changes` job, as it reads `run`, so the
    suite's jobs are rightly skipped only because the script said
    screens-only, and with `screens` unset or false every job of the
    event's own list must have succeeded (`scripts/test-ci-changes.sh`
    runs `ci-ok`'s step on these cases). A push of screens alone to
    `main` runs `changes` and `tracker`; a manual or nightly run is never
    screens-only.
  - *Merging:* `scripts/merge-pr.sh` classes the change itself, with the
    `scripts/ci-changes.sh` of the checkout it runs from (`main`'s, never
    the pull request's copy), on the same commits. A screens report is
    refused for any change that is not screens-only (or documentation
    alone), whatever the report or GitHub's run say; for a screens-only
    change, a screens or a light report counts when every `ci-ok` run of
    the head was a run of that commit in which the `screens` job and every
    part of `screens-race` ran and succeeded, and a full report counts as always. No path merges a
    backend change on a screens report: the report's form is only a
    claim, and the class is computed at the merge.
  - *Review, lanes and defaults:* one `go-reviewer` pass per screens-only
    batch, blocking only on security, tenancy, money and data correctness,
    everything else listed for the January backlog (`REVIEW.md`); up to
    eight lanes in the one screen stream; the coordinator decides screen
    defaults and lists them for the demonstrations in January 2027, where
    the product owner overrules.
- **On GitHub, for a pull request:** the `changes` job (secret scan, the
  scripts' own tests, the classes); the `short` job: format, vet, the
  whole-tree lint, the generated code, the contract lint and the
  breaking-change check against `main`, the build and the suite in short
  mode without the race detector; and, since 2026-11-10, the race suite
  three times in random order (`race`, one job per shard; the walkthrough
  once, below), the coverage
  gate (`coverage-shard`, one job per shard, then `coverage`, which applies
  the gate to the shards' profiles together, with the exclusions and the
  failure report of the whole-suite gate) and fuzzing 30 s per target
  (`fuzz`), all on clean Linux runners in parallel, as far as the
  account's limit of concurrent jobs allows (some twenty jobs a run; the
  rest queue). The shards are
  computed, never listed (`scripts/ci-shards.sh`, the `shards` job): the
  packages come from `go list`, each weighted by the seconds one race run
  of it took on a runner (`scripts/ci-shard-weights.txt`, refreshed from
  main's run 47586507405 and PR #182's run 47633903149 on 2026-12-06; a
  package without a weight counts as 10 s and is tested all the same); a
  package whose three runs exceed 1500 s is split by test function, the
  functions sorted and dealt in turn, and the pieces are dealt, heaviest
  first, to the lightest of as many shards as keep each at 21 to 33
  minutes of tests, a job of 25 to 37 minutes (`ci-shards.sh`'s SPLIT and
  CAP). A test function too long to share a part, or so heavy that the
  part dealt it would take twice the others, has a weight line of its own
  and runs apart from its package's other tests; when its three runs
  exceed 1500 s they are three
  pieces of one shuffled run each, in three shards. That is the
  walkthrough (`cmd/erp`'s `TestWalkthrough`): with 78 steps a run took
  some 13 minutes, and its three runs in one `go test` passed the
  35-minute `-timeout` in PR #121's run 43451866743 (batch 71; the weights
  of 2026-11-11 still gave `cmd/erp` 599 s, and nothing compared a part's
  planned seconds with its log). Run apart, a run of the walkthrough has
  the limit to itself until it grows to about three times its size, the
  roughly 50 steps week 3 adds included; every test still runs three
  times shuffled, but the walkthrough. Since 2026-11-30 (product owner)
  the walkthrough runs once, one piece of one run (`TestWalkthrough#once`,
  the script's `ONCE`): its test builds `erp` and `erp-server` with a
  plain `go build`, so under `go test -race` only the test process that
  starts them is race-built, and its three runs (1497, 1830 and 2041 s in
  PR #157's run 46191667623) were three identical runs of binaries
  without the race detector. `make ci-local`'s full form does the same:
  the suite three times with `-skip '^TestWalkthrough$'`, then the
  walkthrough once. It also runs the browser suite (`internal/web/e2e`)
  apart, in the race plan's parts, one `go test` each
  (`ci-shards.sh run package internal/web/e2e`), as the `race` jobs do:
  one run of it without the race detector took 1783 to 1910 s in the
  light form's reports of 19–20 December 2026, so its three race runs in
  the suite's one `go test` were far past the 60-minute limit.
  `weekly.yml`'s shuffle job runs the race plan's
  shards, one job each, as the `race` jobs do (`ci-shards.sh run race`,
  after its own `shuffle-shards` job's `check` and `matrix`), with the
  `race` jobs' 60-minute limit: in one job the suite outgrew any limit
  (manual run 46734386661, 2026-12-01: stopped by its 120 minutes with
  42 of the 180 packages done and no test failed, `internal/closing`'s
  three runs alone 963 s). `ci-shards.sh check`
  fails when a test of `ONCE` has no weight line of its own or is planned
  other than once, or when any other test is planned once, and
  `scripts/test-ci-shards.sh` proves on a tree of its own that every
  shard's `go test` runs the test of `ONCE` once and every other piece
  three times, holds `make ci-local`'s whole-suite run to the same (the
  browser suite in its parts), and
  holds the weekly shuffle job to the shards (no `go test` of its own). A
  walkthrough against race-built binaries is a tracker leaf of its own,
  waiting for the product owner. `TestWalkthrough` builds every binary
  the script runs (erp, erp-server and the stand-ins,
  `TestWalkthroughBinaries`) in one `go build`, has the script record
  each step's time and `erp` calls (`WALKTHROUGH_TIMES`) and logs the
  slowest and the last it finished, and stops the script with SIGTERM a
  minute before go test's `-timeout`; a script stopped before its end
  prints the last step that began (`stopped in …`), which the timeout's panic
  did not. `erp call` decodes the contract from its JSON form
  (`api/gen/openapi.json`, written by `make generate` with
  `cmd/specjson`; `TestSpecJSON` holds it to `openapi.yaml`'s
  document), 40 ms a process where the YAML took 160: the walkthrough's
  6000 calls had spent two thirds of its time there (walkrace,
  2026-12-07). 34 race shards on 2026-12-18 (batch 131), when part 4/4
  of `internal/web/e2e` was stopped by go test's 45 minutes at 2704 s on
  PR #229 with no test hung: its four parts' three runs had added up to
  8025 to 8885 s on PR #228, PR #229 and main (2962 s a run, not 1800),
  and its weight is that figure scaled by the form ledger's 275 forms
  over the 206 round-tripped (3954 s), as the other 69 get their round
  trips this month; its three runs are now eight parts of some 1111 s,
  1483 at that projection. 30 race shards on 2026-12-13 (cisplit2), when
  `internal/web/e2e`'s weight became a runner's 1800 s a run instead of
  the laptop's 607, some 40% of a runner's: its two parts had taken 2299 and
  2333 s for three runs on PR #207, and race (19) was cancelled at 60
  minutes with part 1/2 behind another piece; its three runs are now four
  parts of some 22 minutes. 25 race shards on 2026-12-06, after the
  weights a month old had drifted until shards took 15 to 48 minutes and
  two of PR #182's were stopped at 60 with no test failed (behind
  `internal/integration`'s parts); about as many job-minutes as the 21
  before, and no package tested less. 21 race shards on 2026-11-30 where the
  three runs made 23. 13 race shards on 2026-11-13, with
  `internal/integration`, `internal/web`, `internal/ledger` and
  `internal/web/ui` in two parts each, `cmd/erp`'s other tests in one
  and the walkthrough's three runs in three, and 4 coverage shards.
  `ci-shards.sh check`, in the `shards` job and in `make ci-local`, fails
  when a package is in no shard or in two, a test function of a package
  in pieces is in no piece or in two, or a test the weights run alone is
  not in the package, and the shard that runs a package's first part asks
  the compiled test binary for its tests (`go test -list`) and fails on
  one no piece runs. The `short` job's suite runs by the same script's
  short plan (`ci-shards.sh run short`, 2026-12-06): a package whose one
  short-mode run took more than half of go test's 20-minute limit
  (`scripts/ci-short-weights.txt`) is split by test function as the race
  plan splits, into parts of at most that half, each a
  `go test -short -count=1 -timeout 20m -run` of its own, one after
  another beside the other packages' one `go test` as before; `check`
  fails on a piece planned over the half, and on a test in no part or in
  two. That is `internal/integration`, 934 s on PR #182 and 1206 and
  1207 s, over the limit with no test failed, on slow runners on PR #184
  (run 47691434030 and its re-run): its five database-failure tests apart
  and its other tests in two parts, seven `go test`s; and `internal/ledger`
  (665 s on PR #185), in two parts after them. The job then runs five test
  binaries at a time, not four, so its PostgreSQL service has
  `max_connections` 400 where the other jobs have 300 (PR #185 ran out at
  300). No time limit was raised. The coverage shards
  hand their profiles (reduced to one line per block) to the gate through
  the run's own cache entries, named by the run, since the workflows pin
  the cache action and no artifact action; the gate names the profiles
  from the plan itself (`ci-shards.sh gate`), one per shard, and fails on
  one that is not there. The deploy workflow does not
  run on pull requests; the promotion workflows do, as before.
- **Merging:** `scripts/merge-pr.sh <n>` merges with a merge commit only
  when `ci-ok` succeeded on the head commit, a passing local report exists
  for the head's tree, the head contains `origin/main` as it is now, and
  `main` is neither red nor in the middle of its full run (below; a
  screens-only pull request merges while the nightly run is going). A
  screens report counts only for a screens-only change (above). A light
  report counts only when every `ci-ok` run of the head was a run of that
  very commit in which the `race` shards, the `coverage-shard`
  jobs, `coverage` and `fuzz` each ran and succeeded: the script reads the
  run's jobs, not `ci-ok` alone, since a skipped job reads as passed to a
  required check; they may be skipped only for a change
  `scripts/ci-changes.sh`, run by the script on the same commits, calls
  documentation alone. With a full report GitHub's jobs are not
  consulted. Since the local gates run on the head's tree rather than on
  GitHub's merge of it into `main`, the ancestry rule makes the merge's
  tree the tested one, checked by `main`'s latest gates; a pull request is
  rebased and the local gates re-run whenever `main` moves before it
  merges. Run `merge-pr.sh` from an up-to-date `main` checkout, as its own
  rules are the copy run. It posts the report on the pull request as the
  record. Branch protection has required `ci-ok` on `main` since
  2026-11-04, when the repository became public (the product owner had
  approved it on 2026-10-28 and GitHub refused it for a private repository
  on the free plan); `merge-pr.sh` adds what a required check cannot
  express: the local report, the jobs behind a light one and the red-`main`
  rule (ADR-0053). `scripts/test-merge-pr.sh` holds its rules against a
  stand-in for `gh`.
- **On GitHub, for a push to `main`:** fuzzing, and the signing round
  trip and the release scripts when their inputs changed, and the deploy
  workflow when its paths changed. A newer push cancels a running `ci`
  run, so merges in quick succession pay for one run; the deploy
  workflow's runs are not cancelled.
- **On GitHub, nightly on `main` (the full suite; product owner's decision
  of 2026-12-09):** the jobs of the manual full run below, started by
  `ci.yml`'s `schedule` at 01:17 UTC. It replaces the decision of
  2026-10-27 against a nightly run, whose reason was its cost on the
  private repository; the repository is public, so standard runners cost
  nothing, and the screens' several merges a day need the suite on `main`
  without a manual start. `scripts/ci-changes.sh` skips it (only `changes`
  and `tracker` run) when the newest full run on `main` besides itself,
  manual or nightly, finished green on `main`'s head; not when some
  earlier run of that commit was green, since a later manual run of it
  that failed or is still going must stay the one the red-`main` rule
  reads, and runs that cannot be read run everything. Like a manual run it is never cancelled by a
  newer one. The coordinator still starts a manual run after a batch of
  backend merges.
- **On GitHub, on demand on `main` after each batch of merges (the full
  suite, the second line; PO decisions of 2026-10-26 and 2026-10-27):** the
  `test` job — the static checks (staticcheck, govulncheck and gosec as
  well), the schema tests, the performance budgets, the images on both
  platforms built twice and their scan — and, since 2026-11-10, the race
  suite three times in random order and the coverage gate in the shards a
  pull request runs them in (before, one race run and the gate were steps
  of the `test` job: 75 and 26 of its 170 minutes in run 43072109681), with
  fuzzing, the signing round trip and the release scripts, on the tree
  `main` really holds. It runs only when started by hand
  (`workflow_dispatch`): the coordinator starts it on `main` after each
  batch of merges, and on any other branch a change to the jobs is tried
  before it reaches `main`. A manual run runs everything, whatever changed
  (`scripts/ci-changes.sh`). It no longer runs on every push: run
  40334507190 (2026-10-26, on the private repository's 2-CPU, 7.9 GB
  runner) was cancelled at its 120-minute limit with no test failed and the
  race step unfinished, and the whole job takes about three hours, so its
  limit is 240 minutes. Nor does it run nightly (PO decision of
  2026-10-27, after the Actions budget ran out): the run is about 190
  billable job-minutes, so a nightly run alone would cost about $35-45 a
  month. A manual and a push run on `main` do not cancel each other, and
  since 2026-11-11 a manual run is never cancelled by a newer one
  (`cancel-in-progress` is false for `workflow_dispatch` alone): a second
  one waits until the first has finished, and a third replaces the one
  waiting, not the one running. Pull requests and pushes cancel as before.
  After
  every merge the coordinator reads `main`'s latest push run, and after
  each batch its latest manual full run (coordinator/status.py), not only
  the pull request's light check: from 2026-10-21 to 2026-10-25 the runner
  stopped every run on `main`, unseen.
- **A red `main`** (PO decisions, 2026-10-21, 2026-10-26 and 2026-10-27):
  `main` is red while its latest push run, or its latest manual full run,
  is red. Since 2026-11-11 `scripts/merge-pr.sh` holds the rule itself, and
  one more: it also refuses while the latest full run on `main` is queued
  or in progress, since a batch merged on top of a batch whose run is still
  going hides which of the two broke `main` (10–11 Nov). It reads the
  latest push run that finished without being cancelled (a newer push
  cancels an older run, which proves nothing) and the latest full run,
  manual or, since 2026-12-09, nightly (the later of the two kinds, by the
  runs' ids). While that latest run is the nightly one, queued or in
  progress, a pull request `scripts/ci-changes.sh` calls screens-only
  merges all the same, judged by the full run before it: the screens merge
  several times a day and would otherwise stall each night for the run's
  length, and a screens-only change cannot be what turns the suite red
  outside `internal/web`. A red run before it still refuses, as does a
  manual run under way, and a line of GitHub's answer that is not a run
  in a status GitHub has refuses rather than read as absent or going; every other pull request waits for the nightly run
  as for a manual one. A
  full run counts as green when it succeeded, or when its `ci-ok` never
  ran (absent, or without a conclusion) and every job `ci-ok` requires of a
  manual run is there and succeeded (`changes`, `tracker`, `shards`, every
  `race` and `coverage-shard` job, `coverage`, `fuzz` and `test`: the list
  is read from `ci.yml`'s `ci-ok`, not copied), with any other job
  succeeded or skipped (on 2026-11-11 a GitHub Actions outage
  left `ci-ok` unqueued and the run read as failed with every job green);
  a `ci-ok` that ran and did not succeed, a required job missing or
  skipped, or any job failed, cancelled or unfinished, is red, a cancelled
  run included: start it again. `merge-pr.sh <n> --fix-forward` merges
  regardless, for the one pull request that repairs `main`. The merge that turned it red is reverted at once, or fixed
  forward within the hour when the fix is clear and small; nothing else
  merges meanwhile, and a release is cut only from a green `main`. A
  manual full run covers every merge of the batch before it, so the merge
  to blame is found among them. The local gates are the first line; the
  full suite on `main` is the second, which catches what a laptop cannot
  (a clean runner's timing, disk and platform), so a failure there is also
  a gap to close in `ci-local.sh`.
- **A gap in the gates** (PO decision, 2026-10-26): when something broke
  that a gate should have stopped, the note below records which layer should
  have caught it and what changed, so the same gap is not left open twice.
  - 2026-10-21: main's full suite failed on every push from 2026-10-21 (the
    runner stopped it; tracker, Quality engineering) and nobody saw it until
    2026-10-25, as the merge queue waited only for the pull request's short
    check. Layer: the merge queue, which should have read main's full run
    after each merge. Changed: `coordinator/status.py` prints main's runs,
    and the red-main rule above has been followed again since batch14.
  - 2026-10-27: main's manual full runs 40460447291 and 40547406558 were
    stopped by the runner 6 minutes into the image reproducibility gate,
    after every test had passed. ko ran as many builds as CPUs (two on the
    2-CPU, 7938 MiB runner), so erp-server compiled `api/gen` cold for
    both platforms at once: ko alone measured 6484 MiB at its peak that
    way, 3843 MiB one at a time. Layer: the machine checks, which did not
    hold the build's concurrency; `ci-local.sh` builds one platform on a
    machine with more memory, and the runner's memory was logged only in
    the race step. Changed: `scripts/images.sh` runs ko with `--jobs=1`,
    which `scripts/test-images.sh` holds, and the image step logs memory
    every 30 s too.
  - 2026-10-28 (apinames): new required response fields (`supplier_name`,
    `account_number`, `account_name`) passed oasdiff, which treats a new
    required response field as non-breaking, rightly for consumers; but the
    strict generated client rejects a stub response that lacks one, so
    `internal/web`'s stubs failed. Layer: the contract check lets it through
    by design, so `internal/web`'s tests are the layer that catches it, and
    a lane that adds required response fields runs them. Changed: no gate;
    the stubs answer the new fields.
  - 2026-10-28 (T72c): `make walkthrough` does not check the step headings
    that cmd/erp's TestWalkthrough asserts. Layer: the lane fast loop.
    Changed: a step that renumbers walkthrough steps runs
    `go test ./cmd/erp -run TestWalkthrough`.
  - 2026-10-29 (T72i follow-ups): the release tooling had no test that the
    registry the release pushes to is the one promotion accepts, nor that
    every image `release/release.json` names is built. Layer: the machine
    checks (the release scripts' own tests). Changed:
    `scripts/test-images.sh`'s consistency check holds the release's push
    target and built images, `modules/ecr`'s repositories and
    `release.json`'s names to each other; the registries admission accepts
    are per-environment values (`deploy/helm/erp-cluster`), which it does
    not hold.
  - 2026-10-29 (T72i follow-ups, batch21): adding erp-temporal to
    `modules/ecr` left `envs/tooling`'s `terraform test` expecting seven
    repositories, as the lane did not run `scripts/deploy-checks.sh` (the
    `terraform test` of the roots that use the module). Layer: the lane
    fast loop. Changed: a lane that changes infrastructure runs
    `scripts/deploy-checks.sh`, or `terraform test` on every root and
    module that uses a changed module; the test now names the
    repositories rather than counting them.
  - 2026-10-29 (T72f, batch21): T72f's new required field
    `GrIrBalance.migrated_quantity` and its new problems
    (`ledger.gr_ir_position_exists`, `procurement.no_gr_ir_account`) passed
    the lane, but `internal/web`'s stubs lacked the field and seven
    operations' `x-problem-codes` lacked the problems, so `internal/web` and
    `api`'s TestProblemCodes failed on the batch. Layer: the lane fast loop.
    `api` imports no context, so it is never a direct importer:
    TestProblemCodes loads the server's call graph at run time. And the
    apinames rule above, that a lane adding required response fields runs
    `internal/web`'s tests, was not followed. Changed: the fast loop
    (07 §7.7) now names both: a step that adds, removes or moves a
    `problem.*` code or changes a handler runs
    `go test ./api -run TestProblemCodes`, and a step that regenerates
    `api/gen` runs `internal/web`'s tests; a lane that changes
    infrastructure runs `scripts/deploy-checks.sh` (the entry above). The
    stubs answer the field and the codes were rewritten with
    `go test ./api -run TestProblemCodes -update`.
  - 2026-10-29 (T72i follow-ups, batch21): `make ci-local`'s images gate
    stopped with "images: ko listed no erp-temporal image". ko lists each
    image of a multi-platform index as `repo/name@sha256:…`, but one image
    (one platform) as `repo/name:tag@sha256:…` when it does not push it
    (its no-op publisher, which the reproducibility gate and the scan use)
    or pushes it under one tag other than latest; `images.sh`'s check of
    the second ko run accepted only the first form. Layer: the lane fast loop and the
    machine checks. The lane tested erp-temporal's build only with
    `PUSH=true` against a local registry, and `scripts/test-images.sh`'s
    fake ko listed every build as an index by digest, so the local
    one-platform listing was never exercised. Changed: the check accepts
    both forms; the fake ko lists as ko v0.19.1 does (one platform, one
    image, under its tag unless pushed under latest or several tags), and
    the test requires the five ko images, erp-temporal among them, listed
    from a local one-platform build with their SBOMs, and a ko run that
    lists no erp-temporal image refused. What the gap hid: erp-temporal's
    SBOM had never been scanned, so its golang.org/x/net v0.58.0 (one
    Critical, four High) and go-jose v4.1.4 (High) went unreported; its
    module took the main module's fixes in batch 21 (0e0ae539).
  - 2026-10-29 (batch21 review): no gate checked erp-temporal's module
    for vulnerabilities. `govulncheck`, `staticcheck` and `gosec` ran
    `./...` from the root in `ci-local.sh`, `ci.yml`'s test job and
    `weekly.yml`, and a pattern from the root stops at `temporal/`'s own
    `go.mod`; `scripts/temporal-checks.sh` ran vet, the lint, the tests and
    coverage there but no vulnerability or security scan; and the image
    scan reads ko's SBOM, which lists no standard library, on the
    assumption that govulncheck covered it. So erp-temporal's
    standard-library and call-reachable vulnerabilities went unchecked
    locally, in CI and weekly. Layer: the machine checks; the batch's
    reviewer found it. Changed: the three run in every module through
    `scripts/each-module.sh`, and `scripts/test-each-module.sh` (with the
    skip rules' tests, in `ci-local.sh` and `ci.yml`'s `changes` job)
    tests the script and holds that `ci-local.sh`, `ci.yml` and
    `weekly.yml` run them only through it. Left as they are: `gofmt -l .`
    walks the whole tree, `temporal/` included; `go vet`, `make lint-all`,
    the race suite and `scripts/coverage.sh` stop at the root module, and
    `scripts/temporal-checks.sh` gives `temporal/` all four whenever
    `temporal/`, that script or `.golangci.yml` change (the deploy class,
    entry below); its golangci-lint pin in `deploy.yml` is held equal to
    `scripts/ci-tools.sh`'s by `scripts/ci-local-tools.sh`. The first run
    found no vulnerability in either module that the code calls
    (govulncheck v1.9.0).
  - 2026-10-29 (batch21 review): the deploy class started the deploy
    checks only on their scripts, `deploy/`, `temporal/`, `scripts/lib/`
    and the workflows, not on the other files they read (`.golangci.yml`,
    `go.mod`, `go.sum`, `.ko.yaml`, `release/signing-config.json`).
    Layer: the machine checks (`scripts/ci-changes.sh` and `deploy.yml`'s
    path filter, whose test
    held only the scripts). Changed: both include them, and
    `scripts/test-ci-changes.sh` holds that each starts the class.
  - 2026-10-29 (runreport, batch24): `MigrationExtractCounts` named its
    properties by SAP's table names (`T001`, `AGR_DEFINE`), which `api`'s
    `TestRepresentations` refuses (JSON field names are snake_case, 04);
    the lane's fast loop ran only `TestProblemCodes` from `./api`, so a
    contract-style rule was missed until the batch's integration. Layer:
    the lane fast loop. Changed: a step that changes `api/openapi.yaml`,
    `api/asyncapi.yaml`, a problem code or a handler runs all of
    `go test ./api` (07 §7.7 and the lanes' standing rules), not only
    `TestProblemCodes`; the API names the tables in lower case and the
    stored report keeps SAP's names (ADR-0013, As built).
  - 2026-11-02 (batch 37): main's full run 41371307606 failed in
    `TestInvoiceChangeInTheBrowser`: after the change form's 303 the French
    tab got the page in English. CI's Linux Chrome sets Accept-Language again
    on a redirect (reduced Accept-Language), replacing the header the harness
    set through DevTools; macOS Chrome, which the lane loop and `make
    ci-local` use, does not. Layer: the browser suite's harness, which
    differed from CI's browser by a feature default. Changed: a tab sets its
    language as the browser's own (`speak`), and `browse` turns those
    features on, so a laptop's run behaves as the runner's.
  - 2026-11-02 (uptimeout, batch 41): every deadline a handler set was
    refused in deployed servers, the model calls' of ADR-0036 included, so
    a model call's answer was cut at the listener's 60-second write
    timeout. The logging middleware's response writer (`statusWriter`) had
    no `Unwrap`, so `http.ResponseController` could not reach the server's
    own writer behind it. Layer: the tests. The router's and the gateway's
    tests called the handlers directly with a fake writer, and no test
    went through the real middleware and a listener. Changed: the writer
    unwraps, `TestHandlersReachTheServersWriter` sets deadlines through the
    middleware, and the upload path's tests run each hop behind a real
    listener with shrunk timeouts (`TestUploadOutlastsTheListener` in
    payables and router, `TestCaptureOutlastsTheListener`; ADR-0020 As
    built).
  - 2026-11-04 (review:T61j, walkexit): a lane's `make walkthrough` stopped
    on an unbound variable (`CA_PACK`) and exited 0. macOS's `/bin/bash`
    (3.2, which `#!/usr/bin/env bash` finds on the lanes' machine) runs an
    EXIT trap with status 0 after an expansion error under `set -u` (an
    unbound variable, `${x:?}`, an empty `"${a[@]}"`), so every script with
    a cleanup trap exited 0 when one stopped it; bash 5 on GitHub's runners
    keeps the status. Layer: the machine checks, which ran the scripts only
    under bash 5 or by their exit status alone; `TestWalkthrough` would
    have failed on its missing "none failed", but the lanes' evidence is
    `make walkthrough`'s status. Changed: the scripts clean up through
    `scripts/lib/on-exit.sh`, which turns a status-0 exit before the script
    says it `finished` into 1, and `scripts/test-on-exit.sh` (in ci.yml's
    skip-rules step and `make ci-local`) holds the helper and that no script
    under `scripts/` sets an EXIT trap itself. The walkthrough also stops on
    a check failed in a command substitution whose status the caller drops,
    and on a step that did not pass or skip exactly once; its summary says
    "none failed" only when every step of the story ran, and a
    `WALKTHROUGH_UNTIL` run says how many did (`TestWalkthroughExitStatus`).
  - 2026-11-04 (review:T61j, walkexit2): the walkthrough review found that
    a failed command or an unbound variable inside a command substitution
    still stopped nothing unless the substitution was a plain assignment's
    value: bash clears `set -e` in a substitution (bash 3.2 has no
    `inherit_errexit`; bash 5 does the same without it), and the caller
    drops its status in `local x=$(f)`, an argument and printed text, while
    even `x=$(f)` misses a command that failed before `f`'s last. Layer: the
    review, since the earlier fix's tests injected failures only into the
    script's own shell. Changed: the walkthrough's `stop_unseen` sets an ERR
    trap with `set -E`, which stops the run on a failed command in any
    subshell, and `on_substitution_exit` (`scripts/lib/on-exit.sh`: a DEBUG
    trap with `set -T` gives each command substitution an EXIT trap), which
    fails on a substitution's status other than 0 (an unbound variable);
    both leave `fail`'s mark, which the step runner checks after each step.
    Only substitutions get the EXIT trap: bash 3.2 gives a `( … )` subshell
    or a pipeline's function that has one status 0 after an expansion
    error, where `set -e` stops it without one. A substitution whose
    failure is expected tolerates it inside the parentheses, `$(f || true)`,
    in a condition too, since bash 3.2 runs the ERR trap inside
    `$(f) || true` and `if [ "$(f)" … ]`; the opposite form fails closed.
    `on_exit`'s reason after a stop with status 0 names a signal among its
    causes, which bash 3.2 also gives the EXIT trap status 0; the lib traps
    no signal, which would wait for the foreground command
    (`TestWalkthroughExitStatus`, `scripts/test-on-exit.sh`).
  - 2026-11-11 (ci:batch64, main's run 43007697247): `TestConsolidatedStatementBudget`
    spent about 290 s on the runner (329 s on the lanes' machine) seeding
    its data inside an 8-minute context, passed for several batches, and
    failed only when the context ran out; pull request 113 fixed the
    seeding. Layer: the machine checks: `scripts/budgets.sh` looked at what
    a budget test measures, never at how long the test took. Changed:
    `budgets.sh` reads the run as `go test -json` and
    `scripts/budget-times.sh` lists every budget test's whole time, slowest
    first, and fails above 240 s (`BUDGET_TEST_LIMIT`): half of that
    8-minute context, the tightest any budget test gives its run, and half
    as much again as the slowest test today (`TestLiquidityForecastBudget`,
    157 s on a runner at scale 2). It fails rather than warns; a test above
    three quarters of the limit is named without failing
    (`scripts/test-budget-times.sh`).
  - 2026-11-11 (ci:batch65): batch 65 removed the documented `/v1` value
    `method_not_allowed` from `PaymentExclusion.reason_code`'s open
    enumeration and the breaking-change check passed: oasdiff does not read
    `x-extensible-enum`. Layer: the machine checks. Changed:
    `cmd/enumcompat` (`api.EnumRemovals`), run beside oasdiff in the
    `short` job and in `ci-local.sh` on every contract file, lists each
    value the base lists and the head no longer does, by its location (a
    parameter by its name, so that one added before it does not move it),
    and fails unless `api/breaking-accepted.txt` carries the printed line
    under a `# T<n> …: <reason>` comment (`TestBreakingAccepted`). A value
    whose whole schema is gone is left to oasdiff, which reports the
    removed parameter, property or operation. Run on batch 65's change it
    reports the removal; on `main` as it is, whose base already lacks the
    value, it passes, so nothing was added to the accepted list.
  - 2026-11-11 (main's runs 43052832194 and 43072109681): starting a new
    full run on `main` cancelled the one two hours in, and a GitHub Actions
    outage later left a run's `ci-ok` unqueued, so the run read as failed
    with every job green. Layer: the workflow's concurrency rule and the
    reading of a run by its conclusion alone. Changed: a manual run is no
    longer cancelled by a newer one, and `merge-pr.sh` reads a full run's
    jobs when GitHub does not call it a success (the red-`main` rule
    above).
  - 2026-11-16 (ci:batch75): batch 75's pull request stopped in the
    walkthrough on GitHub after `make walkthrough` passed locally: macOS's
    `/bin/bash` 3.2 runs a lone simple command in `$(…)` without the ERR
    trap (and without the substitution's EXIT trap), so `stop_unseen` missed
    `$(grep -c …)` ending with status 1 for a count of 0, which bash 5 on
    the runners stops on. Layer: the machine checks, which ran the
    walkthrough under a different bash on each side. Changed:
    `scripts/walkthrough.sh` refuses a bash older than 5 (what the runners have), naming
    `brew install bash` (`TestWalkthroughRefusesOldBash`, run where
    `/bin/bash` is that old), and `TestWalkthroughToleratedStatus` refuses a
    substitution in the walkthrough's scripts holding `grep -c`, or a lone
    `grep`, `diff` or `cmp`, without `|| true` inside it; the fifteen it
    found say so, and the approvers' permissions fail by name when none is
    found.
  - 2026-12-07 (ci:batch113, walkrace): go test's 45-minute `-timeout`
    stopped the walkthrough's race run twice on batch 113 F's pull request
    (#186, run 47791945145), which main's code passed in 1808 to 2355 s,
    and the log named no step. Measured locally, step by step: each of
    its 6000 `erp call` processes decoded the 4.6 MB YAML contract
    (160 ms a process, two thirds of the 1579 s script), and batch 113 F added
    200 s (+13%), 191 of them two more e-invoices sent and accepted on
    the sender's own schedule; no step hung. Layer: the machine checks,
    whose weights record a run's seconds but nothing of where they go.
    Changed: `erp` decodes the contract's JSON form (script 1579 s to
    943 s, `go test -race` of the walkthrough 976 s on a laptop),
    `TestWalkthrough` builds its binaries in one `go build`, logs its
    slowest steps and the last it finished, and stops the script before
    the timeout, which then names the step it was in; no time
    limit raised and no step changed.
- Secret scanning and the tracker check run on every event. Everything
  else is skipped when `scripts/ci-changes.sh` finds that only
  documentation changed (`docs/`, Markdown) since the base: a pull
  request's base, or for a push to `main` the last commit whose run there
  passed, as a cancelled run proves nothing. Whatever it cannot establish
  runs.
- `scripts/merge-pr.sh` requires one check, `ci-ok`: it fails unless the
  `changes` job (the secret scan and the skip decision) and the `tracker`
  job succeeded, no job failed or was cancelled, and every job the event
  must run succeeded rather than was skipped: besides those two, on a pull request `shards`,
  `race`, `coverage-shard`, `coverage`, `fuzz` and `short`; on a manual run
  the same with `test` in place of `short`; on a push to `main`, `fuzz`
  (`test` runs on demand, and the run passes without it); for
  documentation alone, none. A matrix of shards reports one result, a
  success only when every shard succeeded, so one failed or cancelled
  shard, or a shard plan that came out empty, turns `ci-ok` red. Other
  jobs skipped on purpose pass; requiring them directly would let a failed
  `changes` skip them into a pass.
- A newer push cancels the running check of the same pull request or of
  `main`; the older commit then shows `ci-ok` failed, which is expected. A
  manual run is not cancelled by a newer one (above).
- In `ci-local.sh`, the image reproducibility gate and the signing round
  trip run when their inputs change: the paths of the `images` class in
  `scripts/ci-changes.sh`, which is the rule (`go.mod`, `go.sum`,
  `.ko.yaml`, `.dockerignore`, `deploy/images/`, `Makefile`, `cmd/`,
  `temporal/go.mod`, `temporal/go.sum`, `temporal/cmd/`, `release/`, `scripts/image*`, `scripts/test-images*`,
  `scripts/lib/sbom-root*`, `scripts/sign*`, `scripts/verify-image*`,
  `scripts/provenance*`, `scripts/free-disk*`, `ci.yml`, `weekly.yml`);
  otherwise the images are built once and scanned. On a push to `main` the signing
  round trip runs on the same rule; a manual run runs everything
  (`scripts/ci-changes.sh`), so it runs both every time. `ci-local.sh` builds and signs linux/amd64
  only, as pull requests did on the runner; `main`'s
  test job builds both platforms and its signing job linux/amd64, to fit
  the runner's disk (`scripts/free-disk.sh` clears unused toolchains
  first); both platforms are built twice and signed weekly. The release
  scripts' tests run when those scripts, `cliff.toml`, the `Makefile` or a
  workflow that uses them change, on every manual run and weekly.
- The tools run at pinned versions (`scripts/ci-tools.sh`), built once in
  the job that uses them and cached until that file or the Go version
  changes. They are saved to the cache right after they are built
  (`actions/cache/restore` and `actions/cache/save`), not in the action's
  post step, which runs only when the whole job succeeds: from 2026-10-21
  to 2026-10-26 no run of `main` finished, so each one rebuilt them, about
  14 minutes. The `changes` job builds nothing: it gates every other job and
  stays within a few minutes, with gitleaks as its released binary checked
  by hash.
- Every tool the workflows download with curl (`ci.yml`, `weekly.yml`,
  `release.yml`: gitleaks, git-cliff, the Temporal CLI) is fetched with
  `--retry 3 --retry-all-errors`, its hash checked as before: main's run
  46664725912 failed `release-scripts` once on an HTTP error from
  git-cliff's download that its rerun did not see.
- The Temporal CLI whose development server the workflow tests start is
  checked by hash too (PO 2026-12-02): `scripts/install-temporal-cli.sh`
  fetches the release archive of the version it pins from the publisher's
  GitHub release and installs it only when its SHA-256 is the one recorded
  there (from the release's `checksums.txt`) for the platform, linux/amd64
  on the runner and darwin/arm64 locally; any other archive or platform
  fails. No workflow, script or `Makefile` pipes a download into a shell:
  `internal/layout`'s `TestNoPipedInstallers` refuses one.

Weekly (Sundays) and on demand before a release: the load and soak suites
(05 §5.8), the whole suite three times in random order (in the race
jobs' shards, the walkthrough once), longer fuzzing, the
reproducibility gate, the signing round trip, the image scan of `main` again,
`govulncheck` in every Go module (`scripts/each-module.sh`) and a check that the pinned base image is still its tag's digest (ADR-0032),
dependency updates. Latency budgets on the shared runner are scaled by `ERP_BUDGET_SCALE`
(docs/testing.md); the budgets at scale 1 are checked in a cell-sized
environment.

## 6.6 Testing strategy

| Level | Scope | Runs against |
|---|---|---|
| Domain unit tests | Pure Go rules: matching, tolerances, tax, payment proposals | Nothing external |
| Schema tests | Database-enforced invariants and design rules | Real PostgreSQL |
| Repository tests | Mapping between domain and tables; error translation to API codes | Real PostgreSQL |
| Application tests | Use cases with transactions, authorization, idempotency, outbox | Real PostgreSQL, fake clock |
| Contract tests | Handlers against `openapi.yaml` examples and schemas | Running service |
| End-to-end | Procure-to-pay through the public API, as UI and agents use it | Full stack in containers |
| Non-functional | Performance budgets, load, soak, resilience, security (authz matrix, tenant isolation) | Full stack |
| Agent evaluations | Suites per agent (ADR-0039): cases on throwaway tenants with deterministic checks, replayed with the scripted model in CI and run live on demand (`make eval AGENT=…`), never per change | `internal/eval`, `llmtest` / the cell's gateway |

Tests never use mocks for PostgreSQL. A rule enforced by the database is
tested against the database.

## 6.7 Code layout for contexts

Each bounded context is one flat Go package, `internal/<context>`, holding the
layers of 02-architecture §2.1 as files rather than sub-packages: its types and
invariants, its use cases (each in the unit of work: transaction, authorization,
idempotency, outbox, audit), the SQL against its own schema, and `api.go`, the
handlers of its part of the generated OpenAPI interface. What other contexts may
call is the package's exported Go API, usually a small interface the caller declares
and the context satisfies (for example `payables` declares the `Payments` it
needs and `payments.Reservations` satisfies it), wired together in one place:
`internal/app`.

```
internal/<context>/      one context: types, use cases, SQL, api.go handlers
internal/delivery/<agent>/  each delivery agent stands alone
internal/money/          shared kernel every context may import
internal/tax/            shared kernel: the pure tax calculator (ADR-0049)
internal/platform/<pkg>/ technical services the contexts use (database, uow,
                         outbox, audit, authn, problem, ...) and test support
internal/platform/httpapi/  the request pipeline around the generated server
                         (authentication, quotas, unit of work, problems);
                         names no context
internal/app/            the composition root: builds the API from every
                         context's handlers and wires their ports together;
                         cmd/erp-server's workers use the same wiring
internal/app/apitest/    test support: the real API on the test database
```

Import rules, checked by `internal/layout`'s test, which parses the imports of
every production file under `internal/` and `cmd/`:

- A platform package imports no context. The one exception is named in the
  test: `platform/fixture`, test support that builds a configured tenant.
- Any package may import the platform and the shared kernel (`money`, `tax`,
  which imports only `money`: a shared package imports only shared ones); the
  composition root `app` and a command under `cmd/` may import any context,
  since they wire them together.
- A context imports another context only where the test's allowlist says so.
  The list is exact: a new dependency fails the test until it is added there,
  in the same change as the interface it uses (and an ADR if it reverses a
  dependency direction), and an entry no longer used fails it too.
- A leaf context (today `cash`, ADR-0051 §2) is imported by no context,
  whatever the allowlist says: it reads others through ports, and another
  context that must ask it something declares a port of its own, which the
  composition root wires (as `partner.PlanningGroups` is).
- Tests are not checked: a test may import whatever it needs.

The test also refuses a production import of test support (`pgtest`,
`fixture`, `apitest`, the fake servers, `nfr`).

The test checks Go imports only; the same rule holds for SQL by review. A
context's SQL names its own schema; another context's rows are read and
written through that context's Go API, in the caller's transaction. So
`tenancy` owns the tenant row (the control plane, provisioning, offboarding
and the directory go through it), `identity` answers who deferred work acts
as (`identity.Actors`) and creates a tenant's first administrator, and each
context lists its own operations waiting for a workflow
(`operations.Waiting`) for the workflows dispatcher. Platform packages
own technical tables that sit in context schemas: `fieldcrypt` the tenant
keys (`tenancy.tenant_key`), `platform/audit` the hash chain
(`audit.audit_event`, `audit.chain_head`); `uow` and `authz` read
`tenancy.tenant` and identity's grants to admit a request. Accepted
exceptions, each named at its query:

- The `platform` schema (the outbox, idempotency keys, `platform.operation`)
  is shared technical state. Contexts whose work runs as an operation join
  `platform.operation` to their own rows to find and claim it, locking both
  in one statement; provisioning and the control plane store and replay
  their idempotency keys in it.
- The `ref` schema (currencies, permissions) is reference data every
  context reads.
- Offboarding's export, import and fingerprint read and write every tenant
  table through the catalog (ADR-0021, ADR-0030): they move the tenant's
  data as data.
- `cmd/erp-server`'s backlog gauges count queues across schemas as the role
  that drains each: the operators' read-only view of the cell.
- nfr, test support, reads several schemas to check its load runs.

## 6.8 Definition of done

A change is done when:

- [ ] A change that adds or changes a capability is a slice (ADR-0053): a
      capability a named user or API consumer can use end to end, with at least
      one new or extended step of the pilot walkthrough
      (`scripts/walkthrough.sh`) exercising it through the public API, which
      passes, not skipped, in the batch's run. A fix, refactoring, CI, process
      or documentation change needs no walkthrough step.
- [ ] Acceptance criteria are covered by tests at the right level (§6.6).
- [ ] The lane's fast loop (§6.5) passed and the reviewer has no blocking
      finding, the API-consumer classes of `REVIEW.md` included.
- [ ] Contract, data model and ADRs match what was built.
- [ ] CI is green, including 100% coverage and schema tests: `make ci-local`
      passes on the batch before it merges, and GitHub's `ci-ok`.
- [ ] New permissions are seeded and mapped to roles; new rules have audit
      records and events.
- [ ] Metrics, traces and structured logs exist for new operations, with
      `tenant_id`, `principal_id` and `trace_id`.
- [ ] Migration follows §6.4 and was applied to a copy of production-sized data
      when it touches large tables.
- [ ] The tracker (`docs/tracker.json`) is updated.

## 6.9 Branching, review and release

- Trunk-based: short-lived branches, pull requests into `main`, at least one
  reviewer; two for migrations, contracts and security-sensitive code.
- Review follows `REVIEW.md` (PO decision, 2026-10-26). A finding is
  labelled Blocking (correctness, money, tenancy, authorization,
  concurrency, idempotency, a contract break, an API-consumer class of
  `REVIEW.md` (ADR-0053), a `CLAUDE.md` convention), Nit
  (never blocking, at most three a round) or Pre-existing (not introduced by
  the diff: never held against the step, tracked as `review:<step>` or
  `review:batch<N>`). It
  cites `path:line` and names its bug class, and the author fixes every
  instance of the class in the diff. After the first round a round reviews
  only the changes since the previous one; after three rounds on one step
  with a blocking finding left, the author reconsiders the approach and
  tells the coordinator.
- Commit subjects are a sentence naming the tracker item, prefixed `Fix:`,
  `Refactor:`, `Tests:` (older history also `Test:`), `CI:`, `Plan:`,
  `Tracker:`, `Process:` or `Release:` where they are one of those; the
  version and the changelog are computed from them (ADR-0032). The pull
  request links its tracker item.
- `main` is always releasable. A release is cut by dispatching the release
  workflow from a green `main` commit; a second person approves it in the
  `release` environment. The workflow computes the version
  (`scripts/next-version.sh`) unless one is given, builds and scans the
  images, pushes them tagged with the version to the release registry
  (tooling's ECR, the only one: ADR-0032 amendment of 2026-10-29), copies
  the pinned upstream images (PgBouncer, NATS) into it, signs and verifies
  them all,
  tags the built commit, publishes the GitHub Release with the generated
  notes, and opens, as the release GitHub App so that CI runs on it, the
  pull request that adds them to `CHANGELOG.md`. The environment's
  settings (reviewers, the signing key, the AWS role, the App) are listed in
  `.github/workflows/release.yml`. A run that failed after it pushed the tag
  is dispatched again with the same version, which resumes from the tag.
  Releases are container images promoted through dev → staging → canary
  cell → all cells.
- Feature flags (per tenant) hide incomplete features; flags are removed once
  a feature is fully rolled out.
