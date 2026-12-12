# agentic-erp

Multi-tenant ERP in Go: a modular monolith on PostgreSQL 17 (row-level security per tenant),
a contract-first HTTP API generated with ogen, a transactional outbox to NATS, and Temporal for
long-running workflows. The design lives in `docs/design/` (01–07) and the decisions in
`docs/design/adr/`; read the relevant ADR before changing anything it covers. Work items are
tracked in `docs/tracker.json` (T-numbers).

## Commands

```bash
# bash 5 is required locally (on macOS: brew install bash, Homebrew's bin first on PATH); scripts/walkthrough.sh refuses macOS's /bin/bash 3.2
make db-up                    # PostgreSQL 17 in Docker on :55432 (needed by most tests)
export DATABASE_URL='postgres://postgres:dev@localhost:55432/postgres?sslmode=disable'
go build ./...
make lint                     # structural lint of code changed since main (.golangci.yml)
go test -short ./internal/<pkg>/...   # fast loop for one package
make test                     # vet + whole suite with -race
make coverage                 # 100% statement coverage gate (CI enforces it)
make ci-local                 # every gate CI has, locally, before a PR is merged (06 §6.5)
make ci-local-light           # the same without race ×3, coverage and fuzzing, which the PR's GitHub jobs run
make ci-local-screens         # the lighter gates of a screens-only change (web screens alone); refuses any other change
make generate                 # regenerate api/gen after editing api/openapi.yaml
```

Never edit `api/gen/` by hand: it is ~620k lines generated from `api/openapi.yaml`. Change the
spec, run `make generate`, and commit both.

## How quality is kept: four layers

Rules are only as good as what enforces them. This repository uses four layers, from advice to
hard gate. Follow all of them; the later ones will stop you if you skip the earlier ones.

### 1. These conventions (read before writing code)

**Data and transactions**
- Request work runs inside the unit of work (`internal/platform/uow`). Get the transaction and
  principal with `tx, p, err := reqctx.Request(ctx)` and **handle `err`**; never `_` it.
- Tenant isolation is PostgreSQL RLS (ADR-0003). Never bypass it, never add a query that takes a
  tenant id from user input instead of the scoped transaction.
- Money is `money.Minor` (integer minor units, ADR-0005). No `float32/float64` for amounts or
  quantities, and no raw `int64` where a `money.Minor` is meant.
- State-changing rows are read `FOR UPDATE` (or updated with a guard on the expected
  `version`/state) — ADR-0008. Every external effect goes through the outbox in the same
  transaction (ADR-0007), and every state change writes an audit record (ADR-0011).
- SQL is parameterized (`$1`…). Identifiers go through `pgx.Identifier{…}.Sanitize()`. Never build
  SQL with `fmt.Sprintf` from values.

**Workflows (Temporal, ADR-0012)**
- Every activity must be idempotent: running it twice, including after a commit whose completion
  was lost, leaves the same state and publishes no duplicate event. Guard updates with the
  expected prior state (`WHERE escalations = $n`, `WHERE status = 'pending'`, an idempotency key).
- `workflow.GetVersion` results must be branched on; a discarded result is a bug.
- Workflow code is deterministic: no `time.Now`, no randomness, no I/O outside activities.

**Errors**
- Wrap errors that cross a package boundary with context:
  `fmt.Errorf("payments: release run %s: %w", id, err)`. API-facing errors are
  `problem.*` values; register database constraint → problem mappings as the existing packages do.
- No `panic` outside `main` and init-time wiring. No silent fallbacks: a missing security
  setting (keys, issuers) fails startup in production rather than logging a warning.
- Never discard an error without a comment saying why it is safe. The one accepted exception is
  pgx's `rows, _ := tx.Query(…)`: a failed Query returns rows whose error `pgx.CollectRows`,
  `pgx.ForEachRow` or `rows.Err()` reports, so the error is handled there.

**Structure**
- Functions ≤ 60 lines, cognitive complexity ≤ 20. Split long orchestration into named steps.
- Before writing a helper, search for an existing one (`internal/platform/*`, `money`, `etag`).
  Never copy a helper into another package; move it to `internal/platform` and reuse it.
- A context may not import another context's internals. A new cross-context import needs an
  interface in the callee's published API and, if it changes a dependency direction, an ADR.
- Comments explain *why*, not what. Each package has a doc comment citing its ADRs.

**Tests**
- Real PostgreSQL via `internal/platform/pgtest`; never mock the database.
- Cover every database error path with `pgtest.FailingTx` (see `TestDatabaseFailures` tests).
- Table cases run in `t.Run(name, …)`, one clear assertion message per check
  (`got %v, want %v`), not long `||` chains.
