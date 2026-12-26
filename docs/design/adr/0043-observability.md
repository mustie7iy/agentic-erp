# ADR-0043: Observability

**Status:** accepted (2026-10-19)

## Context
01-requirements §1.3 asks for every request to be traceable and for metrics
on every API operation and every agent, and sets latency and availability
objectives. Cells already expose request counts and latency per operation,
backlog and lag gauges and traces with OTLP export
(`internal/platform/telemetry`), but nothing stores, alerts on or shows them,
the latency buckets miss two of the objectives' thresholds, no business or
agent metric exists, and nothing stops a metric from carrying a tenant id,
which would make a cell's series grow with its customers. T54 closes this.

## Decision
- **Stack.** Each cell runs its own Prometheus, Alertmanager and Grafana,
  self-hosted with the kube-prometheus-stack chart as a cell add-on
  (ADR-0035). Nothing leaves the cell's account but the alerts. Alert
  receivers are decided later; until then the routes end at a placeholder
  receiver. As built (T54d, `deploy/helm/addons/values/kube-prometheus-stack.yaml`):
  Prometheus is an HA pair keeping 15 days (45 GB at most) on 50 GiB gp3
  volumes encrypted with the cluster key, Alertmanager two clustered
  replicas; the add-on asks about 2.3 vCPU and 9.5 GiB of a cell. It
  scrapes every ServiceMonitor of the cell; the erp-cell chart's scrapes
  the server's admin `/metrics` over TLS verified against the
  environment's CA, and a NetworkPolicy admits the add-on's Prometheus to
  that port alone. Alertmanager's configuration is written by an
  ExternalSecret: the routes in the repository, every alert to
  `erp-alerts`, whose definition is the receivers list in
  `erp/<cell>/alertmanager-receivers` (seeded `- name: erp-alerts` and
  `- name: erp-heartbeat`, which notify no one; T54e). A cell
  bootstrapped before T54e adds `- name: erp-heartbeat` to that secret
  before it syncs the add-on: Alertmanager refuses a route to a receiver
  the list does not define. Grafana signs in through the operators' identity
  provider alone (OIDC, its client secret from `erp/<cell>/grafana-oidc`,
  roles from the provider's claims, strictly): no initial admin, no login
  form, no basic or anonymous access, no password in values. The add-on
  reads those two secrets through a SecretStore of its own as its own IRSA
  role (`monitoring`), which reads nothing else and which the platform's
  store and role cannot read.
- **Labels are bounded enumerations.** A metric's labels are only
  `context`, `operation`, `class`, `event`, `status`, `decision`, `kind`,
  `agent_kind`, `alias`, `currency` and the operational ones already there
  (`code`, `gauge`, `store`, `encryption`), each with a ceiling on its
  values. No tenant, company, principal or document id is ever a label:
  per-tenant figures stay in the database, where tenants' reports and the
  operators' tools read them under RLS (ADR-0003).
- **The catalog is enforced.** Every metric is registered through
  `telemetry.Metrics`, which records it. `Metrics.Check` holds them to the
  catalog: names and help pass promlint, every label name is in
  `telemetry.Labels`, and the worst case (every label at its ceiling,
  histograms with every bucket) stays under `telemetry.MaxSeries` (75,000
  series per process since batch 142). The cell's test runs it over every metric the
  server registers and checks that the operation, class and context
  enumerations fit their ceilings. It runs in the existing test suite, not
  as a CI job of its own.
- **Latency per class.** The request histogram has a bucket at every p95
  and p99 threshold of §1.3 (0.05, 0.15, 0.2, 0.4, 0.5, 1 and 3 s), so a
  latency SLO counts requests within its threshold exactly. Every public
  operation has a latency class: `read` (a GET of one resource), `list`
  (any other GET), `write` (any other method), or `approval` or `report` as
  `x-slo-class` declares in the contract. `erp_operation_info{operation,
  class}` exports the map, and the SLO rules join the histogram on it.

  | Class | Objective (§1.3) | p95 | p99 |
  |---|---|---|---|
  | read | Read a single resource | 50 ms | 150 ms |
  | list | List with filters (one page) | 150 ms | 400 ms |
  | write | Post a journal entry or invoice | 200 ms | 500 ms |
  | approval | Approval decision | 150 ms | 400 ms |
  | report | Trial balance | 1 s | 3 s |

- **Business events.** `erp_events_published_total{context,event}` counts
  each business event once, when the relay's batch is committed: a batch
  rolled back after publishing and relayed again counts once, matching the
  bus's de-duplication (ADR-0007).
- **Business gauges** (T54b) are read on scrape from the database, as the
  backlog gauges are, and aggregate across tenants, unlabelled: supplier
  invoices on hold, and entered over 7 days ago and still parked; payment
  runs proposed and not decided, and failed in the last 24 hours; bank
  files transmitted and not acknowledged (count and oldest age), and
  rejected in the last 24 hours; approval requests pending (count and
  oldest age); normal periods past their end and still open. Terminal
  states count over a day so a gauge falls once failures stop. The worker
  role reads them through column grants (000108), each from a partial
  index of the rows it watches (000109–000112). Bank-file gauges for T44's
  worker statuses and webhook delivery gauges (T50) follow those steps;
  `status` and `kind` are held at 4 values for the model call (T54c), so
  those gauges name labels of their own within the series ceiling.
- **Agent telemetry** (T54c). `agent_kind` is the agent's type
  (`autonomy.Types`), `untyped` for an agent whose profile names none it
  knows, or `none` for a person or service: never a principal id
  (`autonomy.Kinds`, read through `identity.AgentKind`). The model
  gateway counts each call once its ledger row commits:
  `erp_model_tokens_total{agent_kind,alias,kind}` (kind: input, output,
  cache_read, cache_write), `erp_model_cost_micro_total{agent_kind,currency}`
  in millionths of the currency, and
  `erp_model_call_duration_seconds{agent_kind,alias,status}` (succeeded,
  failed, refused; buckets from 0.5 s to 10 min). The cost series is a
  trend, a float that drifts: exact cost stays in the call ledger and
  `getAiUsage` (ADR-0036). Calls refused before the provider are not
  calls and are not counted.
  `erp_agent_proposals_decided_total{agent_kind,decision}` counts the
  approval requests an agent raised that a person approved, rejected, or
  approved after changing its object (`modified`), once the decision
  commits (`reqctx.OnCommit`, run by the unit of work after its commit);
  a withdrawn request is not decided. An owning context whose objects a
  person may change while their request waits says so by implementing
  `approvals.Modifier`; none does yet, because no such change exists
  today. The **override rate** is the share of agent-raised proposals
  that a person rejected, or modified before approving; approved
  unchanged is the only outcome that is not an override. T54e records it
  as:

  ```yaml
  - record: erp:agent_override_rate:ratio_rate1d
    expr: |
      sum by (agent_kind) (rate(erp_agent_proposals_decided_total{decision=~"rejected|modified"}[1d]))
      / sum by (agent_kind) (rate(erp_agent_proposals_decided_total[1d]))
  ```
- **SLOs and alerts** (T54e) are `deploy/helm/erp-cell/rules/erp.rules.yaml`,
  a plain rule file the chart ships as the `erp-slo` PrometheusRule and
  promtool checks and unit-tests (`erp.rules.test.yaml`) in
  `scripts/helm-checks.sh`, at the add-on's Prometheus version, pinned by
  SHA-256 in the deploy workflow. Availability is the share of 5xx and 429
  among requests that count (any other 4xx is the caller's and counts
  neither way); latency is, per class, the share of requests over the
  class's p95 threshold, a 5% budget. Both are recorded over 5m, 30m, 1h,
  2h, 6h, 1d and 3d, and alerted on the multi-window burn rates of the
  99.95% monthly budget: page at 14.4× (1h and 5m) or 6× (6h and 30m),
  ticket at 3× (1d and 2h) or 1× (3d and 6h). Symptom alerts cover what an
  SLO does not see: outbox lag over 5 minutes (page), projector lag over
  15 minutes (ticket: reports add unprojected entries), a partition horizon
  short for 12 hours (ticket) or, for audit, a month from failing
  readiness and, for the ledger, failing it (page; the
  server exports `erp_partition_horizon_audit_months` and
  `_ledger_years`, what readiness checks), a bank file unacknowledged a
  day (ticket), a failed payment run (ticket), a tampered audit chain (page
  at once), a gauge that cannot be read, no server scraped (page), and
  `ErpWatchdog`, the dead man's switch, always firing and routed every
  minute to `erp-heartbeat`, an outside service that pages when it stops
  hearing it (seeded like `erp-alerts` until the receivers are decided).
  Severity is a label (`page`, `ticket`, `heartbeat`); every alert
  goes to `erp-alerts` but `ErpWatchdog`, whose receivers decide how each is delivered.
  cmd/erp-server's `TestRulesUseCatalog` holds the rules to the catalog
  (`Metrics.Series`): only series the cell exports, labels they carry,
  and catalog labels in groupings and annotations.
  **Dashboards** (T54f) are code: plain Grafana JSON in
  `deploy/helm/erp-cell/dashboards/` (no generator), one ConfigMap each
  labelled `grafana_dashboard: "1"`, which the add-on's dashboards sidecar
  watches in every namespace and writes to files Grafana's file provider
  rereads (no reload API, so no admin). The cell overview (traffic, errors,
  latency per class, saturation as 429s and work waiting, outbox and
  projection lag), the SLOs and error budget (burn rates of the recorded
  ratios), one per context (ledger, payables, payments, procurement,
  identity) and agents (tokens, cost, latency, override rate). Each has
  the stable UID `erp-<file>` and names no datasource, so the default (the
  cell's Prometheus) serves it. cmd/erp-server's `TestDashboardsUseCatalog`
  parses every panel's PromQL with Prometheus' own parser (the version
  promtool is pinned at) and refuses a series the cell does not export or
  the rules do not record, a label the series does not carry or the
  catalog does not hold, and a value outside a closed list (contexts,
  classes, statuses, token kinds, decisions), so a panel cannot name a
  metric or label that does not exist.
- **Saturation of CPU and memory** (T54g) comes from the stack, not the
  server: the cell overview divides each container's CPU (cAdvisor's
  `container_cpu_usage_seconds_total`) by what it requested and its
  working set by its memory limit (kube-state-metrics'
  `kube_pod_container_resource_requests` and `_limits`), and counts its
  restarts. Only Kubernetes knows a container's requests and limits, so
  the server registers no process or Go runtime collectors (which would
  add series to every scrape and still not know the limit). The dashboard
  lint admits those five series by name with their Kubernetes labels
  (`namespace` closed to `erp`, `resource` to `cpu` and `memory`), and no
  other of the stack's.
- **Logs and traces** (T54g): logs to CloudWatch, kept 90 days; traces to
  X-Ray, 5% of requests sampled plus every request that failed. As built:
  - *Logs.* The `fluent-bit` add-on (chart 0.58.3, pinned by SHA-256 in
    `addons.txt`) runs on every node, tails every container's log and
    sends it, parsed (the server's JSON lines become fields, so a
    request's `tenant_id` and `principal_id` are searchable in Logs
    Insights), to `/erp/<cell>/containers` through the logs VPC endpoint.
    Terraform makes that group (`logs.tf`), keeps it `log_retention_days`
    (90) and encrypts it with the cluster key; Fluent Bit creates no group
    and sets no retention. It runs as its own IRSA role (`logging`), which
    may create and write that group's streams and nothing else. Chunks are
    buffered on the node's disk (1 GiB at most) while CloudWatch is
    unreachable. Its namespace is default deny (erp-cluster's `erp-logging`
    policy): no ingress, and egress to the cluster's DNS and to 443 in the
    VPC alone (the logs and STS endpoints, and the private API endpoint,
    which the kubernetes filter reads as `Kube_URL` from
    `cell.cluster_endpoint`, since the `kubernetes` Service's address is
    outside the VPC). erp-cluster takes `vpcCidr` (`cell.cidr`) for it.
  - *Traces.* The `opentelemetry-collector` add-on (chart 0.175.1, the
    contrib image) takes OTLP/HTTP from the cell's server alone (its
    NetworkPolicy, and the server's egress rule in erp-cell) and sends to
    X-Ray, through the X-Ray VPC endpoint, as its own IRSA role
    (`tracing`: `xray:PutTraceSegments` and `PutTelemetryRecords`, which
    take no narrower resource). The server records every request
    (erp-cell's `server.otlpEndpoint`, `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`)
    whatever the caller's `traceparent` says (its sampler always samples,
    so an unsampled flag cannot hide a failure; a caller's trace id is
    kept and only moves it in or out of the 5%), and marks a request's
    span failed on a 5xx or a panic; the collector's
    tail sampling keeps a trace whose id hashes into 5% (the choice head
    sampling at 5% would make) or any of whose spans failed. Tail sampling
    needs a trace's spans in one place, so the collector is one replica;
    a restart loses the traces it was holding, nothing else. X-Ray indexes
    `erp.operation`, and the exporter accepts the server's W3C trace ids
    (`skip_timestamp_validation`).
  - *Tenant ids stay in fields.* Neither add-on makes metrics of what it
    ships: Fluent Bit has no `log_to_metrics` filter and the collector no
    connector (spanmetrics), which `scripts/helm-checks.sh` refuses, so a
    tenant id in a log line or a span attribute never becomes a label.
  - The OTLP hop inside the cluster is plain HTTP: spans carry the
    operation, method, path and status, never a tenant, a principal or a
    payload, and the two NetworkPolicies bound who sends and receives.

## Steps
T54a conventions (this ADR, the catalog test, events published, the
buckets, `erp_operation_info`) · T54b business gauges · T54c agent
telemetry · T54d the stack add-on · T54e SLOs and burn-rate alerts with
promtool tests · T54f dashboards as code with PromQL lint · T54g logs and
traces, and CPU and memory saturation.

## Consequences
- A cell's monitoring keeps working when the cell is isolated and holds no
  other tenant's data; looking across cells means opening each cell's
  Grafana until a global view is needed.
- Operators cannot ask Prometheus which tenant is slow; they find it in the
  logs (tenant and principal on every request line) and traces, or in the
  database. That is the price of bounded series.
- Adding a label means adding it to `telemetry.Labels` with a ceiling,
  which the review of that change judges.
- The catalog's worst case is an estimate, not a measurement: it bounds
  what the code can produce, and the live series count is watched on the
  cell's Prometheus once T54d runs it.

## As built: the operation label's ceiling (batch 71)

- Batch 71's lanes together took the contracts to 525 operation values
  (503 operations of the API, 21 of the control plane and "unmatched"),
  past the `operation` label's ceiling of 512; `TestMetricsCatalog`
  (cmd/erp-server) caught it in the batch's integration, no lane alone
  having crossed it. Decided by default: the ceiling is 576, the
  smallest round step that holds the contracts and keeps the catalog's
  worst case under `MaxSeries` (640 does not: 50,587 series). Week 3
  was to add more operations than that left, so batch 72 decides the
  next step at once (below).

## As built: the operation label's ceiling and MaxSeries (batch 72)

- Decided by default (listed in batch 72's digest): the
  `operation` label's ceiling is 768 and `MaxSeries` 60,000, so the
  ceiling is not re-decided at every batch of week 3. The contracts hold
  538 operation values (516 operations of the API, 21 of the control
  plane and "unmatched"): 230 of headroom. The catalog's worst case at
  768, computed by `TestMetricsCatalog`'s `Check` and not estimated, is
  56,872 series, so 60,000 is the smallest multiple of 5,000 that holds
  it. Beyond 768 values, or past 75,000 series, the labels an
  operation's metrics carry are this ADR's to revisit, a cost question
  for the product owner.

## As built: the agent_kind label's ceiling (batch 74)

- Decided by default (listed in batch 74's digest): with the collections
  agent (T105b) the agent types and `none` and `untyped` come to 17
  values, over the ceiling of 16. The `agent_kind` ceiling is 20, which
  leaves 3 of headroom and adds 652 series for each value:
  the catalog's worst case is 59,480 series, still under `MaxSeries`
  (60,000). The next new agent type that takes `agent_kind` past 20, or
  the series past 60,000, is this ADR's to revisit.

## As built: the agent_kind label's ceiling (batch 75)

- Decided by default (listed in batch 75's digest): the week 3 agents
  (savings, control monitoring, risk, planning, enablement and
  integration; T105d to T105g, T109a, T110a) bring `autonomy.Kinds` to 23
  values (21 types, "untyped" and "none"), over the ceiling of 20. The
  `agent_kind` ceiling is the real count, 23, not a round number with
  headroom: the next agent type is one more line in `Types` and in this
  ceiling, caught by `TestMetricsCatalog` as every ceiling is. The
  catalog's worst case, computed by `TestMetricsCatalog`'s `Check`, is
  61,504 series, which `MaxSeries` 65,000 (the smallest multiple of 5,000
  that holds it) keeps, under the 75,000 above which the labels are a
  cost question for the product owner. The `operation` label holds 606
  values (584 operations of the API, 21 of the control plane and
  "unmatched") of its 768.

## As built: the agent_kind label's ceiling (S2e and S2l, batch 88; S2m, batch 89)

- The replenishment agent (`replenishment`, ADR-0072 As built S2l) and
  the count planning agent (`count_planning`, ADR-0072 As built S2e)
  bring `autonomy.Kinds` to 25 (23 types, "untyped" and "none"); the
  ceiling is the real count, 25, as batch 75 decided. The worst case
  `Check` computes stays under `MaxSeries` (65,000).
- The demand forecasting agent (`demand_forecast`, ADR-0072 As built
  S2m) brings `autonomy.Kinds` to 26 (24 types, "untyped" and "none");
  the ceiling is the real count, 26. The worst case `Check` computes
  stays under `MaxSeries` (65,000).
- The controlling agent (`controlling`, ADR-0050 §12 As built T56j1)
  brings `autonomy.Kinds` to 27 (25 types, "untyped" and "none"); the
  ceiling is the real count, 27. The worst case `Check` computes stays
  under `MaxSeries` (65,000).
- The receipt matching agent (`receipt_matching`, ADR-0063 As built
  V008, the assistant; product owner 2026-12-25: a new agent type)
  brings `autonomy.Kinds` to 28 (26 types, "untyped" and "none"); the
  ceiling is the real count, 28, as batch 75 decided: one more line in
  `Types` and in this ceiling, the consequence of the type the product
  owner asked for and no decision of its own. `MaxSeries` and the
  `operation` ceiling are not raised: `TestMetricsCatalog` holds the
  worst case `Check` computes under them as they stand.

## As built: the operation label's ceiling and MaxSeries (batch 110S)

- Decided by the product owner (2026-12-02), the cost question batch 72
  left to him: the `operation` label's ceiling is 832 and `MaxSeries`
  70,000. Main held 768 operation values, the whole ceiling; batch 110S
  (T84e, T78g, T78a2) brings the contracts to 772 (the operations of
  the API and the control plane, and "unmatched"), and with the batches
  in flight at least 778 by the coordinator's count. The catalog's worst
  case at 832, computed by `TestMetricsCatalog`'s `Check` and not
  estimated, is 67,415 series, which 70,000 (the smallest multiple of
  5,000 that holds it) keeps, under the 75,000 above which the labels
  are a cost question for the product owner. Beyond 832 values, or past
  70,000 series, this ADR is to be revisited again.

## As built: the operation label's ceiling and MaxSeries raised again (batch 142)

- Decided by the product owner (2026-12-21, "approved, raise the
  ceiling"): the `operation` label's ceiling is 896 and `MaxSeries`
  75,000. Batch 142 (V011, V015, V306, V078, V164, V165, V381, V432,
  V093, V105, V102) brings the contracts to 834 values (812 operations
  of the API, 21 of the control plane, and "unmatched"), past batch
  110S's 832. Each value of the label's ceiling is worth 49 series in the
  worst case (`erp_http_requests_total` by 32 codes, and the latency
  histogram's 14 buckets, +Inf, `_sum` and `_count`); the worst case
  `TestMetricsCatalog`'s `Check` computes, measured and not estimated, is
  67,575 series with the ceiling at 834 and 70,613 at 896, which 75,000
  holds (batch 110S's 67,415 at 832 plus 2 × 49 is 67,513: the other 62
  series are metrics added since). Above
  75,000 series the labels stay the product owner's cost question: past
  896 values, or past 75,000 series, this ADR is to be revisited again.
