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
  (S2).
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
