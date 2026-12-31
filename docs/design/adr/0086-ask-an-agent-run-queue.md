# ADR-0086: A person asks for an agent's run through a queue of runs

**Status:** accepted once `go-reviewer` had no blocking finding on S1
(batch 128, lane askrun). The product owner chose the design and its
limits on 2026-12-17 (design A of the ask-an-agent plan, decisions 1–6).
It amends ADR-0072 §6 ("Agents are started by a person; none runs on a
schedule", line 198) and §1 ("nothing imports it but `cmd/erp`"); ADR-0052
stands unchanged: no agent runs in `erp-web`.

## Context

A recommending agent (ADR-0072) runs today only from the command line,
`erp agent <name>`, with the agent's own token (`ERP_AGENT_TOKEN`); only a
principal of kind agent starts a session (`internal/agents`, ADR-0036). The
product owner wants a person to ask for an agent's run from the browser
(16 December 2026). `erp-web` holds the person's token alone and runs no
agent (ADR-0052), and the cell has no server-side start of an agent: no
operation, no workflow.

Three designs were weighed: (A) a queue of runs a person asks for and an
operator-run runner claims with the agent's token; (B) a Temporal workflow
in the cell acting as the agent, which would have the cell hold agent
credentials or act without the agent's token, a change of security
posture; (C) the agent loop in `erp-web`, which ADR-0052 rules out. The
product owner chose A.

## Decision

### 1. A run is asked for, queued, and read

`agents.run` (migration 000587) holds each run a person asks for: the
agent's name, its plain parameters, its status, the Operation that tracks
it (ADR-0019 pattern, as the MRP run), who asked and when, who cancelled
and when. `requestAgentRun` (`POST /v1/agent-runs`, 202 with the
Operation, `x-agent: false`) queues one; `getAgentRun` and
`listAgentRuns` read them under `agents.session.read`; `cancelAgentRun`
cancels a queued run at its version. In S1 a run is `queued` or
`cancelled`; S2 adds the states a runner moves it through.

The Operation's kind is `agents.run`. No dispatcher selects it, so nothing
in the cell runs it; `cancelOperation` refuses it (409
`platform.operation_not_cancellable`, naming `cancelAgentRun`), so the run
and its Operation are cancelled together, under the run's lock then the
Operation's, an order the claim of S2 keeps.

### 2. Who may ask

Asking and cancelling need the new permission `agents.run.request` (not an
approval permission). The person must also hold, usable under the
segregation-of-duties rules in force, every permission the agent's tools
read with: the union of `x-permission`, `x-also-permissions` and every
`x-entity-permissions` value of each operation the agent's package
declares in `Reads`, derived from the contract at start, never a second
list. One missing or barred is 403 `identity.permission_missing` naming
all of them and nothing of the data. Only the person who asked cancels
(403 `agents.not_your_run`). An agent or a service may not ask
(`x-agent: false`).

### 3. Which agents: the allow-list

`app.Askable` lists, by their commands' names, the recommending agents
that only read and take plain parameters, each with its parameters as its
command takes them (a code, an id, a date, a period `FROM..TO`, a year, a
count from 1 to 100, a list of codes, or a short text): `invoices` (off
the list from S3, As built S3 item 1, until 2026-12-30, when it came back
for one held invoice, As built at the end), `credit-score`, `access-roles`, `access-sod`, `access-review`,
`bid-compare`, `collections`, `support-diagnose`, `integration-monitor`,
`savings`, `control-monitor`, `risk`, `plan`, `replenish`, `count-plan`,
`demand-forecast`, `enablement-docs`. Left out: the configuration,
migration and test agents; an agent that writes beyond its recommendation
(the regulatory and support agents' drafts, the controlling agent's
repostings, and the agents that propose in other contexts: reconcile,
close-accruals, close-variances, cash-variance, tax-draft); one that reads
a file (regulatory-notice); and the support and enablement agents'
replies, which recommend nothing (support-ask, enablement-help). The
support agent's diagnosis takes the object's type and id; its free-text
"what happened" is left out. A name off the list is 422
`agents.agent_not_askable`; parameters the agent does not take, or values
not of their kind, are 422 `agents.invalid_parameters` with a field error
each.

To read the agents' declarations, `internal/app` imports the agent
packages, which ADR-0072 §1 said only `cmd/erp` imported; they still import
no context.

### 4. Limits

- One queued run of an agent per tenant, enforced by the partial unique
  index `agent_run_one_at_a_time` (409 `agents.run_in_progress`, naming
  the run queued); S2 widens it to the running states.
- A person asks for at most `ERP_AGENT_RUNS_PER_DAY` runs in a UTC day,
  cancelled ones included (429 `agents.run_limit_reached`), counted under
  a per-person transaction lock so two requests at once cannot both pass.
  Required in production (1–1000); 20 in development. The refusal's
  `Retry-After` is the seconds left of the UTC day, by the database's
  clock. The product owner
  has not set the production number (open value).
- Refused while the tenant's AI is switched off or suspended (403
  `agents.ai_disabled`, ADR-0036); a cancellation is not, as it only stops
  what was asked for.

