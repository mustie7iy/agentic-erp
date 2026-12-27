# ADR-0053: Delivery process: slices, a fast lane loop, full gates once per batch, agent acceptance

**Status:** accepted (product owner, 2026-10-28).

## Context

The product owner found on 2026-10-28 that the delivery process had become
too slow, "a waterfall of waterfall", and decided to change it while keeping
the quality bar: every step is still held to 9.5/10 (07 §7.7). The same
decision sets the priority: a headless ERP, the API and the back end, proven
to work end to end. The user interface is deferred.

What batch 17 measured:

- A lane step took 60–96 minutes, of which about 35–50 minutes were gates
  that the batch's `make ci-local` runs again before the pull request.
- The batch's `make ci-local` took about 70 minutes: the race suite 24, fuzzing
  11, the images 7, coverage 6 and the infrastructure checks 5.5.
- GitHub's pull request check took about 32 minutes.
- About eight questions in the one batch waited on the product owner, and
  every one was answered with the agent's recommendation.
- A demonstration found gaps in the API and the product that no gate had
  caught: the gates proved the code correct, not that a consumer could use it.

Until now a lane ran on its own step nearly every gate the batch runs again
(07 §7.7 item 8, whole-suite race run and whole-repository coverage included),
steps were sized by tracker leaf rather than by what a user can do, contract,
migration and ADR changes waited for the product owner's approval (07 §7.7
item 1), and nothing reviewed a response as its consumer would read it.

## Decision

### a. A fast loop in the lane, the full gates once per batch

A lane runs on its step:

- `gofmt`, `go build ./...`, `go vet`, the lint of changed code, `staticcheck`,
  `gosec` and `gitleaks`;
- `make generate` leaving no diff, and the contract lint and the
  breaking-change check when the contract changes;
- the tests of the changed packages and of the packages that import them
  directly, against real PostgreSQL, with `-race`, once;
- 100% statement coverage of the changed packages;
- the `go-reviewer` agent, under `REVIEW.md`.

The whole-suite race run three times in random order, the whole-repository
coverage gate, fuzzing, the performance budgets, the images, the signing round
trip and the infrastructure checks run once per batch, in `make ci-local`,
unchanged, before every pull request (06 §6.5).

**Rollback trigger.** The coordinator records the cause of each batch's
`make ci-local` failures. If more than one batch in three fails `make ci-local`
on something the old full lane gates would have caught, the lanes return to
the full gates.

### b. A step is a slice

A step that adds or changes a capability is a slice: one capability that a
named user, or an API consumer, can use end to end. It closes one or more
tracker leaves and is sized for one agent in about half a day. It includes the
contract, the domain code, the migration, the tests, the updates to the design
documents and ADRs, and at least one new or extended step of the pilot
walkthrough (`scripts/walkthrough.sh`) that exercises the capability through
the public API.

The walkthrough runs in every batch, as it does now (`cmd/erp`'s
`TestWalkthrough` in `make ci-local`), and is the slice's acceptance
evidence: the slice's step is among the steps the run's summary lists as
passed, not skipped, which the coordinator reads from a `make walkthrough`
run on the batch for the digest (the test prints the summary only when it
fails).

A step that adds or changes no capability (a fix, a refactoring, a CI,
process or documentation change) is held to everything else in this
decision and needs no walkthrough step.

### c. Acceptance by agents

A slice is accepted by the `go-reviewer` agent, which also checks the
API-consumer bug classes in `REVIEW.md`. The product owner is not a gate:
agents act on the product owner's behalf, and no story or demonstration waits
for their approval. After each batch the coordinator publishes a digest: what
changed, the walkthrough steps that passed, the decisions taken and the
process metrics (f). Reading it is optional.

### d. Decide by default

When an ADR, a design document or existing behaviour settles a choice, the
agent decides and records the choice in an "As built" section of the ADR
concerned. The digest lists those decisions so that the product owner can
overrule any of them after the fact; an overrule becomes a tracker item.

When nothing settles the choice, the agent decides it too: a decision that
needs an ADR (06 §6.2) is written as a new ADR, accepted once `go-reviewer`
has no blocking finding on it, and listed in the digest in the same way.

Only four kinds of question block on the product owner: new scope, money or
tax rules, legal or regulatory facts, and the security posture. They are
batched into one question.

### e. Three lanes

Three lanes run at once; the coordinator's `lanegate.sh`, outside the
repository, gives them three slots. `make ci-local` still has the machine to
itself.

### f. Metrics per batch

The coordinator tracks, per batch:

- escaped defects: `main` red after a merge (target 0);
- `make ci-local` failures that a full lane gate would have caught (the
  rollback trigger, a);
- the reviewer's blocking findings per slice;
- the walkthrough steps added;
- the lead time from a lane's start to the merge.

### g. User interface deferred

Changes to the web workspace (ADR-0052) are not the priority. Its existing
tests keep passing.