- No `time.Sleep` in tests: inject a clock (`Now func() time.Time`) or poll for the condition.
- Workflow activities get a run-twice test proving idempotency.
- Coverage stays at 100% of production statements; untestable code is a design smell, not an
  exclusion.

**Schema and API** (docs/design/06-engineering-process.md §6.3–6.4)
- Migrations are immutable numbered up/down pairs; expand → migrate → contract; `tenant_id`
  leads every key; RLS on every table; a schema test for every database-enforced rule.
- API changes start in `api/openapi.yaml` / `api/asyncapi.yaml`; no breaking changes without an
  entry in `api/breaking-accepted.txt` and a reason.

### 2. Machine checks (automatic)

- `.golangci.yml` enforces function length, complexity, duplication, error wrapping, banned calls
  (`time.Sleep` in tests, `panic`, floats for money) and test-helper hygiene. `make lint` checks
  code changed since `main` (the fast loop); `make lint-all` checks the whole tree except api/gen,
  which is at zero issues, and CI runs it on every push and pull request.
- Claude Code hooks (`.claude/settings.json`) run after every Go edit (`gofmt` and lint of the
  edited package) and before you finish (build, lint, short tests of changed packages). If a hook
  reports a problem, fix the cause; do not suppress it.
- A `//nolint:<linter> // <reason>` is allowed only with a specific reason, and the reviewer
  will challenge it.
- `make ci-local` runs every gate locally at CI's pinned versions: vet, staticcheck, gosec,
  govulncheck, gitleaks, contract lint, the breaking-change check (oasdiff, and
  `cmd/enumcompat` for values removed from open enumerations), `-race` three times
  shuffled, the coverage gate, fuzzing and performance budgets (and each budget test's
  whole time). `make ci-local-light` leaves the race runs, the coverage gate and fuzzing
  to GitHub, which runs them on every pull request as parallel jobs (the shards of
  `scripts/ci-shards.sh`) beside its static checks and the suite without `-race`, and
  runs the suite once without `-race` instead (PO 2026-11-10). GitHub runs the full
  suite on `main` on demand after each batch, in the same shards (06 §6.5). Merge with
  `scripts/merge-pr.sh <n>`, which requires `ci-ok` and a passing local report, and for
  a light report that the pull request's own run held the race, coverage and fuzz jobs;
  while the latest full run on `main` is red or still running, nothing merges but the
  fix forward (`--fix-forward`).