### 5. Record and audit

The run records who asked; a run names who asked and who cancelled it by
id and by name (`requested_by_name`, `cancelled_by_name`), the names read
from the identity directory when the run is read, through a port the
composition root wires, so no name is stored with the run. Each request and cancellation writes an audit
record; the request's names the agent, the parameters' names (not their
values) and the Operation. The run publishes no event of its own; the
Operation's cancellation publishes `operation_completed`.

### 6. The runner is an operator's process (S3)

The runner, `erp agent serve`, is a new process the operators run, outside
`erp-web` and outside the cell's request path, holding the agent's token
as `erp agent` does today. It is out of S1; built in S3 (As built S3).

### 7. The screen (S4)

The web workspace's **Agent runs** and **Ask an agent** pages (batch 129,
ADR-0052 "As built: ask an agent") call the four operations of §1 and
nothing else: no polling, a queued run's page offers to show it again.
Since S4b a run's page also reads the recommendations of the run's session
(`listRecommendations?session_id=`), as S2 named it on the run (S4b notes
below).

## Consequences

- A person can ask for a recommendation without a command line; nothing
  runs it until S2 and S3 are built, and the queue holds one run per agent.
- Asking is no wider than reading, but for company access: the person
  holds every permission the agent will read with, while a parameter such
  as `company` is not yet checked against the companies they may see
  (S2; built, As built S2 item 9).
- The allow-list is code: adding an agent to it is a reviewed change.

## Defaults taken (for the product owner's digest)

1. The 202 carries the run's Operation (the contract's rule for a 202, as
   the MRP run); its `resource` is the run.
2. `cancelOperation` refuses an agent run's Operation; `cancelAgentRun`
   cancels both, the run's lock first.
3. Runs are read under `agents.session.read`; only the requester cancels.
4. The daily number counts by UTC day and includes cancelled runs.
5. Every permission an operation names is required (fail closed); a
   permission a segregation-of-duties rule bars counts as missing.
