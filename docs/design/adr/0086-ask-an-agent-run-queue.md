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
count from 1 to 100, a list of codes, or a short text): `invoices`,
`credit-score`, `access-roles`, `access-sod`, `access-review`,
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
as `erp agent` does today. It is out of S1.

### 7. The screen (S4)

The web workspace's **Agent runs** and **Ask an agent** pages (batch 129,
ADR-0052 "As built: ask an agent") call the four operations of §1 and
nothing else: no polling, a queued run's page offers to show it again.
Reading the recommendation a run made waits for S2, which names it on the
run.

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

