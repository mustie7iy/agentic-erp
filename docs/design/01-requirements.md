# 1. Requirements

## 1.1 Purpose

A multi-tenant ERP platform that replaces SAP scope by scope. It is
**API-first**: every capability is exposed through a versioned, documented
API before any user interface, agent or integration uses it. Agents,
the web UI, the CLI, SAP connectors and partner integrations are all API
clients with no private back doors.

## 1.2 Functional scope

The data model and API are designed for the whole roadmap (see
`docs/capability-map.md`), and implemented in phase order.

| Phase | Contexts implemented | Foundation they rely on |
|---|---|---|
| 0–1 | Tenancy and organization, identity and access, configuration, business partners, general ledger, accounts payable, procurement, payments, workflow, audit, migration | All cross-cutting conventions in this design |
| 2 | Assets, banking, close, consolidation, controlling, tax, analytics | Ledger dimensions, fiscal calendar, currencies |
| 3+ | Sales, receivables, inventory, manufacturing, maintenance, projects, HR | Business partner roles, document pattern, item/material model |

## 1.3 Non-functional requirements

Targets are per environment unless stated. They drive the design choices in
[05-scalability.md](05-scalability.md) and are verified by the load and
resilience test suites before each phase goes live.

### Scale (design capacity, not launch volume)

| Dimension | Single largest tenant | Whole platform (one region) |
|---|---|---|
| Legal entities (company codes) | 500 | 50,000 |
| Named users | 20,000 | 500,000 |
| Concurrent active users | 3,000 | 50,000 |
| Journal lines per year | 500 million | 10 billion |
| Supplier invoices per year | 20 million | 400 million |
| Business partners | 5 million | 200 million |
| Online retention | 10 fiscal years | 10 fiscal years |
| API requests | 2,000/s sustained, 10,000/s peak | 50,000/s peak |

The architecture must reach these numbers by adding capacity
(nodes, partitions, cells), not by changing the architecture.

### Performance