6. Only the tools' reads count; a read an agent's code makes before its
   session (its objects' lookup) is covered by the same permissions in
   every agent on the list.
7. The audit names the parameters, not their values.
8. The production helm value is left empty, so a production cell does not
   start until the operators set it.

## Notes for S2

- Claim under the run's lock then its Operation's (the cancellation's
  order); widen `agent_run_status_check`, the ended-run trigger and
  `agent_run_one_at_a_time` to the running states.
- A requester deactivated since asking: refuse the run at the claim, as
  long-running jobs do (product owner, 2026-11-03).
- Segregation of duties: the requester may later decide the
  recommendation; whether a rule should bar asking and deciding together
  was not built in S1 (it is not a few lines) and is S2's to settle.
- Company access: a parameter such as `company` is not checked against the
  requester's company access in S1; the runner reads with the agent's
  principal. S2 should check it at the request or the claim.

## As built (S2: claim and settle, batch 129, lane askrun2)

Migration 000588 (expand only) adds the runner's states and columns; the
contract adds `claimAgentRun` and `failAgentRun`, `run_id` on
`startAgentSession` and `operation_id` on `AgentSession`.

1. **States.** `queued` → `claimed` (the runner took it) → `running` (the
   agent's session started for it) → `completed`, `failed` or `refused`
   as that session ended; `claimed` → `failed` when the runner could not
   start it (`failAgentRun`); `queued` → `refused` at the claim;
   `queued` → `cancelled` as before. `agent_run_status_check`, the trigger
   `agent_run_ended_fixed` (now every ended state) and
   `agent_run_one_at_a_time` (queued, claimed or running) are widened; new
   checks tie `claimed_by`/`claimed_at`, `session_id`, `ended_at` and
   `reason_code`/`reason` to the states, `agent_run_of_session` keeps a
   session to one run, and the down refuses while a run left the queue.
2. **The claim is the run's own custom method**, `POST
   /v1/agent-runs/{id}:claim` at the version read (`If-Match`): the
   contract's rule gives a collection's custom method a 202 and an
   Operation, which a claim is not. The runner finds the oldest queued run
   of its agent with `listAgentRuns` (one is queued at a time anyway). Two
   claims at once claim it once (the other 412, or 409
   `agents.run_not_queued`); a lost answer is replayed by its
   `Idempotency-Key`.
3. **Who claims.** An agent principal whose `agent_type` is the type the
   allow-list gives the run's agent (`identity.AgentKind`): a person or
   service is 403 `agents.not_an_agent`, another agent 403
   `agents.not_the_agent`. The three access agents share the type
   `access`, so an access agent claims runs of each. A run names its
   claimant (`claimed_by`, `claimed_by_name`).
4. **Locks.** The claim, the runner's failure and the cancellation lock
   the run, then its Operation (`operations.Begin`, new: queued to
   running, 409 `platform.operation_not_queued` otherwise; `Fail`,
   `Succeed`); a run's session start locks the run and inserts the
   session; a session's end locks the session, then the run, then the
   Operation. No path locks a run and then an existing session.
5. **The session is the run's.** `startAgentSession` with `run_id` takes a
   run the caller claimed and has not started (else 422
   `request.reference_not_found` naming `run_id`); the run names the
   session (`session_id`) and the session the run's Operation in its
   `operation_id`, the column 000010 gave sessions for their Operation and
   left unused, so no second link was added.
6. **Settled once.** The session's end settles the run in its
   transaction: `completed` completes it and its Operation succeeds with
   `result` `{session_id, recommendations}`; `failed` or `refused` ends
   the run so with `agents.session_failed`/`agents.session_refused` and
   fails the Operation with that problem. A session ends once (409
   `agents.session_ended` after), so neither the run nor its Operation
   changes again and OperationCompleted is published once.
7. **Refused at the claim**, for the person who asked: no longer active
   (403 `identity.principal_blocked`, `identity.Actors.MayAct`, product
   owner 2026-11-03); lacking or barred from `agents.run.request` or a
   permission the agent's reads need (`identity.permission_missing`, read
   as their own requests read it); a `company` no longer one they may act
   in (`agents.invalid_parameters`). The run ends `refused` with the
   problem's code and detail, its Operation failed with it, and the claim
   answers 200 with the refused run.
8. **AI off is not a refusal at the claim.** The unit of work refuses
   every request of an agent while the tenant's AI is off (ADR-0036's
   kill switch), the claim included, so the run waits queued until the AI
   is on again or the person cancels it, as running work waits while a
   tenant is suspended (product owner, 2026-11-09).
9. **Company access (S1's open point).** A parameter of kind `Company`
   (the allow-list's `company`) must be the code of a legal entity the
   person may act in when they ask (422 `agents.invalid_parameters` naming
   it, an unknown code and one outside their access alike, so codes cannot
   be probed) and again at the claim. Other parameters naming objects (a
   customer, an RFQ, a run, a plant, a material) are not checked against
   the person's company access: the agent reads them with its own
   principal and access.
10. **Who reads runs.** Runs stay readable tenant-wide under
    `agents.session.read`, parameters included, as the agents context
    reads sessions, tool calls and recommendations: none of them is
    company-scoped. A company-scoped read of the agents context would be a
    new posture for all of them, not made here.
11. **Asking and deciding.** No segregation-of-duties rule was built (the
    product owner: the requester may also decide, recorded, a rule
    optional). The decision's audit record names the run (`run_id`) and
    who asked (`requested_by`) beside its actor, the decider; the chain
    recommendation → session (`session_id`) → run (`session_id`,
    `requested_by`) and the session's `operation_id` → the Operation's
    `resource` lead an auditor from either end.
12. **Audit.** `agents.run.claim`, `.refuse`, `.start`, `.end` and `.fail`,
    each naming the agent and the Operation or session.

Defaults taken (for the product owner's digest): 2, 3, 5, 6's result, 8,
the codes of 6 and `agents.runner_failed`, 10 and 11's audit fields.
Left open for S3: a run claimed by a runner that stops before it starts
the session stays claimed, holding its agent, until that runner fails it;
one whose runner stops after starting the session stays running, holding
its agent, until the agent's token ends the session, which the unit of
work also refuses while the tenant's AI is off. The person cancels only a
queued run. A lease, a runner's restart picking its own runs up again, or
a person's cancellation of a claimed or running run is for S3 or later.

## As built (S3: the runner, batch 129, lane askrun3)

Migration 000589 (expand only) adds the runner's lease; the contract adds
`renewAgentRun`, `lease_until` on `AgentRun` and widens `failAgentRun` to
a lost run (`agents.runner_lost`); the command line adds `erp agent serve`.

1. **The runner.** `erp agent serve [-every 5s]`, run by an operator with
   an agent's own token (`ERP_AGENT_TOKEN`, `ERP_API_URL`), exits on a token
   that is not an agent's (`GET /v1/me`); while the AI is off or the API
   fails it reads who it is again with the waits below rather than exit.
   Each round it fails its agents' lost runs (item 3), then reads the queued runs, oldest first, and claims the
   first whose agent the command line runs and its token's type may claim:
   a claim refused with `agents.not_the_agent` marks that agent not its
   own for the rest of the process, so one runner serves every agent of
   its token's type (the three access agents share one) and needs no list
   of its own. It runs one run at a time, exactly as `erp agent <name>`
   does: the run's parameters become the command's flags (`key_date` is
   `-key-date`), and the session the agent's code starts is bound to the
   run (`apitools.ForRun`: `startAgentSession` with `run_id`; a second
   session for one run is refused before the API), so the session's end
   settles the run as S2 built. The agents' code is unchanged and not
   copied. A run whose agent started no session is failed
   (`failAgentRun`, `agents.runner_failed`) with why: what the agent said
   (an agent with nothing to do says so and starts none), or the error
   that stopped it. A run refused at the claim, or taken by another runner
   meanwhile (409, 412), is left. The `invoices` agent is no longer on the
   allow-list (§3; `requestAgentRun` refuses it with
   `agents.agent_not_askable`, the value kept in the open enumeration): it
   starts a session per held invoice, and a run is settled by its one
   session's end, so a run of it would review the first invoice alone and
   report the run completed. Bringing it back needs it to review in one
   session; the review of S3 found it (built 2026-12-30, at the end). It polls again at once after a run,
   after `-every` when nothing was queued, and after a growing wait (the
   poll's length times the failed rounds in a row, at most a minute) while
   the API fails, the waits injected (`backoff.Wait`) so tests never sleep.
2. **The lease.** A claimed or running run holds `lease_until` (exactly
   then, `agent_run_lease_check`; 000589), set by the claim to the cell's
   `ERP_AGENT_RUN_LEASE` from then (5 minutes by default in every
   environment, 10 seconds to an hour: a liveness setting, neither
   security nor money), by the database's clock. The runner renews it a
   third of its length after each renewal while it holds the run
   (`renewAgentRun`, by the agent that claimed it alone, 403
   `agents.not_your_run`; a run no longer claimed or running is 409
   `agents.run_not_claimed`; `If-Match: *` is allowed, as the run's
   version moves with the session's start). A renewal is audited
   (`agents.run.renew`) and moves the version. A run that ends lets its
   lease go. A run claimed or running before 000589 is given a lease that
   has already passed.
3. **A lost runner.** Once a run's lease has passed, the agent that claimed
   it, or another agent of the type that claims the run's agent (the
   claim's check), fails it, claimed or running (`failAgentRun`, which now judges the
   lease by the database's clock): the run and its Operation end with
   `agents.runner_lost`, and a running run's session is ended `failed` in
   the same transaction, so the lost runner, if it comes back, can neither
   record in it, end it nor renew the run (409). A running run whose lease
   holds is still settled only by its session's end (409
   `agents.run_not_claimed`). Locks: a running run's session is locked
   before the run, the order a session's end takes; a run that changed
   between the first read and the lock (its session started or ended
   meanwhile) is 412. The runner, started again, fails its agents' runs
   whose lease had passed when it read them (`lease_passed`, judged by the
   database's clock, never the runner's: a runner's clock ahead of the
   database's once failed a run it judged lost as `agents.runner_failed`
   in a race run of the walkthrough), at the version read, before it looks
   for queued ones; a run renewed or started meanwhile is 412, and a run
   of another type's agent, refused, marks that agent not its own. Two failures at once fail it once; a failure
   and the session's end at once settle it once.
   **Posture (the narrower of two):** only agents fail a lost run: the one
   that claimed it, or, once the lease has passed, an agent of its type,
   so a run whose claimant's principal was deactivated or replaced (its
   token refused) is still freed by the new principal's runner; before the
   lease passes another agent is refused (403 `agents.not_your_run`). The
   wider posture, also letting the person who asked (or an administrator)
   end a run whose lease has passed, was not taken: a person would then
   end an agent's session. Until a runner of the agent's type runs again, a
   lost run holds its agent; the person sees `lease_until` passed.
4. **AI off.** The unit of work refuses every request of an agent while
   the tenant's AI is off (S2 item 8), so the runner's reads and claims
   are refused with 403 `agents.ai_disabled`: it treats that as waiting,
   polls at `-every`, and says so once when the AI goes off and once when
   it is on again, not at each poll.
5. **Stopping.** SIGINT or SIGTERM stops the runner between runs; the run
   in hand, from the claim's request on, is not cut short (the claim and
   the work run on a context the signal does not end) but settled first,
   then it stops; a signal before a claim is sent stops it unclaimed. A process killed outright
   leaves its run to item 3.
6. **The token's lifetime.** The command line holds the token it is given
   and renews none: there is no refresh or re-mint path in `erp` (the
   development issuer's tokens last an hour, `authn.DevTokenTTL`; a
   production agent's token is its provider's client-credentials token,
   bound to its certificate, ADR-0033, which the command line does not
   obtain). When the API answers 401 the runner exits (status 1) with a
   message saying to start it again with a new token of the agent; a run
   it held is failed as lost by the next runner once its lease has
   passed. No credential mechanism was added (security posture): how an
   operator keeps a long-lived runner's token current is the product
   owner's question.
7. **Deployment.** No command-line process of `erp` is deployed today (the
   chart runs `erp-server`, its migration job and the platform's
   services), so the runner has no chart or image of its own here (the
   chart passes `ERP_AGENT_RUN_LEASE` to `erp-server`, `server.agentRunLease`): the
   operator runs `erp agent serve` with each askable agent's token
   (docs/try-it.md says how on the try-out). Its deployment is the next
   step. `scripts/try-it.sh` does not start one: its agents' passes last
   an hour and, in live mode, a runner would spend the product owner's
   model money on runs nobody watches.

Defaults taken (for the product owner's digest): 1's one runner per token
for every agent of its type, its waits, and failing a run whose agent
started no session with what the agent said; 2's five-minute lease in
every environment, its renewal a third of the way, audited, `If-Match: *`;
3's narrower posture (agents only, an agent of the run's type once its
lease passed) and ending the lost run's session; the `invoices` agent
taken off the allow-list; 6's exit on an
ended token; 7's deployment left to the operator.

## S4b notes (the run's page past the queue, lane runpage)

A screens-only step on the run's fields S2 and S3 added; no operation,
contract, session or sign-in change. Decided by default (ADR-0052 "As
built: ask an agent" lists the wording):

1. **Reads.** The page reads the run (`getAgentRun`) and, once the run
   names a session, the first page of that session's recommendations
   (`listRecommendations?session_id=`), both under `agents.session.read`.
   The agent that picked the run up is named by the run itself
   (`claimed_by_name`), on the page and in each recommendation's row, so no
   principal's name is read; the list shows it from the list's own items,
   with no call per row. The session is not read: its page in the
   workspace (`/agent-sessions/{id}`) is linked by its id.
2. **Order.** What may be done first, then where the run stands: a queued
   run "waiting for a runner"; why a run failed or was refused; what the
   agent recommended; who is running it (the agent, when it picked the run
   up, its hold, its session); then what was asked and the record (with
   when it ended).
3. **The lease in plain words.** "Held until …" while `lease_passed` is
   false, "Hold passed …" with what follows (the next runner of the agent
   ends the run as lost) once it is true, judged by the API's clock, never
   the workspace's.
4. **Why it ended.** Each `reason_code` the contract names has the
   workspace's words; the code and the API's `reason` (what the runner or
   the agent said) are shown beneath. A code the workspace does not know is
   said by the API's `reason` alone, with the code.
5. **Refused reads.** Recommendations the API refuses (a 4xx) are said in
   their place, the page still shown; the API down fails the page, as every
   page's read does.
6. **The list** gains the statuses of a run's life as tabs (in lifecycle
   order) and a "Picked up by" column: the agent's name, "Waiting for a
   runner" for a queued run, else the dash.

Not shown, as it would need a change outside the screens: the session's own
status and costs on the run's page (one more read, `getAgentSession`, the
session's page shows them); the run's recommendations beyond the first page
are behind the link to the recommendations' list filtered to the session.

## As built (2026-12-19: the try-out's runners, lane tryrunner2)

Test tooling only: no change to the agents, the API, the contract or the
security posture. It amends S3 item 7's last sentence for the try-out
(product owner's decision by default of the coordinator, 2026-12-19,
option A of lane tryrunner's finding: after the story the stand-in
answered every call with the last capture's JSON, so an agent's run
ended with no recommendation).

1. **The stand-in answers per agent.** `modelstub -agents DIR` reads a
   directory of agent scripts at each request: the first whose `system`
   expression matches the request's system prompt (the agent's own first
   line, stable and distinct per agent) answers it. Its turn is the
   number of model turns the request's own messages hold, so each session
   follows its script whatever another session does at the same time, and
   the stand-in keeps no state between calls. Every id and line an answer
   names (the session, the objects, the lines the run computed) is read
   from the prompt by the script's expressions; a call may repeat per
   match (`each`) or depend on the prompt (`when`, `unless`). The
   walkthrough passes `-agents $WORK/model-agents`, which the story never
   writes (and clears at the start): its per-step `model-script.json` still
   wins while it exists, and a capture's request, which no agent script
   matches, still gets `model-answer.json`. A turn makes at most five tool calls
   and the stand-in answers an agent script's turn after a second
   (`-pace 1s`), as a model takes seconds: an access review of every
   principal in one instant turn had calls refused by the principal's
   rate limit (429) in the try-out.
2. **Which agents.** Scripted (`scripts/try-it/agents`), because their
   answer repeats only what the agent's code computed before the session
   or recommends nothing beyond a person's review: `risk` (keep, only on
   the risks the run itself found clear, citing nothing; the others are
   left for their owners), `access-roles`, `access-sod` and `access-review` (the kinds
   and lines computed), `integration-monitor` (investigate, with the line
   computed) and `count-plan` (every material listed as due, in order).
   Each content says it is the try-out's canned answer. Left out, their
   answer being the model's judgement on figures it reads with tools:
   `credit-score`, `bid-compare`, `collections`, `support-diagnose`,
   `savings`, `control-monitor` (its `no_exception` would claim the audit
   trail was checked), `plan`, `replenish`, `demand-forecast`,
   `enablement-docs`.
3. **The runners.** Once the story has ended, `scripts/try-it.sh
   workspace` installs the scripts and starts one `erp agent serve` per
   scripted agent type (risk, access, integration, count), each kept by a
   process that mints its agent's pass from the development issuer as the
   story does and starts the runner again with a new pass 50 minutes after
   each start (before the hour's pass ends; the runner stops after its run
   in hand) and after it stopped by itself (an ended pass). Their ids and
   start times are recorded in `runners.pid`; `stop` stops exactly those
   processes, first, while the server still settles a run in hand. In live
   mode none is started and the guide says how an operator starts one by
   hand, at the real price. How an operator keeps a long-lived runner's
   pass current in a pilot stays the product owner's open question
   (S3 item 6).

Defaults taken (for the product owner's digest): the choice of agents in
2, the risk agent's "keep" on the risks the run found clear alone,
the 50-minute renewal, and
no runner in live mode.

## As built (the try-out's supplier invoice journey, 2026-12-30)

Written before the section below, which replaced the operator's command of
the journey with the button. For the first agent journey (docs/demo-script.md,
Journey 1) the try-out's story runs it once, on an invoice held on its
price, and leaves its recommendation open; the try-out prints the
operator's command (`erp agent invoices`) for the invoice a person captures
live. The stand-in answers that run from `scripts/try-it/agents/invoices.json`,
which repeats the hold's reason, recommends `other` and says it is canned;
no runner is started for it. In the try-out the agent's principal has
access to the pilot company alone, since it reviews every held invoice it
may read. Making it askable for one invoice, from the invoice's page, is a
slice of its own.

## As built (asking about one held supplier invoice, 2026-12-30)

Journey 1's last step, approved by the product owner's direction of
2026-12-25 (three journeys a person plays in the browser). No operation,
problem code or migration is added.

1. **One invoice, one session.** `invoices` is back on the allow-list
   with one required parameter, `invoice`, the id of a supplier invoice.
   Its run is `erp agent invoices -invoice ID` (`agent.ReviewOne`): that
   invoice alone, in the run's one session, so S3 item 1's reason for
   taking it off no longer holds. `erp agent invoices` without the flag
   reviews every held invoice, a session each, as before.
2. **What is refused.** The request answers 422
   `agents.invalid_parameters` with a field error on
   `parameters.invoice`: `unknown` (no such invoice, or one of a company
   the person may not act in, the two alike, so ids cannot be probed),
   `not_on_hold`, and `recommendation_open` (an agent's recommendation on
   it waits for a person). These are asked after the permissions (§2), so
   a person who may not read invoices learns nothing of one. The claim
   checks them again for the person who asked, and checks the parameters
   against the allow-list again: a run queued before the agent took a
   parameter, or without one, would otherwise be every held invoice. The
   agent itself looks once more before its session starts, and the run
   then fails with why (`agents.runner_failed`).
3. **The port.** `agents.HeldInvoices` answers an invoice's company and
   whether it is on hold; `internal/app` wires it to payables' published
   reads, so agents imports no other context.
4. **The button.** **Ask the agent** on a held invoice's page sends the
   form of **Ask an agent** with the invoice's id and leads to the run,
   whose page links the invoice and, once completed, the recommendation.
   It is shown to a person who holds `agents.run.request` and every read
   permission of the agent (`TestExceptionsReadsAreTheAPIs` holds the
   screen's list to `Requires()`), while the invoice is on hold and its
   recommendations were read (`agents.session.read`, which the run's page
   needs too) and none is open. The API decides each request; a refusal
   is said in one sentence, with the way back to the invoice.
5. **The try-out.** The accounts payable accountant's job in the story
   may ask for agents' runs, Alex asks about TY-7001, and the runner of
   the invoice exceptions agent serves it. After the story the try-out
   keeps a runner of that agent (`scripts/try-it/runners.sh`) beside the
   others; in live mode it is started only when it is named (the next section).

The posture is unchanged: the same request permission, the requester's
need of the agent's read permissions, one run of an agent queued or under
way per tenant, the daily number per person, the refusal while the AI is
off, and an agent that recommends while a person decides.

Defaults taken (for the product owner's digest): one run of this agent at
a time per tenant holds here too, so a second person asking about another
invoice meanwhile is told to wait; the button is hidden, not greyed, from
a person who may not ask; `recommendation_open` tells a person who may ask
about an invoice but not read agents' sessions that a recommendation on it
is open, and nothing more of it; on **Ask an agent** the invoice is given by its
id, as other documents are, since no list of held invoices to choose from
is served there.

## As built (2026-12-30: the collections agent answers in the try-out, and a person finds what it read)

Journey 3 of the demonstration (docs/demo-script.md): a collections
specialist asks the collections agent about a company's overdue customers
and follows the run to its answer and to what the answer rests on.

1. **The stand-in's scripts read what the tools returned.** A script's
   call takes values from the session's tool results (`read`: per name an
   expression, whose placeholders are matched as written), beside those of
   the prompt. So a canned answer states a figure the agent read, never one
   of the script's own, and the agent's check (every number is one a tool
   returned) holds. A turn's calls are built when the turn is played.
2. **Collections is scripted** (`scripts/try-it/agents/collections.json`),
   which revises item 2 of the try-out's runners (As built 2026-12-19) for this agent alone: it reads the worklist and the
   dunning runs, then each customer's open items and open cases, and
   recommends per customer with the worklist's overdue amount, oldest due
   date, dunning level and disputed amount, by one fixed rule: wait for the
   dispute where the run found every overdue item disputed, else a
   reminder with its draft. The content says that it is canned advice.
   `collections-agent` has its runner like the others.
3. **A live runner is started when it is asked for.** Live mode still
   starts no runner by itself. `TRY_IT_LIVE_RUNNERS` names the agents whose
   runners it starts, kept as the stand-in's are, no script installed: each
   run a person asks for is then a paid call, within the agent's monthly
   budget. This is for the person who starts the try-out to choose.
4. **From the answer to its sources.** A run's page leads from the
   recommendations to its session ("See what the agent read"), and a run a
   runner holds has the way to see where it stands now, as a queued one had.
   The session's page names the collections agent's reads in the workspace's
   words and links each to the page where its records are found, with the
   company, key date, customer and status the call asked for where that page
   has the filter, for a person who may open it (open items: the customer's
   account statement, from the start of the year before). The page shows the
   records as they are now and may show more than was read; the session's
   page says so. The
   words and the link come from the recorded call, never from the model's
   text; an id is parsed before it is put in an address. A read the
   workspace has no page for, and a call that failed, keep the operation's
   name alone. A recommendation on a business partner leads to the
   customer, or to the supplier for the savings agent's kinds.
5. **Who asks.** The story's accounts receivable accountant (Ruth) may ask
   agents for runs: her job already holds every read the agent makes.

Not built: no screen decides a recommendation that is neither on a
supplier invoice nor a count proposal (ADR-0072 As built S2e), though `decideRecommendation` takes any (its page shows it, and
the person acts on the customer's own screens).

Defaults taken (for the product owner's digest): the collections script's
one rule, the live runner by name alone, and the permission of the story's
Ruth.