- A **screens-only** change (PO 2026-12-09) takes lighter gates. `scripts/ci-changes.sh`
  decides the class, nobody else: every changed path is under `internal/web/ui/`,
  `internal/web/static/css/`, `internal/web/i18n/` or `internal/web/e2e/`, or is a Go file
  directly in `internal/web`, or documentation. Not screens, so the gates above apply
  unchanged: `internal/web/session/`, `internal/web/static/vendor/`, the files of
  `internal/web` that hold its security and wiring (`server`, `signin`, `oidc`, `csrf`,
  `config`, `api`, `assets`, `home`, `me`, `refusal`, `capture_relay`, `approval_draft`, their
  tests, the guard tests the script's header lists, and any file named `server*`, `signin*`,
  `oidc*`, `csrf*`, `config*`, `session*`, `auth*`, `security*` or `cookie*`), the browser
  suite's harness (`internal/web/e2e/e2e_test.go`, `e2e/testdata/`), `cmd/erp-web`, a
  `go.mod`, `go.sum` or `go.work` anywhere, a change that reaches the deploy or promotion
  checks' paths, and everything else outside `internal/web`. `make ci-local-screens` runs
  gofmt, build, vet, lint-all, staticcheck, gosec, gitleaks, `make generate` with no diff,
  the tests of `internal/web/...` and `cmd/erp-web` with `-race` once (the browser suite
  included), 100% coverage of `internal/web/...`, the budget tests of `internal/web`
  (`scripts/budgets.sh of internal/web`: a page's 100 KB of HTML and its 30 ms), and the
  layout and tracker tests; GitHub
  runs the `screens` job, and the web tests' race run split over the `screens-race` jobs
  (one heavy package per runner, `scripts/screens-race.sh`), in place of the short, race,
  coverage and fuzz jobs.
  `scripts/merge-pr.sh` accepts a screens report only when its own run of
  `scripts/ci-changes.sh` calls the change screens-only. The full suite runs on `main`
  every night; a red full run still stops every merge but the fix forward, and only a
  screens-only pull request merges while the nightly run is in progress. A new screen's
  routes go in `internal/web/routes.go`, never `server.go`.

### 3. Review before reporting done

After any non-trivial change (new feature, workflow, migration, anything touching money,
tenancy, auth or concurrency), run the **`go-reviewer`** agent on the diff and resolve every
blocking finding before telling the user the work is done. Report what it found and what you
changed. For large branches the user may also run `/code-review high` or `/code-review ultra`.
`REVIEW.md` sets the rules: findings labelled Blocking, Nit or Pre-existing; every instance of
a named bug class in the diff fixed, the API-consumer classes included; after three rounds on
one step with a blocking finding left, reconsider the approach and tell the coordinator.

A screens-only batch (layer 2) is reviewed once (PO 2026-12-09): one `go-reviewer` pass on
the batch's diff, not one per step. A finding blocks only when it is about security,
tenancy, money or the correctness of data shown or sent; every other finding is listed for
the January backlog and not fixed in the batch (`REVIEW.md`, Screens-only batches). Every
other change is reviewed as above.

### 4. Small, specific tasks

- A step that adds or changes a capability is a slice (ADR-0053): one capability a named user
  or API consumer can use end to end, closing one or more tracker leaves (T-numbers), sized for
  one agent in about half a day. It carries its contract, domain code, migration, tests, doc
  and ADR updates, and at least one new or extended step in `scripts/walkthrough.sh` exercising
  it through the public API, which is its acceptance evidence (the step passes, not skipped, in
  the batch's run). A fix, refactoring, CI, process or docs step needs no walkthrough step;
  everything else applies. State its acceptance criteria up front. One slice at a time per
  lane; three lanes run in parallel on code that does not overlap (07-transition §7.7).
- Web screens on the existing API (PO 2026-12-09: finish by 31 December 2026, demonstrations
  in January 2027) are built module by module in one screen stream of up to eight lanes,
  each lane on screens that do not overlap, merging several times a day as screens-only
  batches on the lighter gates of layer 2. A screen step needs no walkthrough step; its
  evidence is its own tests and a browser test in `internal/web/e2e`. The coordinator
  decides a screen's defaults (layout, wording, order, what a list shows first) without
  asking and lists them for the demonstrations, where the product owner overrules. A
  screen that needs anything outside the screens-only paths (a contract change, a new API
  operation, a session or sign-in change) is not a screens-only change: that part is a
  step of its own under every rule here.
- Every step is held to the bar the refactoring programme reached (9.5/10) and built with the
  loop in `docs/design/07-transition.md` §7.7; `docs/tracker.json` is the only plan (§7.6).
- If a request is broad ("build approvals"), split it into slices first.
- Each step ends green in the lane's fast loop (ADR-0053, 06 §6.5): gofmt, build, vet, lint of
  changed code, staticcheck, gosec, gitleaks, `make generate` with no diff, contract lint and
  the breaking-change check when the contract changes, the tests of the changed packages and
  of the packages that import them directly with `-race` against real PostgreSQL, 100%
  coverage of the changed packages, and `go-reviewer`. The whole-suite race run ×3, whole-repository coverage,
  fuzzing, budgets, images, signing and infrastructure checks run once per batch, unchanged:
  all of them in `make ci-local` before the pull request, or the first three in the pull
  request's GitHub jobs and the rest in `make ci-local-light`. Commit per step with a message naming
  the T-number, as the existing history does.
- Decide by default: when an ADR, design doc or existing behaviour settles a choice, decide and
  record it in the ADR's "As built" section; when nothing settles it, write a new ADR, accepted
  once `go-reviewer` has no blocking finding. Either way the batch digest lists it for the
  product owner to overrule. Only new scope, money or tax rules, legal or
  regulatory facts and security posture wait for the product owner, batched into one question.
- Update `docs/tracker.json` and any affected design doc or ADR in the same change. A new
  tracker leaf item names its source in `src` (07-transition §7.5); a test refuses one without.

## Definition of done

`make lint` clean · `go build ./...` · the lane's fast loop green on the step · the batch's
gates pass before it merges (tests with `-race` ×3, coverage at 100%, fuzzing): `make ci-local`,
or `make ci-local-light` with the pull request's race, coverage and fuzz jobs green ·
GitHub's `ci-ok` green · a slice's walkthrough step passes in the batch's run ·
`go-reviewer` has no blocking findings · contract, data model, ADRs and tracker match what was
built (06-engineering-process §6.8).

For a screens-only batch (PO 2026-12-09), in place of the batch's gates and the walkthrough
step: `make ci-local-screens` passes, the pull request's `screens` and `screens-race` jobs
and `ci-ok` are green, the batch's one `go-reviewer` pass has no blocking finding (security, tenancy, money,
data correctness), its other findings and the screen defaults decided are listed for
January, and the tracker matches what was built. The backend's rules are unchanged.