## Alternatives

- **Keep the full gates in every lane.** Rejected: the lane's gates repeated
  most of what the batch's `make ci-local` runs, and they took the larger part
  of a step's time (Context).
- **Lower the bar to go faster** (fewer race runs, a coverage target below
  100%, mocks for the database). Rejected: the product owner kept the 9.5/10
  bar. The heavy gates move to the batch; none is dropped.
- **Keep the product owner as the approver of stories and demonstrations.**
  Rejected: every blocking question in batch 17 was answered with the
  recommendation, so the wait added time and no decision.

## Consequences

- Lane steps spend their time on the slice, and the full gates run once per
  batch. A fault that only the whole suite or the whole-repository gates find
  is found at the batch, not in the lane, and costs that batch a fix; the
  rollback trigger (a) bounds how often that may happen.
- A step is judged by what a consumer can do through the API, and the
  walkthrough grows with every slice.
- Decisions taken by default are visible after the fact, in the ADRs' "As
  built" sections and the digest, rather than waiting before the work.

What is unchanged:

- 100% statement coverage of production code, the whole-suite race run three
  times in random order, real PostgreSQL and never a database mock, and a
  run-twice test for every workflow activity;
- the reviewer on every step and on the batch's merge, under `REVIEW.md`;
- the red-`main` rule (06 §6.5);
- every tracker item names its source (07 §7.5);
- ADRs and design documents kept current with what was built;
- migrations immutable once merged (one recorded exception, 000665:
  06 §6.4, ADR-0082 As built V329).

Known deviations from common CI practice:

- The heavy gates run on the developer's machine (`make ci-local`), not on a
  CI service, with GitHub's light check and the full suite on `main` on demand
  as the second line (06 §6.5).
- GitHub branch protection is not available on a free private repository. The
  product owner approved it on 2026-10-28, and GitHub refused it: it needs
  GitHub Pro or a public repository. `scripts/merge-pr.sh` enforces `ci-ok` by
  convention instead.

## As built

**Screens: lighter gates, one stream, one review (product owner's decision
of 2026-12-09; 06 §6.5).** On 2026-12-09 the product owner set the goal
"finish by 31 December 2026, demos in January 2027" and approved four
changes to this process for the remaining work, web screens on the existing
API built module by module (Foundation, Finance, Purchasing, Sales, Stock,
Controlling, Administration). They amend e (three lanes) and g (user
interface deferred) for that work alone; every rule for backend changes is
unchanged, no CI time limit was raised and no test dropped for them.

1. *A lighter gate for screen-only changes; the full suite nightly on
   `main`; backend changes keep today's gate.* `scripts/ci-changes.sh`
   decides the class from the changed paths (06 §6.5 lists them);
   `make ci-local-screens` and GitHub's `screens` job are the gates (its
   race tests, since batch 120, in the `screens-race` jobs: As built);
   `scripts/merge-pr.sh` accepts a screens report only when its own run of
   the script calls the change screens-only; `ci.yml`'s `schedule` runs the
   full suite on `main` every night.
2. *Six to eight lanes in one screen stream, merging several times a day.*
   Up to eight lanes, each on screens that do not overlap.
3. *One review pass per batch, blocking only on security, tenancy and
   money; everything else is logged for January.* `REVIEW.md`,
   Screens-only batches.
4. *The coordinator decides screen defaults without asking; the product
   owner overrules in the demonstrations.* The coordinator lists them for
   the demonstrations.

Decided by default, since the decision left them open:

- The class is a list of paths that errs towards the full gates. Inside
  `internal/web` the files that hold security and wiring are named, and a
  file whose name begins as one of them is guarded too; a new Go file
  directly in `internal/web` is otherwise a screen, since a list of the
  screens' own files would have to change with every screen. To make the
  class usable, the screens' routes moved from `server.go` to `routes.go`
  and the upload forms' CSRF checks from `bank.go` and `capture.go` to
  `csrf.go`, without a change of behaviour, and
  `TestScreenRoutesAreGuarded` holds what a route must carry.
- `internal/web/static/vendor/` (the pinned script) is not a screen,
  though the decision's words cover the static files: only the stylesheets
  are.
- Data correctness blocks in the one review pass beside security, tenancy
  and money: a screen that shows or sends a wrong value is the kind of
  defect a demonstration cannot carry. It makes the pass stricter than the
  decision's words, not laxer.
- While the nightly run is queued or in progress a screens-only pull
  request merges, judged by the full run before it; every other pull
  request waits as for a manual run, and a red full run refuses all but the
  fix forward, as before.
- The nightly run is skipped when the newest full run on `main` besides
  itself finished green on `main`'s head.
- Beside the files the decision's words exclude, these are not screens:
  the browser suite's harness and its pinned axe-core, a `go.mod`, `go.sum`
  or `go.work` anywhere, and a change that reaches the deploy or promotion
  checks' paths.