| Operation | p95 | p99 |
|---|---|---|
| Read a single resource | 50 ms | 150 ms |
| List with filters (one page) | 150 ms | 400 ms |
| Post a journal entry or invoice (≤ 100 lines) | 200 ms | 500 ms |
| Approval decision | 150 ms | 400 ms |
| Trial balance for one company and period | 1 s | 3 s |
| Ledger reconciliation of two ledgers of one company and year, every page | 1 s | 3 s |
| Daily cash position of one company, 31 days (ADR-0051) | 2 s | 4 s |
| Liquidity forecast of one company over 100,000 open items, and its drill-down (ADR-0051, T53e4; product owner, 2026-11-04: computed on read, no stored flow table) | 3 s | 6 s |
| Group liquidity forecast across the caller's companies over 100,000 open items in total (ADR-0051 §9, T53e5; product owner, 2026-11-04) | 3 s | 6 s |
| AR aging of one company over 100,000 open customer items, every page (ADR-0063 §10, T75e; computed on read, no table; `TestReceivablesAgingBudget`), and as at a key date over 100,000 items half cleared after it (T75l, `TestReceivablesAgingOnKeyDateBudget`) | 3 s | 6 s |
| Collection worklist of one company over 100,000 open customer items, a page of 100 customers (ADR-0065 §9, T76c; computed on read, as the liquidity forecast; `TestCollectionWorklistBudget`: p95 1.2-1.5 s on a development machine under load, 2026-11-12) | 3 s | 6 s |
| Margin report of one company and fiscal year by profit center, every page (ADR-0075, T92b; computed on read from the ledger's balances; `TestMarginReportBudget`: 100 profit centers over 720,000 balances, p95 0.6-0.75 s on a development machine under load, 2026-11-12) | 3 s | 6 s |
| Net revenue by profitability segment of one company and fiscal year, a page of 100 segments (ADR-0075 §6, T92a; computed on read from the posted billing documents and credit memos; `TestProfitabilityReportBudget`: 100,000 billing documents of 200,000 items, 21,000 segments, p95 2.2 s on a development machine under load, 2026-11-15) | 3 s | 6 s |
| Contribution margin by profitability segment of one company and fiscal year, a page of 100 segments (ADR-0075 As built V157; computed on read from the segment balances and the queued lines; `TestSegmentMarginReportBudget`: 21,000 segments over 1,008,000 segment balances and the margin report's 360,000 period balances, p95 0.38 s on a development machine under load, 2026-12-20) | 3 s | 6 s |
| Margin report of one company by its account groups and margin levels (ADR-0075 As built V163; computed on read from the ledger's balances and the queued entries in one statement; `TestMarginLevelReportBudget`: 5,000 accounts in two groups over 360,000 period balances and 100 queued entries, p95 0.21 s on a development machine under load, 2026-12-21) | 3 s | 6 s |
| Margin report of one company by its account groups and margin levels compared with the year before or a plan (ADR-0075 As built V165; both years, or the year and the plan's sums per account, added up in one statement; `TestMarginLevelReportComparedBudget`: 5,000 accounts over 360,000 period balances and 100 queued entries, compared with the year before, p95 0.21 s on a development machine under load, 2026-12-21) | 3 s | 6 s |
| Margin levels by profitability segment, one page (ADR-0075 As built V164; computed on read from the segment balances, the ledger's balances and the queued entries in one statement; `TestSegmentMarginLevelReportBudget`: a page of 100 of 21,000 segments over 1,008,000 segment balances, 360,000 period balances and 100 queued entries, p95 2.34 s on a development machine under load, 2026-12-21) | 3 s | 6 s |
| Margin levels by profit center hierarchy node, one page (ADR-0075 As built V164; `TestHierarchyMarginLevelReportBudget`: a page of 100 of 111 nodes over 100 profit centers, 720,000 balances and 100 queued entries, p95 1.86 s on a development machine under load, 2026-12-21) | 3 s | 6 s |
| Event log of purchase to pay of one company and a month of 4,000 orders, a page of up to 500 cases with their events (ADR-0080, T103a; computed on read, `x-snapshot`; `TestEventLogBudget`: p95 0.1-0.28 s over two runs on a development machine under load 40, 2026-11-16) | 3 s | 6 s |
| Process map of purchase to pay of one company and a month of 4,000 orders, every case (ADR-0080, T103b; computed on read from the event log; `TestProcessMapBudget`: median 0.94 s, p95 1.7 s on a development machine under load, 2026-11-16) | 3 s | 6 s |
| Asset history sheet of one company, ledger and fiscal year (ADR-0057) | 1 s | 3 s |
| Depreciation run preview over 100,000 assets of one company and ledger, every page (ADR-0057) | 1 s | 3 s |
| Consolidated statement of one run, every page (ADR-0059, T68e; `TestConsolidatedStatementBudget`: a run of 100 companies, 200,000 translated rows, on a group chart of 5,000 accounts, p95 0.2-0.3 s on a development machine, 2026-11-08; with T68f's eliminations 0.12-0.34 s, 2026-11-09; with T68g's `stale`, 0.23-0.42 s, 2026-11-09) | 1 s | 3 s |
| Balance carry-forward of one company and ledger, chained, 5,000 accounts in 3 currencies (ADR-0060 §13) | 3 s | 6 s |
| Balance carry-forward of one company and ledger from every year, ten years of 5,000 accounts in 3 currencies (ADR-0060 §13) | 10 s | 20 s |
| Carry-forward balances, one page of 500 with the run's totals (ADR-0060 §13) | 150 ms | 400 ms |
| Payment proposal over 100,000 open items | async, < 60 s | < 120 s |
| Depreciation run over 100,000 assets of one company and ledger (ADR-0057) | async, < 120 s | < 240 s |
| Consolidation run of a group of 100 companies, each with 1,000 accounts and 1,000 trading partner balances (ADR-0059, T68d; `TestConsolidationRunBudget`, 13-14 s on a development machine, 2026-11-05; with T68f's matching of 99 pairs, 16.9 s, 2026-11-09) | async, < 120 s | < 240 s |

### Availability and recovery

| Item | Target |
|---|---|
| Availability (production API) | 99.95% monthly |
| Recovery point objective (RPO) | ≤ 1 minute; 0 for posted financial data once synchronous replication is enabled |
| Recovery time objective (RTO) | ≤ 30 minutes for a region failure of a cell |
| Planned downtime for releases and schema changes | none (rolling deploys, online migrations) |

### Security and compliance

- Authentication through the tenant's identity provider (OIDC); MFA enforced by the IdP.
- Authorization on every request: permission, company access, segregation of duties.
- Tenant isolation enforced in the database (row-level security), not only in code.
- Encryption in transit (TLS 1.2+) and at rest; field-level encryption for bank accounts and national identifiers.
- Append-only financial records: corrections by reversal, never by update or delete.
- Tamper-evident audit trail for every business and configuration action.
- SOX: segregation of duties, approval evidence, change management for configuration.
- GDPR: personal-data inventory, blocking, erasure where retention rules allow, data residency per tenant.

### Operability

- Every request traceable end to end (trace id, tenant, actor).
- Metrics for every API operation and every agent (latency, errors, tokens, cost).
- Zero-downtime deployments and backward-compatible schema migrations.

## 1.4 Constraints

| Constraint | Source |
|---|---|
| Go for all services; no scripting languages in the platform | Product owner |
| PostgreSQL as the system of record | Phase 1 plan, ADR-0002 |
| API-first: contract approved before implementation | Product owner |
| No major re-architecture to reach the scale targets | Product owner |
| SAP remains read-only during migration | Migration strategy |

## Assumptions to confirm

These shape the data model. Each needs a yes or a correction in review.

1. **Multi-tenant SaaS.** One platform serves many client enterprises
   (tenants); each tenant has many legal entities. A tenant can also be
   given a dedicated cell (its own database cluster) for regulatory or size
   reasons, using the same schema. *If deployments will always be one
   enterprise per installation, tenancy stays in the model but is simpler to operate.*
2. **Calendar of legal requirements.** Gapless document numbering is
   required per legal entity and fiscal year for some document types
   (invoices in several EU countries); other numbers may have gaps.
3. **Currencies.** Three amounts per journal line, as in SAP ACDOCA:
   transaction (document) currency, company (local) currency and group
   currency.
4. **Fiscal calendars.** Up to 16 posting periods per fiscal year (12 plus
   4 special periods), non-calendar fiscal years allowed.
5. **Retention.** 10 years online, then archive; legal holds override.
6. **Regions.** Data residency by region (e.g. EU, US); a tenant's data stays
   in its home region.
