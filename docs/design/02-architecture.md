# 2. Architecture

## 2.1 Style: a modular monolith built to split

The platform is one deployable Go service made of **bounded contexts** with
hard boundaries (ADR-0001). It starts as a single binary because a small team
ships faster with one build, one deploy and in-process calls; it is built so
any context can become its own service without rewriting it.

The boundary rules that make later extraction mechanical:

1. **A context owns its tables.** Each context has its own PostgreSQL schema.
   No context reads or writes another context's tables, and there are no
   foreign keys across schemas; references across contexts are by id.
2. **Contexts talk through two channels only:** a Go interface published by
   the owning context (synchronous queries and commands), and domain events
   published through the transactional outbox (asynchronous reactions).
3. **No shared mutable state** in memory between contexts.
4. Each context has the same internal layering (ports and adapters):

```
  api (HTTP handlers, generated from OpenAPI)
     │
  application (use cases, transactions, authorization, idempotency)
     │
  domain (entities, value objects, invariants, domain events — pure Go)
     │
  ports ─── adapters: postgres repository, outbox, external connectors
```

Extracting a context later means moving its package to a new binary,
replacing its in-process Go interface with a generated API client, and
pointing its schema at a separate database. Callers do not change.

## 2.2 Bounded contexts

| Context | Owns | Examples of what it publishes |
|---|---|---|
| **tenancy** | Tenants, legal entities (company codes), org units, regions | `LegalEntityCreated` |
| **identity** | Users, agents, roles, permissions, SoD rules, company access | `RoleAssigned`, `AccessRevoked` |
| **configuration** (schema `config`) | Configuration versions, change requests, evidence | `ConfigurationActivated` |
| **partner** | Business partners, roles (supplier, customer), addresses, bank accounts, tax ids | `SupplierApproved`, `CustomerApproved`, `BankAccountChanged` |
| **ledger** | Chart of accounts, fiscal calendars, periods, currencies, exchange rates, journal entries, open items, clearing, balances, balance carry-forward runs (ADR-0060) | `JournalEntryPosted`, `PeriodClosed`, `BalanceCarriedForward` |
| **procurement** | Requisitions, purchase orders, contracts, goods receipts, catalog items (ADR-0071) | `PurchaseOrderReleased`, `GoodsReceived` |
| **payables** | Supplier invoices, matching results, invoice holds; employees' expense reports, entered by an accountant or submitted by the employee and posted once as the employee's open item (T87a, V111, ADR-0074) | `SupplierInvoicePosted`, `InvoiceHeld`, `ExpenseReportChanged` |
| **receivables** (ADR-0063) | Customer invoices entered without a sales order, with their items and the output tax calculated for them (T75a), and posted as the customer's open items with their payment terms (T75b); entered and posted in process by sales for a billing document, which the invoice names as its source (T79b); incoming payments on a house bank's incoming payments clearing account applied to a customer's open items in full (T75c); credit memos and the aging read planned (T75d, T75e); debit memos (T75j); credit and debit memos reversed (T75k) | `CustomerInvoiceChanged`, `CustomerInvoicePosted`, `CustomerInvoiceReversed`, `IncomingPaymentApplied` |
| **collections** (ADR-0065, a leaf) | Dunning runs: per company and key date, one notice per customer proposing the open customer items overdue and the dunning level each would reach, from the ledger's customer open items (`ledger.OpenItems.Receivable`) and the company's dunning levels in the configuration, through the ports `OpenItems`, `Partners`, `LegalEntities` and `Settings`; nothing changes on the items (T76a); a run is confirmed once, which records each item's level and dunning date for the next run to read (T76b); the collection worklist, a company's customers with overdue items computed on read from the same open items and the recorded levels (T76c); dispute cases on customer open items, assigned to a person (names through the port `People`) and closed as accepted or rejected, posting nothing (T86a); a run leaves an item with an open case out and names it, and the worklist shows each customer's disputed amount (T86b) | `DunningRunChanged`, `DunningNoticeIssued`, `DisputeCaseChanged` |
| **credit** (ADR-0066, a leaf) | Customers' credit limits, one amount per customer and company in the company's currency, set and changed by people with the caller's version; the credit exposure, the customer's open items in the ledger (`ledger.OpenItems.Receivable`) as booked with credits netted, computed on read, and the check of an amount against the limit, which changes and blocks nothing; through the ports `OpenItems`, `Customers`, `Partners` and `LegalEntities` (T77a); the customer's confirmed sales orders not yet billed as the exposure's second part, read from sales through the port `OpenOrders`, and the check sales asks when it confirms an order, which holds the customer's limit row so that two orders are checked one after the other (T77b); a limit's validity and next review date, the limit used only on the company's days within its validity (the configuration's company day), and the worklist of limits due for review or expiring (T77c); a new limit, a raise or a change of the validity applied only once a controller other than the requester approves it through the approvals context, a lowering at once (T77d) | `CreditLimitChanged` |
| **grc** (ADR-0078, a leaf) | The tenant's control library: controls with a code, an objective, a process, an owner, a frequency and a nature, recorded, changed with the caller's version and retired once, none shipped; the results of testing a control, insert-only, recorded by people; the library read with each control's last test, computed on read; principals' names through the port `People`, in types of its own (T98a); a control's links to what enforces it (a permission, a segregation-of-duties rule, a configuration path), made and removed but never deleted, and its framework references, the tenant's free text; the control matrix, computed on read, which says for each link whether it still holds, through the ports `Access` (identity's permission catalog and rules) and `Settings` (the active configuration version) (T98b) | `ControlChanged` |
| **records** (ADR-0079, a leaf) | Retention rules per company and document kind in the configuration (`companies[].retention[]`, the tenant's or a country pack's period with its legal source, V493), and the retention status of a company's documents of a kind per fiscal year, computed on read from the ledger's fiscal years and the company's date, through the ports `LegalEntities`, `Settings` and `Calendar`; it stores nothing yet (T99a) | none |
| **processmining** (ADR-0080, a leaf) | Event logs of business processes computed on read: the purchase-to-pay log of a company and a period, a case per purchase order or per supplier document on no order, its activities from the audit trail by time and the kind of actor, through the ports `LegalEntities`, `Orders`, `Invoices`, `Payments` and `Trail`; and the process map of such a log, its activities, directly-follows pairs with their median times and most frequent variants, summed from every case (T103b); it stores nothing and has no schema (T103a) | none |
| **leases** (ADR-0073, a leaf) | Lease contracts a company enters as lessee: the lessor, a supplier usable in the company, the commencement date, the term in months, the payment amount in local currency, monthly, quarterly or yearly, in advance or in arrears, the annual discount rate as a decimal and the cost center, numbered from the company's `lease_contract` range, with the payment schedule written at creation, through the ports `LegalEntities`, `Lessors`, `Partners`, `CostCenters`, `Numbers`, `Calendar` and `Settings` (T88a); the schedule, one line per payment interval with the liability's interest and the right-of-use asset's straight-line depreciation in exact arithmetic, computed on read for a draft, and the contract activated once, posting the right-of-use asset against the lease liability through `ledger.Postings` with the account determination's `right_of_use_asset` and `lease_liability` (ports `Postings`, `Accounts`) and storing the schedule (T88b); the lease run per company and fiscal period, posting each active contract's stored lines due and not yet posted, interest against the liability and depreciation against accumulated depreciation on the contract's cost center, one run per period and each later than the last (T88c). The person makes every judgement; the system does the arithmetic | `LeaseContractChanged`, `LeaseRunPosted` |
| **materials** (ADR-0082) | The material master: materials, tenant-wide, each numbered from the `material` range of the company that creates it and unique in the tenant, with a description, a base unit of measure, a material type and a material group that do not change but for the description and group, and a status; extended to plants and their storage locations (tenancy's org units, plants shown per the companies a caller may act in) and given alternative units of measure with exact integer conversions; changed with `If-Match`, through the ports `LegalEntities` (tenancy's companies and org units), `Numbers`, `Calendar` and `Settings` (S1a); created `pending` and changed through material changes the process owner approves (port `Approvals`), with the materials of the same description listed as possible duplicates and refused unless confirmed, a block applied at once (S1b). Inventory, procurement and sales read it through its published API in later slices (ADR-0082 §2-§3) | `MaterialChanged`, `MaterialChangeChanged` |
| **inventory** (ADR-0082) | Goods movements of materials at the storage locations of plants posted as material documents, one movement type each (501 receipt without purchase order, 561 initial entry, 201 issue to a cost center, 551 scrapping, and 553 and 555 scrapping out of quality inspection and blocked stock (V354), 311 and 301 transfers between storage locations and between plants of a company), numbered from the company's `material_document` range and dated its day, each line in the material's base unit converted exactly; reversed once as a whole by a document of the reversal type; the stock per material, plant and storage location now or as at a day, never below zero, locked in one order by every posting (S1c); through the ports `Materials` (the materials context's published API), `LegalEntities`, `CostCenters`, `Numbers`, `Calendar` and `Settings`; materials valued per plant at a standard or moving price under a valuation class, every movement valued and posted through the ports `Postings` and `Accounts` by the account determination's accounts of its class, a price change revaluing the stock (S1d); physical inventory counts of each stock type, unrestricted, quality inspection or blocked (V356), their recounts (S2d2) and differences; a return to the supplier taking its goods out of the stock type it names (V377); the SAP cutover taking quality inspection and blocked stock over into those types (V358) | `MaterialDocumentPosted`, `MaterialPriceChanged`, `PhysicalInventoryRecountRequested` |
| **shipping** (ADR-0083, a leaf) | Outbound deliveries of a confirmed sales order's items of materials kept in stock, from one plant's storage location, numbered from the company's `outbound_delivery` range, taking at most what is open of each item, which sales holds on the order (`Endpoints.Ship`) so an order change is judged on it; their picking up to the delivery quantity and to what the location holds now (S2a); its goods issue once, the picked quantities a 601 material document posted through inventory's `IssueForDelivery` at the valuation's price against the class's cost of goods sold account, what the delivery held given back to the order and what it issued delivered by sales' `Endpoints.Issue` with its cost, which billing then bills and net revenue by profitability segment counts as cost of sales (S2b1, S2b2); the reversal of a goods issue not billed, a 602 through inventory's `ReverseForDelivery` at the value the 601 took and the order's delivery reversed by sales' `Endpoints.ReverseIssue` under the availability check's locks (S2b3); through the ports `Orders` and `Shipments` (sales), `Stock` (inventory), `Materials`, `Partners`, `LegalEntities`, `Numbers`, `Calendar` and `Settings` | `OutboundDeliveryChanged` |
| **sales** (ADR-0067) | Quotations to customers with their items, net of tax, open then accepted or rejected once (T78a); sales orders created from an accepted quotation or directly and confirmed once, each item with its ordered, delivered and billed quantities, read by other contexts through `sales.Orders` (T78b); delivery confirmations of a confirmed order's items, by a person, on a date, up to what is open, moving no stock and posting nothing, each item's deliveries read through `sales.Orders` (T78c); billing documents for an order's delivered quantities not yet billed, at the order's prices, the last document of an item taking the remainder of its net value, created without posting (T79a); a billing document posted once as one customer invoice entered and posted through receivables' published API in the same transaction, the invoice naming the document and the document the invoice and its entry, each item's posted billings read through `sales.Orders` (T79b); price records per company and item key, general or for one customer with validity dates, from which an item without a price takes the price valid on the document's date (T80a); the tenant's condition types and pricing procedure from the configuration (`pricing`), percentage discounts recorded as price records are, and each item's conditions with its net value after them (T80b); scale levels on a price or discount by quantity or value, an item taking the level it reaches (T80e); customer price groups in the configuration, a customer's group in its sales data per company, records for a group found after the customer's own and before the general one (T80f); the credit check at an order's confirmation, on its gross value in the company's currency, asked of credit through the port `Credit` that the composition root answers: an order over the customer's limit is confirmed with a credit block, takes no delivery and is released by a credit manager; `Endpoints.OpenOrders` gives credit the customer's confirmed orders not yet billed (T77b); returns orders for quantities of a posted billing document's items, with a reason, created under the sales order's row lock up to what was billed and confirmed once, moving no stock, posting nothing and counting neither in the credit exposure nor in the revenue contract (T85a); receipts of a confirmed returns order's quantities, by a person, on a date, up to what is still expected, moving no stock and posting nothing (T85b); credit memo requests against a posted billing document, for a returns order's received quantities at their billed amount or for an amount per item with a reason, held per billing item to its billed amount under the sales order's row lock and approved or rejected once (T85c); an approved request posted once as a customer credit memo entered and posted through receivables' published API in the same transaction, naming the billing document's invoice, its tax the share of what the invoice's item bore, each item's posted credits read through `sales.Orders` (T85d); order capture, a customer's purchase order from a direct upload (payables' upload through the port `Uploads`) read into a draft order through the model (`internal/capture`), the customer found through the partner context's `FindCustomers`, a person confirming it (T90a). A customer's orders blocked for credit checked again after an incoming payment by the context's consumer of receivables' `IncomingPaymentApplied` (the durable consumer `sales-credit-releases`, the context's inbox), the longest blocked first, each that fits within the limit lifted until one does not (V064, ADR-0066 As built V064). Posts nothing itself: billing posts through receivables | `QuotationChanged`, `SalesOrderChanged`, `SalesOrderDelivered`, `BillingDocumentChanged`, `BillingDocumentPosted`, `SalesPriceChanged`, `CustomerSalesDataChanged`, `SalesOrderCreditBlocked`, `SalesOrderCreditReleased`, `ReturnsOrderChanged`, `ReturnReceived`, `CreditMemoRequestChanged`, `CreditMemoRequestPosted`, `SalesOrderDeliveryReversed` |
| **revenue** (ADR-0068, a leaf) | Revenue contracts: the contract with a customer that one confirmed sales order in local currency stands for, its transaction price the order's net value without tax, with one performance obligation per order item; created once per order by the context's consumer of the sales context's `SalesOrderChanged` (the durable consumer `revenue-contracts`, the context's inbox) and on a person's request, through the ports `SalesOrders`, `Partners` and `LegalEntities` (T81a); a draft's obligations set by a person (timing, service period, stand-alone selling price) and the contract activated once, which allocates the transaction price in proportion to the stand-alone selling prices with shares that add up exactly (T81b); an active contract's recognition schedule computed on read from its obligations and the order's delivery confirmations, per fiscal period of the ledger's calendar (the ports `Calendar` and `Settings`; T81c); the recognition run per company and fiscal period, which brings each active contract to its cumulative position, revenue recognized less revenue billed, as one contract asset or one contract liability, posted through `ledger.Postings` with `source_context` `revenue` to every ledger the company keeps (the ports `Postings` and `Accounts`; T81d). The person makes every judgement; the system does the arithmetic | `RevenueContractChanged`, `RevenueRecognized` |
| **payments** | Payment proposals, payments, bank files, bank statements | `PaymentRunReleased` |
| **workflow** | Approval requests, steps, decisions | `ApprovalCompleted` |
| **audit** | Audit events (hash-chained) | — (consumes everything) |
| **integration** | Connectors, inbound/outbound messages, SAP extracts, migration runs | `MigrationRunCompleted` |
| **analytics** | Read models, semantic layer, saved reports, dataset contracts (ADR-0044) | — (consumes events) |
| **agents** | Agent sessions, tool calls, recommendations, costs | `RecommendationMade` |
| **assets** (ADR-0057, a leaf) | Asset classes' use (the classes and accounts are configuration), assets, movements, acquisitions, retirements, transfers, depreciation runs | `AssetChanged`, `AssetMovementPosted`, `DepreciationRunCompleted` |
| **closing** (ADR-0058, a leaf) | The close calendar (the close template and company weekends are configuration), period closes and their checklists, sign-offs, the variance report, accrual proposals, variance comments; year closes, their checklists, checks and sign-off locking the year (ADR-0060, T64m4-T64m6) | `PeriodCloseChanged`, `PeriodCloseSignedOff`, `AccrualProposed`, `AccrualProposalRejected`, `VarianceCommentChanged`, `YearCloseChanged`, `YearCloseSignedOff` |
| **consolidation** (ADR-0059, a leaf) | The consolidation groups and the group chart as configured (T68a: the group chart, the mapping and the groups are configuration, read through its ports); consolidation runs per group and period as the workflow `ConsolidationRun` and their translated balances (T68d, through the ports `Ledger` and `Runs`; the ledger's `ConsolidationReads`); a run's consolidated balance sheet and profit and loss from its stored rows (T68e); its intercompany differences and elimination entries (T68f); accepting differences by a person and finalizing runs on locked periods, superseding the period's previous final run, with `stale` by the periods' versions (T68g, the port `People`); the investment eliminated against each member's share capital and the acquisition figures its first final run freezes, for members the parent incorporated and holds whole, whose earlier results and reserve stay the group's (T68h, T68h2; trading partners are on the ledger's journal lines, T68b-T68c) | `ConsolidationRunChanged`, `IntercompanyDifferenceAccepted` |
| **einvoicing** (ADR-0061, a leaf) | E-invoice documents received from (and, from E3, sent through) the tenant's accredited provider, Evatra (po:2026-11-19), their statuses and the provider port; the connector is integration's (T65a: fetched on demand as the workflow `FetchEInvoices` through the port `workflows.EInvoices`, recorded `received` and acknowledged, read through the ports `Connectors`, `Companies` and `Runs`; the provider's stand-in its only adapter until E1 added Evatra's (login and token, received documents by each company's TIN, acknowledgement local only); T65b: fetched once per `ERP_EINVOICE_FETCH_INTERVAL` from every active connector as the workflow `ScheduledEInvoiceFetch`, a redelivery with other bytes recorded as the document's change, the original served as received; validation, entering and people's resolution planned, T65c-T65f) | `EInvoiceChanged` |

Later phases add `manufacturing`, `maintenance`,
`projects` and `hr` with the same rules; `receivables` is built from T75a
(ADR-0063), `collections` from T76a (ADR-0065), `credit` from T77a
(ADR-0066), `sales` from T78a (ADR-0067), `revenue` from T81a
(ADR-0068), `grc` from T98a (ADR-0078), `leases` from T88a
(ADR-0073), `materials` from S1a and `inventory` from S1c (ADR-0082).

Dependencies between contexts point one way (no cycles):

```mermaid
flowchart LR
  tenancy --> identity
  tenancy --> configuration
  identity --> configuration
  configuration --> partner
  configuration --> ledger
  partner --> procurement
  ledger --> procurement
  ledger --> payables
  procurement --> payables
  ledger --> receivables
  partner --> receivables
  ledger --> sales
  partner --> sales
  receivables --> sales
  ledger --> collections
  partner --> collections
  ledger --> credit
  partner --> credit
  sales --> revenue
  partner --> revenue
  ledger --> revenue
  sales -.events.-> revenue
  identity --> grc
  ledger --> records
  configuration --> grc
  ledger --> leases
  partner --> leases
  configuration --> leases
  tenancy --> materials
  configuration --> materials
  ledger -.calendar.-> materials
  materials -.opens requests.-> workflow
  workflow -.events.-> materials
  materials --> inventory
  tenancy --> inventory
  configuration --> inventory
  ledger -.cost centers, calendar, postings.-> inventory
  payables --> payments
  partner --> payments
  ledger --> payments
  workflow -.events.-> procurement
  workflow -.events.-> payables
  workflow -.events.-> payments
  workflow -.events.-> partner
  workflow -.events.-> configuration
  audit -.consumes all events.-> tenancy
  analytics -.consumes all events.-> ledger
```

Solid arrows are synchronous dependencies (the left context's published Go
interface is called by the right). Dotted arrows are event subscriptions.

## 2.3 Components

```mermaid
flowchart TB
  subgraph Clients
    UI[Web workspaces]
    CLI[CLI]
    AG[Claude agents]
    EXT[Partner systems / SAP connectors]
  end
  GW[API gateway<br/>TLS, rate limits, OIDC token validation]
  subgraph Platform service (Go, stateless, N replicas)
    API[HTTP API<br/>generated from OpenAPI]
    CTX[Bounded contexts<br/>application + domain]
    OUT[Outbox relay]
  end
  W[Workers<br/>Temporal workflows: payment runs, migrations, simulations]
  PG[(PostgreSQL<br/>schema per context<br/>RLS by tenant)]
  BUS[[Event bus<br/>NATS JetStream]]
  RM[(Read models<br/>Postgres replica, then columnar)]
  OBJ[(Object storage<br/>documents, bank files, extracts)]
  IDP[Tenant identity provider]
  KMS[KMS / Vault]

  UI & CLI & AG & EXT --> GW --> API --> CTX --> PG
  CTX --> OBJ
  CTX -- outbox rows --> PG
  OUT -- reads outbox --> PG
  OUT --> BUS
  BUS --> W & RM
  BUS --> AUD[Audit consumer] --> PG
  W --> API
  GW --> IDP
  CTX --> KMS
```

## 2.4 Data flow of a write

Posting a supplier invoice, as an example of every write:

1. Client sends `POST /v1/supplier-invoices/{id}:post` with an
   `Idempotency-Key` and `If-Match` (ETag).
2. Gateway validates the OIDC token; the API layer resolves tenant, actor,
   permissions and company access.
3. The application service opens **one database transaction** that:
   checks the idempotency key; loads the invoice with its version;
   runs domain rules (three-way match, tolerances from active configuration);
   asks the ledger context (in-process interface, same transaction) to post
   the journal entry; writes the invoice state change; writes
   `SupplierInvoicePosted` and `JournalEntryPosted` to the outbox; writes the
   audit record; stores the idempotent response.
4. Commit. The relay publishes outbox rows to the bus; consumers update read
   models, analytics and notifications.

While contexts share one database, cross-context writes like step 3 run in
one transaction. When a context is extracted, that step becomes a saga with
compensations (ADR-0007); the domain events already exist for it.

## 2.5 Deployment

| Tier | Runs | Scales by |
|---|---|---|
| API gateway | Managed gateway or Envoy, in front of `erp-router` (verifies the token, forwards to the tenant's cell; ADR-0022) | Replicas |
| Platform service | Stateless Go containers on Kubernetes | Horizontal pod autoscaling |
| Workers | Temporal workers (same binary, worker mode) | Replicas per task queue |
| Database | PostgreSQL 17 primary + synchronous standby + read replicas | Vertical, partitions, then cells (05-scalability) |
| Event bus | NATS JetStream cluster | Streams per context, partitions by tenant |
| Object storage | S3-compatible | Managed |

A **cell** is one complete copy of this stack (service, workers, database,
bus) serving a set of tenants. Cells are the unit of horizontal scale and of
failure isolation; the global directory and `erp-router` map tenants to cells
(05-scalability, ADR-0022).

## 2.6 Cross-cutting concerns

| Concern | Decision |
|---|---|
| Identifiers | UUIDv7 for every entity, plus human document numbers from number ranges (ADR-0004) |
| Money | Integer minor units with currency code; three currencies on ledger lines (ADR-0005) |
| Ledger integrity | Append-only entries and lines; reversal instead of update; balances derived (ADR-0006) |
| Tenancy | `tenant_id` first column of every key; RLS; cells for scale (ADR-0003) |
| Events | Transactional outbox, CloudEvents, at-least-once with idempotent consumers (ADR-0007) |
| Concurrency | Optimistic locking (version column, ETag/If-Match) (ADR-0008) |
| Idempotency | `Idempotency-Key` on every non-safe request, stored per tenant (ADR-0008) |
| Time | `timestamptz` in UTC for instants; `date` for business dates; fiscal period resolved by calendar |
| Extensibility | Typed custom fields in `jsonb`, governed by configuration schemas (ADR-0009) |
| AuthN/AuthZ | OIDC tokens of the identity providers each tenant registers, which decide the token's tenant; multi-factor and session lifetime and idle timeout per tenant (ADR-0031); permissions, company access and SoD from the identity context (ADR-0010) |
| Audit | Hash-chained audit events per tenant, written in the same transaction (ADR-0011) |
| Transport | TLS on every connection, verified; production refuses plaintext at start; TLS 1.3 between services, 1.2+ to providers; service certificates (SPIFFE IDs) authorize hops, agent tokens are bound to client certificates; encryption at rest stated and checked at start (ADR-0033) |
| Long-running work | Temporal workflows exposed as API operations (ADR-0012) |

## 2.7 What to revisit as the system grows

| Trigger | Revisit |
|---|---|
| One context dominates load or release cadence | Extract it to its own service (rules in 2.1 make this mechanical) |
| Largest tenant exceeds one database's write capacity | Distribute that cell with Citus on `tenant_id` (keys already lead with it) |
| Read models lag or analytics queries hurt OLTP | Move analytics to the columnar store of ADR-0044: DuckDB in `erp-analytics` over per-tenant Parquet, fed by incremental extracts under RLS on the replica, not CDC |
| Cross-region tenants | Per-region cells with tenant pinning; no cross-region writes |