- A light report on a screens-only change is held to the `screens` job
  (and, since batch 120, every part of the `screens-race` jobs), in
  place of the race, coverage and fuzz jobs GitHub rightly skipped for it.
- The screens job's race tests run as the `screens-race` matrix, one heavy
  package per runner (batch 120, review:batch120): `internal/web/e2e`
  alone, `internal/web` alone, the rest of `internal/web/...` with
  `cmd/erp-web`, each `go test -race -shuffle=on -count=1 -timeout 30m` as
  before. In one go test on one four-CPU runner the browser suite was
  stopped at its 30 minutes on PR #200 with the other packages beside it;
  no limit was raised and no test dropped. The parts come from `go list`
  (`scripts/screens-race.sh check`: they partition the whole, the matrix
  names each); `ci-ok` and `scripts/merge-pr.sh` require the matrix where
  they required `screens`. Since 2026-12-13 (cisplit2) the browser suite
  is itself three parts, `e2e-1` to `e2e-3`, its test functions sorted and
  dealt in turn, each a `go test -run`: alone it was stopped at 1804 s on
  PR #206. `check` holds each of its test functions in exactly one part,
  and a part first asks the compiled suite (`go test -list`) for any test
  no part holds; in the full suite's race shards its weight became a
  runner's (1800 s a run), which plans its three runs in four parts.
  Since 2026-12-18 (batch 131) it is five parts in `screens-race` and
  eight in the race shards: part 4/4 of PR #229's race (5) was stopped by
  go test's 45 minutes at 2704 s with no test hung, the four parts' three
  runs adding up to 8025 to 8885 s (2962 s a run) on PR #228, PR #229 and
  main. The weight is that figure scaled by the form ledger (275 forms
  over the 206 round-tripped, 3954 s, the projection for those forms
  only), so the eight parts stay under the
  25 minutes SPLIT allows while the 69 forms still to come get their
  round trips this month; no limit was raised.
- The comparison behind the classes lists both names of a renamed file:
  without that, code moved into a screen's path would have read as a
  screen, and code moved into `docs/` read as documentation alone, a gap
  the documentation rule had since 2026-10-21.
- What the screens' gates leave to the nightly run: the rest of the suite
  and its three shuffled race runs, fuzzing, govulncheck, the budgets
  (`internal/web`'s reports budget among them), the walkthrough and the
  images. Nothing outside `internal/web/...` and `cmd/erp-web` imports the
  screens, so no other package's tests can change with them.

**The batch's gates split between the machine and GitHub (PO decision of
2026-11-10; 06 §6.5).** The repository has been public since 2026-11-04, so
standard GitHub-hosted runners cost nothing and branch protection requires
`ci-ok` on `main`; the two deviations above are to that extent history. A
batch's local gates took about 2 h 13 min, during which every lane waited.
The three longest moved to the pull request's GitHub run as parallel jobs:
the race suite three times in random order, the coverage gate and fuzzing.
Nothing is dropped and no bar is lowered: the gates are the same ones, run
elsewhere.

- `make ci-local` is unchanged. `make ci-local-light` runs everything but
  those three, with the suite once without the race detector (short
  mode, then the walkthrough and the browser suite) in their place, and
  says so in its report; `scripts/merge-pr.sh` merges on a light
  report only when the pull request's own run held the three for that
  commit, read from the run's jobs.
- The shards are computed from `go list` (`scripts/ci-shards.sh`), with a
  check that fails when a package or a test would run in none. `main`'s
  full run uses the same shards. Since 2026-12-06 (shortsplit) the
  `short` job's suite runs by the same script's short plan: a package
  over half of the 20-minute package limit in short mode
  (`internal/integration`, and `internal/ledger` since PR #185) runs in
  parts beside the others, rather than the limit being raised; the job's
  database allows 400 connections for its five test binaries at a time
  (06 §6.5).
- Decided by default, since the decision left them open: the coverage
  shards hand their profiles to the gate through the run's cache entries
  (no artifact action is pinned in the workflows, and adding one needs a
  version nobody could check offline); a light report on a
  documentation-only change accepts the skipped jobs, the skip decided by
  the script itself; a manual run on any branch waits for the one before it
  rather than cancelling it; the red-`main` rule is enforced by
  `merge-pr.sh`, which also refuses while `main`'s full run is still going,
  with `--fix-forward` for the repair; a full run GitHub calls failed
  counts as green when only its `ci-ok` did not run and every job `ci-ok`
  requires of a manual run is there and succeeded.
- Kept local on purpose: the static checks and the performance budgets (a
  shared runner is too noisy to time a budget on a pull request). `main`'s
  manual run still runs the budgets at scale 2, as before.
- Limits kept: standard runners only, no self-hosted runner, no new secret,
  `promotion.yml` and the fork approval settings untouched, and
  `contents: read` (or nothing) on the new jobs.
