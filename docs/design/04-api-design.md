# 4. API design

The API is the product. The web UI, agents, CLI, SAP connectors and partner
integrations are all clients of the same public API; there are no private
endpoints and no direct database access (ADR-0013). This document lists the
rules every endpoint follows. The contract itself is
[`api/openapi.yaml`](../../api/openapi.yaml); events are in
[`api/asyncapi.yaml`](../../api/asyncapi.yaml).

## 4.1 Contract first

1. A capability starts as a change to `api/openapi.yaml` (and
   `api/asyncapi.yaml` if it emits events), reviewed like code.
2. CI lints the spec and runs a breaking-change check against `main`.
3. Server interfaces, request/response types and the Go client are
   generated from the spec. Handlers implement the generated interfaces, so
   the code cannot drift from the contract.
4. Contract tests replay the examples in the spec against the running service.

Implementation starts only after the contract is approved
([06-engineering-process.md](06-engineering-process.md)).

## 4.2 Resources and URLs

| Rule | Example |
|---|---|
| Base path carries the major version | `https://{cell}.api.example.com/v1` |
| Collections are plural kebab-case nouns | `/v1/supplier-invoices` |
| Resources are addressed by UUID | `/v1/supplier-invoices/0192f3a4-...` |
| Child collections are nested only when the child cannot exist alone | `/v1/purchase-orders/{id}/items` |
| Human document numbers are a filter, not a path | `?document_number=5100000123` |
| Company scope is a filter or a field, never a path prefix | `?legal_entity_id=...` |
| JSON field names are `snake_case` | `posting_date`, `gross_amount` |

The tenant is never in the URL or body. It comes from the access token and is
set on the database session (ADR-0003); a client cannot address another
tenant's data by any URL.

## 4.3 Methods

Standard methods map to HTTP verbs. State transitions are **custom methods**
(AIP-136): `POST` to `{resource}:{verb}`. A document's state is never changed
by `PATCH`, so every transition has its own permission, validation, audit
record and event.

| Method | HTTP | Returns | Notes |
|---|---|---|---|
| List | `GET /v1/things` | 200, page | Filters, sort, cursor |
| Get | `GET /v1/things/{id}` | 200, resource, `ETag` | |
| Create | `POST /v1/things` | 201, resource, `Location`, `ETag` | `Idempotency-Key` required |
| Update | `PATCH /v1/things/{id}` | 200, resource, `ETag` | JSON Merge Patch; `If-Match` required; only drafts and master data |
| Custom | `POST /v1/things/{id}:release` | 200 resource, or 202 `Operation` | `If-Match` and `Idempotency-Key` required |
| Collection custom | `POST /v1/things:propose` | 202 `Operation` (or 200) | `Idempotency-Key` required; no `If-Match` (no single resource) |
| Delete | — | — | No hard deletes. Drafts are `:cancel`led, master data is `:block`ed |

Posted financial documents have no update method at all. Creating a journal
entry *is* posting it (`POST /v1/journal-entries`; there are no draft journal
entries). Corrections are custom methods that create new documents:
`journal-entries/{id}:reverse`, `supplier-invoices/{id}:reverse` (posts a
reversal entry). `supplier-invoices/{id}:cancel` applies only to invoices not
yet posted. A posting's fiscal period follows from its posting date (the
regular period it falls in); a request names a period only for a year-end
adjustment, a special period 13-16 on a manual entry, a parked one or the
API's reversal, dated in the year's last regular period (`fiscal_period`,
ADR-0060 §3). Such an adjustment carries a tax code only in a UAE company
and with the tax invoice or tax credit note its VAT rests on
(`tax_document`), whose date is its tax date (ADR-0060 As built, C10).

**Effective-dated assignments** (role assignments, role permissions, company
access, SoD rules) are created and then ended with `POST {id}:end`
(`{"valid_to": "..."}`); they are never updated or deleted. Bank accounts are
ended only through an approved partner change.

**Approvals** are decided in one place: `approval-requests/{id}:approve` and
`:reject`, by humans only. Objects that need approval (requisitions, change
requests, partner changes, high-value invoices) are `:submit`ted, and move on
when their approval request completes; they have no `:approve` method of their
own. Payment-run `:release` / `:reject` are the single SoD-checked human
release step, not a multi-step approval. A run above its company's
`release_dual_limit` is the one exception to a direct release (product
owner 2026-10-22, ADR-0038): a releaser first `:submit`s it, which opens a
`payment_run_release` approval request that a second person, neither the
proposer nor the releaser, approves; the approval moves nothing on, and
`:release` stays the release step, refused until the approval is there.
A rejected request rejects the run and frees its items (product owner
2026-10-25), so a new run is proposed; a withdrawn one leaves it proposed.
The requester, human or agent, may
`:cancel` its own pending request with a reason.

## 4.4 Representations

- Money is an object: `{"amount": "1080.00", "currency": "EUR"}`. The amount
  is a decimal **string** with exactly the currency's minor-unit digits, so no
  client parses money as floating point. The server stores minor units
  (ADR-0005) and rejects amounts with the wrong number of decimals.
- Quantities are decimal strings with a unit: `{"value": "12.5", "unit": "KG"}`.
- Instants are RFC 3339 UTC (`2026-10-09T14:03:11Z`); business dates are
  `YYYY-MM-DD`.
- Enumerations are lower-case strings and are **open**: clients must accept
  values they do not know, so adding a status is not a breaking change.
- Every resource has a uuid `id`, `created_at` and `created_by`. Mutable
  resources add `version`, `updated_at` and `updated_by`, and their ETag is
  `version`. Insert-only resources (journal entries, goods movements, match
  results, decisions) have no `version`; their ETag is a hash of the
  representation. Effective-dated assignments add `valid_from`, `valid_to`,
  `ended_at` and `ended_by`. Human keys (document numbers, configuration
  version numbers) are fields and filters, never the path.
- References to other resources are ids (`supplier_id`). `?expand=supplier`
  may embed a read-only copy for a fixed list of fields; expansion never
  crosses tenants or permissions. A caller without the permission to read
  what an expansion, or a name embedded beside an id, would copy gets the
  resource with the id alone, never a 403 for the whole resource
  (`authz.Expansions`, review:batch44).
- Custom fields (ADR-0009) appear under `extensions`, validated against the
  tenant's published schema for that resource.
- Sensitive values are never returned in full: bank accounts expose
  `account_last4` and `account_scheme` only, and for a Canadian account
  (scheme `ca`, T45d) the bank's `institution_number` and `transit_number`,
  which name the bank as a BIC does. A payment gives its supplier's bank
  account in those masked fields only to a caller who may read business
  partners (`partner.supplier.read`); any other caller gets
  `bank_account_id` alone (product owner 2026-11-02, T45e).

## 4.5 Lists, filters and pagination

- **Cursor pagination only:** `?page_size=50&page_token=...`; responses carry
  `next_page_token` (absent on the last page). `page_size` defaults to 50,
  maximum 500. Tokens are opaque, signed and encode the sort keys, so pages
  stay stable while rows are inserted, and every page is an index range scan
  whatever the table size (05-scalability). A token is signed with the
  listing's scope, its name and the filters' values as text, and refused
  under other filters. A filter goes into the scope as its value, never as
  a pointer, whose printed address the next request does not share;
  `internal/layout`'s `TestPageScopes` traces every scope given to the
  codec, refuses a formatted value that does not print as itself under its
  verb, and refuses a scope it cannot follow (an interface's method, a
  buffer, a function used as a value, a local written through its
  address); a function outside the module is followed into its string and
  byte arguments (batch 46, after `listHierarchies`'
  `is_standard`).
- No total counts by default. `?include=total_estimate` returns a planner
  estimate where it is cheap.
- Filters are named query parameters documented per resource
  (`status`, `legal_entity_id`, `supplier_id`, `posting_date_from`,
  `posting_date_to`). Each one is backed by an index that leads with
  `tenant_id`; filters without an index are not offered.
- Sorting is restricted to documented fields: `?order_by=posting_date desc`.
  List queries are planned for their arguments on every call (the keyset
  helper runs them as unnamed statements): a cached generic plan cannot
  drop the filters a request leaves out, and so reads the whole table on
  every page. The target is that each sort is backed by an index ending in
  the sort column and `id`, after the filters it serves; the journal entry
  list has one (migration 000055), and indexing the other lists' sorts is
  tracked.
- Bulk reads and exports (more than about 10,000 rows) use an export
  operation that writes a file to object storage, not deep pagination.
- **Pick lists** (ADR-0087): a form's lists are read through one
  operation, `GET /v1/lookups/{kind}` (`listLookupEntries`), which answers
  a kind's entries by `code` and `name` and nothing else of the records
  behind them, ordered by code, searched by the start of code or name
  (`q`) and paged as every list; a kind kept per company takes
  `legal_entity_id`, one kept per consolidation group `group_code`. It asks `lookup.code.read`, and `lookup.party.read`
  besides for a kind naming persons or trading partners; a kind's own
  read permission is neither needed nor enough. A resource's own list
  operation stays the read of the resource.

## 4.6 Errors

Errors use RFC 9457 Problem Details (`application/problem+json`):

```json
{
  "type": "https://errors.example.com/payables/duplicate-invoice",
  "title": "Duplicate supplier invoice",
  "status": 409,
  "code": "payables.duplicate_invoice",
  "detail": "Supplier S0001 already has invoice INV-2026/001 (5100000123).",
  "instance": "/v1/supplier-invoices",
  "trace_id": "4bf92f3577b34da6a3ce929d0e0e4736",
  "errors": [{"field": "supplier_reference", "code": "duplicate", "message": "..."}]
}
```

| Status | When |
|---|---|
| 400 | Malformed request, unknown field, wrong money precision |
| 401 | Missing or invalid token; or a sign-in to repeat, with the RFC 9470 challenge: multi-factor (`identity.mfa_required`) or a recent sign-in with a second factor (`identity.step_up_required`, §4.9) |
| 403 | No permission, no company access, or a segregation-of-duties conflict (`code` says which); `identity.step_up_unprovable` when the provider can prove no second factor for a step-up operation (§4.9) |
| 404 | Not found, **or** exists in another company the caller cannot see |
| 409 | Business rule conflict: wrong state for the transition, duplicate, period closed; with `Retry-After` (`request.in_progress`), a lock another request holds: retry with the same `Idempotency-Key` |
| 412 | `If-Match` does not match the current version |
| 422 | Validation failed (`errors[]` lists fields), or `Idempotency-Key` reused for a different request (§4.7) |
| 428 | `If-Match` or `Idempotency-Key` missing where required |
| 429 | Rate limit; `Retry-After` set |
| 503 | Dependency unavailable; safe to retry with the same `Idempotency-Key` |

`code` values are stable and documented; clients and agents branch on `code`,
never on `detail`. Database constraint violations are translated to these
codes by the repository layer; a raw database message never reaches a client.
A required text given as white space alone is 422 `request.validation_failed`
on its field, checked before the write, not the 409 of the column's check
(ADR-0013, as built).
A field error names a field of the request; on an action over a stored
document whose refusal is about what the document holds, not what the
request gives (a bodiless `:submit` or `:release`, a `PATCH` that leaves
the items as they are, a check of the document's company), it names the
document's own field as its `GET` returns it (`items[1].cost_center_id`,
`suppliers[1].supplier_id`, `legal_entity_id`), so the consumer keeps the
item or supplier refused and the reason in the field error's `code`
(ADR-0050's `locked_for_costs`, `not_valid_on_date`). A refusal of
something neither the request nor the document has as a field carries no
field error, and its `detail` says what is refused (ADR-0004 as built for
a missing number range). Decided by default in hnames (review:batch26):
dropping the document's field errors was tried and lost the locator and
the reason code. Kept by the product owner on 2026-11-16.
A refusal whose figures a client must show carries them as fields of the
problem, never only in `detail`: `payables.tax_mismatch` carries
`calculated_tax` (the tax stated, the tax its codes' rates give, and each
code's; ADR-0052 decision D3, T73e2), and `payables.match_outdated` carries
`match_issues` (the issues the match at posting finds that its basis did
not show, as `MatchIssue`s; T73e3), and `payables.credit_exceeds_invoice`
carries `credit_limit` (the invoice a credit names, its gross amount, the
amount posted credits naming it already credit and the amount refused;
product owner 2026-11-10, 03 §3.9).
Each operation lists the codes its handler can answer in `x-problem-codes`,
and the document lists those the request pipeline can answer on any
operation (authentication, authorization, rate limits, idempotency,
timeouts, the database's generic codes). Both are derived from the code
and checked to match it (`api`'s `TestProblemCodes`, ADR-0052 G7); `go
test ./api -run TestProblemCodes -update` rewrites them.

Every operation that posts can answer the account assignment refusals
(ADR-0050 §5, T56d): 422 `ledger.cost_center_required`,
`ledger.cost_center_invalid` and `ledger.profit_center_invalid` (the
reason is the field error's `code`, on `lines[i].cost_center_id` or
`lines[i].profit_center_id`), `ledger.profit_center_mismatch`,
and `ledger.segment_mismatch`. Manual and parked entries take the centers
on their lines (`cost_center_id`, `profit_center_id`, `segment_id`, T56d2);
journal lines show each with its code (`cost_center_code`...), parked lines
the ones entered; `GET /v1/journal-entries` filters by `cost_center_id`
and `profit_center_id`, and by `account_id` and `fiscal_period` (T73j2: a
trial balance's or a center balance's row drilled down to its entries). A center change that contradicts posted lines is
409: `ledger.cost_center_posted_after` (its validity would end on or before
a line's posting date), `ledger.cost_center_period_in_use` (the attributes
in force on a posted date would differ; a lock is compared with the lines
of its kind only), `ledger.profit_center_posted_after` and
`ledger.profit_center_period_in_use` (the same for a profit center and the
lines carrying it, T56d4) and `ledger.segment_in_use` (a posted profit
center's segment), at the request and again at the approval.

Manual, parked and template entry lines take a `trading_partner_id`
(T68b, ADR-0059 §4): the tenant's company on the other side of an
intercompany line, another legal entity of the tenant than the entry's
(422 `ledger.trading_partner_invalid` on `lines[i].trading_partner_id`,
the field error's `code` `own_company` or `unknown`). Journal and parked
lines show it as `trading_partner` (id, and company code and the
company's name as it is now only to a caller who may act in that company,
the id alone otherwise, product owner 2026-11-05; the names are added
after a journal entry's ETag is taken, so neither renaming a company nor
who reads changes an entry's ETag); a consolidation run's translated
balances name their trading partners the same way; `GET
/v1/journal-entries` filters by `trading_partner_id`, and
JournalEntryPosted's lines carry it. Every operation that posts can answer
the refusal, as the database's check of a line's own company maps to it.

A business partner takes a `group_company_id` (T68c, ADR-0059 §4) on
`createBusinessPartner` and in an `update` partner change (null unlinks
it; applied on approval): any legal entity of the tenant, else 422
`partner.group_company_unknown`. The partner shows it with `group_company`
(id, and company code and name as they are now only to a caller who may
act in that company, as a trading partner; the ETag is the partner's
version), and BusinessPartnerCreated and BusinessPartnerUpdated carry it.
The ledger derives each posted line's trading partner from it: a line
naming the partner takes the company, the entry's other lines take the one
all its partner lines share, and a line naming another than its partner's
is refused with 422 `ledger.trading_partner_conflict` on
`lines[i].trading_partner_id` (field error code `conflict`), which every
operation that posts can answer.

Requisition and purchase order items take `account_assignment` (`none` or
`cost_center`; left out: `cost_center` when a `cost_center_id` is given)
and `cost_center_id` (T56e): 422 `procurement.invalid_account_assignment`
when they disagree. Submitting a requisition, releasing an order (and
approving its release), and submitting or approving an order change that
adds items check them as their postings will, naming `items[i]`: on a
primary cost account the item names a cost center while cost center
accounting applies (422 `ledger.cost_center_required`, no default taken),
and the center is valid and unlocked (`ledger.cost_center_invalid`,
`ledger.profit_center_invalid`). A released item keeps its assignment (422
`procurement.invalid_change`). Supplier invoice items without an order take
`cost_center_id` and `profit_center_id`, checked at entry with the
account's default; an item on an order takes its order item's (422
`payables.assignment_from_order` for one of its own).

The actual reports by account assignment (ADR-0050 §7, T56f), `GET
/v1/cost-center-balances` and `GET /v1/profit-center-balances`
(`ledger.cost_center.read` and, as for every ledger amount,
`ledger.entry.read`; `x-slo-class: report`), give the period totals
of one legal entity, ledger (the leading one by default) and fiscal year,
per center, account, period and transaction currency, a profit center's
rows with its segment; profit and loss accounts only. They filter by
period range (`fiscal_period_from`, `fiscal_period_to`; a range ending
before it starts is 400 `request.invalid_parameter`), center, hierarchy
node (its centers and those below it under today's tree), segment and
account, and page like the trial balance. The figures are exact at the
read, as the trial balance's: projected balances plus the lines not yet
projected. A row's lines are the entries `GET /v1/journal-entries` lists
for its center (`cost_center_id`, `profit_center_id`) with the company,
ledger and year; the reports add no journal filter.

The balance carry-forward (ADR-0060 §5, §7, T64m2) is a run per ledger:
`POST /v1/balance-carry-forwards` (`ledger.carry_forward.run` with
`ledger.entry.read` as `x-also-permissions`, `x-agent: false`,
`Idempotency-Key`) takes a company, a fiscal year and optional
`ledger_ids` (default every kept ledger) and answers 201 with one run per
ledger in one body (`items`, the leading ledger first), all in one
transaction, so no single `Location` names them; each is read with `GET
/v1/balance-carry-forwards/{id}` (`ledger.entry.read`, ETag), which names
the company, ledger, retained earnings account and who ran it, with the
year's result and the rows' debit and credit totals per transaction
currency and, over every currency, in local and group currency. A run is never a journal entry; the trial balance is unchanged.
Every representation of a run (T64m3) carries `stale` and
`opened_since` (the periods of its years opened since it ran, or set up
later and opened), judged at the read, so its ETag is the
representation's rather than its version. `GET /v1/balance-carry-forwards`
lists runs (company, fiscal year, ledger, status; by `created_at` or
`fiscal_year`), each as `GET` shows it; `GET
/v1/balance-carry-forwards/{id}/balances` pages a run's rows by account
number, currency and kind, each with its account's number, name and type,
and carries the whole run's totals on every page, whatever `account_id`
filters.

Requests for quotation (ADR-0069, T82a) are the procurement context's.
`POST /v1/rfqs` (`procurement.rfq.manage`) creates a draft RFQ of a
company: the currency quotations are given in, the date they are due (422
`procurement.rfq_due_date_past` for a date before the company's date today
in its time zone, which the refusal names), items with a quantity and no
price, each material key once, and the suppliers invited, each once (422
`procurement.rfq_supplier_repeated`) and each one an order could be placed
with (422 `procurement.supplier_not_usable`, naming `supplier_ids[i]`).
`POST /v1/rfqs/{id}:publish` (`If-Match`) publishes it once, checked
again (409 `procurement.invalid_status` for one already published).
`GET /v1/rfqs` (`procurement.rfq.read`) lists the RFQs of the companies
the caller may act in, filtered by `legal_entity_id`, `supplier_id` (the
RFQs a supplier is invited to), `status` and `document_number`, each with
its company's code and name, its items with their accounts' numbers and
names, and its suppliers by id, number and name. `POST
/v1/rfqs/{id}/quotations` (`procurement.rfq.manage`, T82b) records an
invited supplier's quotation for a published RFQ: a price per RFQ item in
the RFQ's currency, the supplier's reference and the last day it is
valid; a supplier has one (409 `procurement.quotation_exists`), and it may
leave items out. `GET /v1/rfqs/{id}/quotations` (`procurement.rfq.read`)
lists them, each with its supplier by id, number and name, its prices
beside the RFQ items, its total, `complete` and `unquoted_item_nos`. `GET
/v1/rfqs/{id}/comparison` (`procurement.rfq.read`, T82c) compares them by
price on the company's date today (`as_of`), storing nothing: one row per
supplier invited, the complete quotations that are not expired ranked by
total (equal totals share a rank, in the order invited), then the
incomplete and the expired ones, then the suppliers that have not
answered; each price carries its amount and whether it is the lowest
quoted for its RFQ item, and the RFQ's items carry that lowest amount.
An item of a material also carries its last purchase price and its best
valid contract price in the company, each price its difference to them in
percent (T82i, ADR-0069 As built), shown only to a caller who may read
purchase orders and contracts respectively.
`POST /v1/rfqs/{id}:award` (`procurement.rfq.award`, `x-agent: false`,
`If-Match`; T82d) awards a published RFQ once to one of its quotations as
a whole (409 `procurement.invalid_status` for a second award): the
quotation must be the RFQ's (422 `procurement.quotation_not_of_rfq`),
complete (422 `procurement.quotation_incomplete`) and valid on the
company's date today (422 `procurement.quotation_expired`), each refusal
naming `quotation_id`; it need not be the lowest. The award creates a
draft contract with the quotation's supplier, as `POST /v1/contracts`
would: the RFQ's items at the quoted prices, the quotation's total as
target value, valid from `valid_from` to `valid_to`. The answer is the
RFQ, `awarded`, with `contract_id` and `contract_document_number`; the
contract shows `rfq_id` and `rfq_document_number`, the winning quotation
reads `awarded` and the RFQ's others `not_awarded`. The contract is
released with `contracts/{id}:release` as any other.
`POST /v1/rfqs/{id}:withdrawAward` (`procurement.rfq.award`, `x-agent:
false`, `If-Match`, a required `reason`; T82j) withdraws an awarded RFQ's
award while its document can be cancelled: a draft contract, or a
purchase order its own cancellation allows (nothing received, invoiced or
in transit; `procurement.order.create` too), is cancelled with it, and a
contract the buyer already cancelled is left as it is; an active,
terminated or expired contract or a closed order is 409
`procurement.award_not_withdrawable` naming it. The RFQ is `published`
again with its quotations `recorded`, awardable anew, a requisition it
came from `in_sourcing` again, and the award kept in its
`withdrawn_awards`.

Scheduling agreements (ADR-0070, T83a) are contracts of their own kind.
`POST /v1/contracts` takes a `kind`, `contract` (the default) or
`scheduling_agreement` (422 `procurement.invalid_kind` for another); the
contract's representation carries it and `GET /v1/contracts` filters by
it. `POST /v1/contracts/{id}/schedule-lines`
(`procurement.contract.manage`) enters a line of an active scheduling
agreement's delivery schedule under the contract's row lock: a quantity
of one of its items, in that item's unit, due on a date within its
validity; a contract of the kind `contract` takes none (409
`procurement.not_a_scheduling_agreement`). `GET
/v1/contracts/{id}/schedule-lines` (`procurement.contract.read`) lists
the schedule by delivery date, filtered by `contract_item_no`, `line_no`
and `status`, each line with the agreement's number, the item's material
key and description, its price and the line's value. `POST
/v1/contracts/{id}/schedule-lines/{line_no}:callOff`
(`procurement.order.create`, `If-Match`; T83b) calls a line off once: it
creates a draft purchase order against the agreement through the
order's own path, for the line's quantity at the agreement's price, due
on the line's date, and answers the line naming the order (409
`procurement.schedule_line_called_off` for a second call-off). The order
is released, received and invoiced as any order.

Internal orders (ADR-0064 §1, T60a) are the controlling context's.
`POST /v1/internal-orders` (`controlling.order.write`, `x-agent: false`)
creates an order of a company in status `created`: its code is unique in
the company (409 `controlling.internal_order_exists`) and its responsible
cost center an active one of the company (422
`controlling.internal_order_cost_center_invalid`, the field error's code
`unknown`, `not_in_company` or `not_active`). Since T60q an order may name
one of its company's internal order types (`order_type`; 422
`controlling.internal_order_type_unknown`), whose number range draws its
code or checks the code entered (422
`controlling.internal_order_code_invalid`, the field error's code
`required`, `internally_numbered`, `outside_range` or
`internally_numbered_range`, a code entered that an internally numbered
type's range can draw; 422
`config.no_number_range`, 409 `config.number_range_exhausted`); the list
filters by `order_type`. `POST
/v1/internal-orders/{id}:release` (`controlling.order.release`, an approval
permission, `x-agent: false`; `If-Match`) releases it for posting once (409
`controlling.internal_order_released`). `GET /v1/internal-orders`
(`controlling.order.read`) lists the orders of the companies the caller
may act in, filtered by `legal_entity_id`, `code`, `status` and
`responsible_cost_center_id`, each with its responsible cost center's
code. Costs are posted to a released order on a journal entry line (T60b,
ADR-0064 §2): `POST /v1/journal-entries` lines take `internal_order_id`
instead of a cost center, on a primary cost account (422
`ledger.internal_order_invalid` on `lines[i].internal_order_id`, the field
error's code `unknown`, `not_in_company`, `not_released`, `closed`,
`with_cost_center`, `not_a_cost_account` or
`cost_center_not_valid_on_date`); the line takes its profit center and
segment from the order's responsible cost center, and journal entry lines
show `internal_order_id` with `internal_order_code`. Parked entries and
entry templates refuse a line naming an order in this version (422
`ledger.internal_order_not_parkable`). `GET /v1/internal-order-balances`
(`controlling.order.read` and `ledger.entry.read`, `x-slo-class: report`)
gives one order's actual costs of a fiscal year per account (with its
number and name) and period, debit, credit and balance in the company's
currency, exact at the read, paged by a cursor over account number and
period, with the order's code and name and the whole selection's totals on
every page; an order that does not exist or of a company the caller may
not act in is 422 `request.reference_not_found`.

An order's budget (ADR-0064 §3, T60c) is a part of the order of its own:
`PATCH /v1/internal-orders/{id}/budget` (`controlling.order.budget` and
`ledger.entry.read`, `x-agent: false`) sets or replaces it, one overall
amount of zero or more in the company's currency (422
`controlling.order_budget_invalid` on `budget.currency` or
`budget.amount`), with `If-Match` naming the budget's version, `"0"` for an
order whose budget was never set (412 otherwise); audited with the amounts
before and after and published as `InternalOrderBudgetChanged`. `GET
/v1/internal-orders/{id}/budget` (`controlling.order.read` and
`ledger.entry.read`, `x-slo-class: report`) gives the budget, the actual
(the order's balance in the leading ledger over every fiscal year, exact
at the read), what remains (the budget less the actual, negative once
exceeded) and `exceeded`, with the order's code and name and the budget's
version as `ETag`. Exceeding a budget refuses no posting unless the
budget has an availability control (T60h): the `PATCH` also sets or
removes (null) `availability_control`, a warning and a refusal limit in
whole percent of the budget, and the read adds `consumed_percent` and
`availability` (`within`, `above_warning`, `above_refusal`). A posting
taking the order's consumption above the refusal limit is 422
`ledger.internal_order_invalid` with the reason `budget_exceeded`; one
above the warning limit is published as `InternalOrderBudgetWarned`. `POST
/v1/internal-orders/{id}/budget-changes` (same permissions) supplements or
returns the budget at its version (409 `controlling.order_budget_missing`
without one, 409 `controlling.order_budget_return_too_large` below the
actual), answering 201 with the change and the budget's new version as
`ETag`; `GET` on the same path lists every version since T60h. Since
T60o a supplement or return may name a `fiscal_year`, whose budget moves
with the overall one (409 `controlling.order_budget_annual_missing` for a
budget without annual budgets), each change carries its kind
(`original`, `supplement`, `return`) and the read gives each budget's
`original`, `supplements` and `returns`. Since T60r `POST
/v1/internal-orders/{id}/budget-transfers` (same permissions) transfers
an amount of the order's budget, overall or of a `fiscal_year`, to
another order of its company (`receiving_internal_order_id`, 422
`controlling.order_budget_invalid` otherwise) at the sending budget's
version: the sender is refused as a return is, the receiver gains as a
supplement does, both in one transaction; each gains a change of kind
`transfer_out` or `transfer_in` naming the transfer and the other order,
the answer (201) holds both, and the read gives `transfers_in` and
`transfers_out` beside the supplements and returns.

An order's settlement rule (ADR-0064 §3, T60d) is likewise a part of the
order: `PATCH /v1/internal-orders/{id}/settlement-rule`
(`controlling.order.write`, `x-agent: false`) sets or replaces its one
receiver, an active cost center of the order's company valid today, the
company's date in its time zone (422
`controlling.settlement_rule_receiver_invalid`, the field error's code
`unknown`, `not_in_company`, `not_active` or `not_valid_today`), with
`If-Match` naming the order's version, which moves with the rule (412
otherwise); audited with the receivers before and after. `GET
/v1/internal-orders/{id}/settlement-rule` (`controlling.order.read`) gives
the receiver's id and code with the order's code and name and the order's
version as `ETag`; an order without a rule is answered without a receiver.

An order is settled and closed by two custom methods (ADR-0064 §3, T60e;
`controlling.order.settle`, `x-agent: false`). `POST
/v1/internal-orders/{id}:settle` (also `ledger.entry.read`; `If-Match`
the order's version, which moves with its rule and not with a settlement)
names a `fiscal_year` and a regular `fiscal_period` (422
`ledger.no_fiscal_period`, 422 `controlling.period_not_regular`) and
moves the order's unsettled balance up to that period to its rule's
receiver in one journal entry dated the period's last day: per account
the order credited and the receiving cost center debited. It answers 200
with `settled` and, when an entry was posted, the `settlement` (period,
posting date, receiver with its code, amount with its currency, number
of accounts, the entry's id and number); with nothing unsettled it posts
nothing and `settled` is false, so the action may be repeated. Refused: an
order not released (409 `controlling.internal_order_not_released`) or
closed (409 `controlling.internal_order_closed`), without a rule (409
`controlling.settlement_rule_missing`), a period before the one it was
last settled up to (409 `controlling.settlement_period_before_last`), a receiver not valid on the
posting date (409 `controlling.settlement_receiver_not_valid`), and what
the ledger refuses of the entry (409 `ledger.period_not_open`, 422
`ledger.cost_center_invalid`, ...). Published as `InternalOrderSettled`.
`GET /v1/internal-orders/{id}/settlements` (`controlling.order.read` and
`ledger.entry.read`) pages them, latest first (`posting_date`), each with
its reversal when it has one. `POST
/v1/internal-orders/{id}/settlements/{settlement_id}:reverse` (T60i; the
same permissions, `If-Match` the order's version) reverses the order's
latest settlement in force through the ledger on its own posting date
(409 `controlling.settlement_not_latest`, 409
`controlling.settlement_reversed`, and the ledger's refusals such as 409
`ledger.period_not_open`), answering the settlement with its reversal's
entry, published as `InternalOrderSettlementReversed`; the ledger's own
`:reverse` of a settlement's entry names this path (409
`ledger.entry_owned_elsewhere`). `POST
/v1/internal-orders/{id}:close` (also `ledger.entry.read`; `If-Match`
the order's version) closes a
released order whose balance is zero on every account (409
`controlling.internal_order_not_settled` otherwise), once, published as
`InternalOrderChanged` (`closed`). A closed order takes no posting (422
`ledger.internal_order_invalid`, `closed`), and an entry that posted to
it is not reversed (409 `ledger.internal_order_closed`).

A company's orders are settled up to a period in one run (ADR-0064 As
built T60l). `POST /v1/internal-order-settlement-runs/preview`
(`controlling.order.read` and `ledger.entry.read`, `x-autonomy: read`,
paged by order code) shows what a run would select and, per order,
`settle` with its receiver and amount, `nothing_to_settle` or `refused`
with the problem; `POST /v1/internal-order-settlement-runs`
(`controlling.order.settle` and `ledger.entry.read`, `x-agent: false`)
answers 202 with the run's Operation (kind `controlling.settle`), one
run of a company queued or running at a time (409
`controlling.settlement_run_in_progress`). The run settles each order
through `:settle`'s work and records its outcome; `GET
/v1/internal-order-settlement-runs/{id}` counts them and `GET
.../{id}/orders` lists them with each settlement or refusal. A completed
run is reversed as a whole (As built T60n) with `POST
.../{id}:reverse` (`controlling.order.settle` and `ledger.entry.read`,
`x-agent: false`, `If-Match` the run's version), 202 with the
reversal's Operation (kind `controlling.reverse_settlement`, its
resource the run): each settlement through the single reversal's work,
an order it refuses reported; the run shows its `reversal` (`reversed`,
`partly_reversed`, `not_reversed`, with counts) and each order its
`reversal_outcome`. A run is reversed once (409
`controlling.settlement_run_reversed`).

Allocation cycles (ADR-0064 §5, T60f, T60g) are the controlling context's.
`POST /v1/allocation-cycles` (`controlling.allocation.write`, `x-agent:
false`) defines a cycle of a company: a `kind` (`distribution` or
`assessment`), one sender cost center and 1 to 100 receivers with
percentages (strings, up to two decimals) adding up to 100, and for an
assessment its `assessment_account_id`, an active account of the company
whose cost element is `secondary`; every field that cannot stand is named
in one 422 `controlling.allocation_cycle_invalid` (`kind` `unsupported`;
`assessment_account_id` `required`, `unknown`, `not_secondary`,
`not_active`, or `not_allowed` on a distribution; a center `unknown`,
`not_in_company`, `not_active`, `is_sender` or `duplicate`; a percentage
`invalid`; `receivers` `not_100`), and a code
used twice in the company is 409 `controlling.allocation_cycle_exists`.
`GET /v1/allocation-cycles` (`controlling.allocation.read`; filters
`legal_entity_id`, `code`, `kind`, `sender_cost_center_id`) and `GET
/v1/allocation-cycles/{id}` show a cycle with its centers' codes. `POST
/v1/allocation-cycles/{id}:run` (`controlling.allocation.run` and
`ledger.entry.read`, `x-agent: false`; `If-Match` the cycle's version)
names a `fiscal_year` and a regular `fiscal_period` and runs the cycle
for it, synchronously, in one journal entry dated the period's last day.
A distribution moves the sender's primary costs of the period to the
receivers on their original accounts, the shares adding up to each
account's cost to the minor unit; an assessment credits the sender with
the total of those costs and debits each receiver with its share, all on
the assessment account, the shares adding up to the total, and the
primary costs stay on the sender's accounts. It answers 200 with `posted` and, when an entry was posted,
the `run` (cycle code, name and kind, period, posting date, sender with
its code, amount with its currency, number of accounts, the entry's id
and number); a sender without costs posts nothing, `posted` is false and
no run is kept. A period already run is 409
`controlling.allocation_run_exists`; a period for which a cycle of the
same sender was run as an assessment is 409
`controlling.allocation_sender_assessed`, whichever cycle is run, since
its costs would be charged twice; a center not valid on the posting
date 409 `controlling.allocation_center_not_valid`; what the ledger
refuses of the entry is its own problem. Published as
`AllocationRunPosted`. `GET /v1/allocation-runs`
(`controlling.allocation.read` and `ledger.entry.read`; filters
`legal_entity_id`, `allocation_cycle_id`, `fiscal_year`, `fiscal_period`;
latest first by `posting_date`) and `GET /v1/allocation-runs/{id}` show
the runs.

Since T60j a cycle's receivers' shares are fixed percentages
(`share_basis` `fixed_percentages`, the default) or a statistical key
figure's values in the period run (`statistical_key_figure`, with
`statistical_key_figure_id`, a key figure of the company; the receivers
then name no percentage: `receivers[i].percentage` `not_allowed`, and on
fixed percentages `required`; `share_basis` `unsupported`;
`statistical_key_figure_id` `required`, `unknown`, `not_allowed`). A run
by key figure splits each amount by the receivers' values over their
total; a negative value refuses it (409
`controlling.allocation_key_figure_negative`), values adding up to
nothing too (409 `controlling.allocation_key_figure_missing`). Key
figures are defined with `POST /v1/statistical-key-figures`
(`controlling.key_figure.write`, `x-agent: false`; code unique per
company, 409 `controlling.statistical_key_figure_exists`; a unit of
measure of the reference data, 422
`controlling.statistical_key_figure_invalid`) and read with `GET
/v1/statistical-key-figures` (filters `legal_entity_id`, `code`; by
`code`) and `GET /v1/statistical-key-figures/{id}`
(`controlling.key_figure.read`). `POST
/v1/statistical-key-figures/{id}/postings` (`.write`, `x-agent: false`)
adds values for active cost centers of the company in a regular period
(422 `controlling.statistical_key_figure_posting_invalid` naming each
line); `GET /v1/statistical-key-figures/{id}/values` (`fiscal_year`,
`fiscal_period` required, `cost_center_id` optional) pages the period's
value per cost center, by its id, with the `total` of every page.

Since T60k an assessment may charge fixed amounts (`share_basis`
`fixed_amounts`, each receiver's `amount` in the company's currency:
`receivers[i].amount` `required`, `not_allowed`, `.currency` or
`.amount` `invalid`, `receivers` `too_large`; a distribution by fixed
amounts `share_basis` `not_allowed`): its run reads no costs and charges
the amounts (`account_count` 0). `POST /v1/allocation-runs/{id}:reverse`
(`controlling.allocation.run` and `ledger.entry.read`, `x-agent: false`,
`If-Match` the cycle's version) reverses a run's entry on its own date
(409 `ledger.period_not_open` when its period is closed; 409
`controlling.allocation_run_reversed` the second time); the run shows its
reversal, `GET /v1/allocation-runs` filters `reversed`, and the cycle may
run for the period again. Published as `AllocationRunReversed`.

Since T60s the receivers' shares may be their actual values of the
period run (`share_basis` `actual_values`, with `basis_account_ids`, 1
to 20 accounts of the company, each once, all primary cost or all
revenue accounts: `basis_account_ids` `required`, `not_allowed`,
`mixed`; `basis_account_ids[i]` `unknown`, `not_cost_or_revenue`,
`duplicate`). A run reads each receiver's value on the accounts in the
leading ledger (a cost's debit, a revenue's credit, counted positive)
before it posts and splits each amount by value over total; a negative
value refuses it (409 `controlling.allocation_actual_base_negative`),
values adding up to nothing too (409
`controlling.allocation_actual_base_zero`); the result's `base_values`
show the values used.

Since T60t a cycle may name further senders of its first segment
(`additional_sender_cost_center_ids`) and up to 19 further segments
(`segments`), each with its senders, receivers and share basis, checked
as the first and named by their path (`segments[i].receivers[j]...`);
a cost center sends in one segment, once (`sends_twice`), and a segment
by fixed amounts has one sender (`one_sender`). The cycle shows
`senders` and `segments`. A run takes the segments in order in one
entry; a later sender sends what the earlier segments left it. No
operation is added.

The margin report (ADR-0075, T92b) is computed on read: `GET
/v1/margin-report` (`controlling.margin.read` and `ledger.entry.read`,
`x-slo-class: report`) takes a `legal_entity_id`, a `fiscal_year` and a
range of periods and gives, per profit center by code, the revenue, the
cost of sales and the margin in the company's local currency, from the
leading ledger; the lines without a profit center are one last row,
`unassigned`; the `totals` are the company's and are on every page; rows
are cursor-paged. `cost_of_sales_accounts` are the numbers of the chart's
accounts the configuration names (`controlling.margin_report`), and
`cost_of_sales_named` is false when it names none for the chart, in which
case the cost of sales is zero. A legal entity the caller may not act in
is 422 `request.reference_not_found`.

Net revenue by profitability segment (ADR-0075 §6, T92a) is computed on
read too: `GET /v1/profitability-report` (`controlling.profitability.read`
and `sales.billing.read`, `x-slo-class: report`) takes a
`legal_entity_id`, a `fiscal_year`, a range of regular periods and
optionally a `customer_id`, and gives, per customer and item key (the
customer alone for items without one), the gross value billed, the
discounts, the credit memos and the net revenue in the company's local
currency, from the posted billing documents and credit memos; rows are by
the customer's number and cursor-paged, the `totals` on every page;
`includes_cost` is always false, and `foreign_currency_documents` counts
the documents in another currency, which are left out. A period number
that is no regular period is 422 `controlling.period_not_regular`.

Plan values (ADR-0050 §8, T56g) are the controlling context's.
`/v1/plan-categories` (`controlling.plan.read`, `.write`) are open or
locked by a person (`:lock`, `:unlock`: `controlling.plan.lock`, an
approval permission, `x-agent: false`). `POST /v1/plan-batches` (`x-agent:
false`; agents' drafts are T56j's) replaces the plan of a category,
company and fiscal year on the centers its lines name; every line is
checked first (422 `controlling.plan_batch_invalid`, naming
`lines[N].field`), and it is idempotent by `batch_key` beyond the
`Idempotency-Key`'s window: the key applied with the same lines answers the
batch as it was (`replayed`) and publishes nothing, with other lines 409
`controlling.plan_batch_reused`; a locked category is 409
`controlling.plan_category_locked`; a batch that would change a cost
center's plan in a period it is locked for planning in (`lock_plan`,
T56g2), by a line there or by replacing its current line there, is 422
`controlling.cost_center_plan_locked`, naming the lines. `POST
/v1/plan-categories/{id}:copy` (T93a; `controlling.plan.write`, `x-agent:
false`, `If-Match` the category's version) copies the category's current
plan of a `legal_entity_id` and `fiscal_year` into
`target_plan_category_id` as one plan batch of the target, each amount
multiplied by `percentage` (above 0, at most 1000, up to four decimals)
and rounded half away from zero; the answer is the batch with
`copied_from_plan_category_id`, its code and `copy_percentage`. A target
that has a plan of the company and year is 409
`controlling.plan_copy_target_planned` unless `replace` is true, which
replaces all of it; a locked target and a cost center locked for planning
refuse it as they refuse a batch, naming `source_lines[<plan line id>]`;
the target being the source, a wrong percentage, no plan to copy, more
than 50,000 lines and an amount that does not fit are 422
`controlling.plan_copy_invalid`. `GET /v1/plan-lines` lists the current
plan. `GET /v1/cost-center-plan-actual` (`controlling.plan.read` and
`ledger.entry.read`, `x-slo-class: report`) gives per cost center and
account, over a range of periods, the plan, the leading ledger's actual
exact at the read, the variance (actual less plan) and the variance in
percent of the plan as a decimal string with two decimals, computed
exactly and rounded half away from zero, absent on a zero plan; it pages
by a cursor over cost center and account. `GET
/v1/profit-center-plan-actual` (T56g3) is the same by profit center (a
profit center or a node of a profit center hierarchy), its actual as `GET
/v1/profit-center-balances` reads it: profit and loss accounts only, the
segments summed, paged by profit center and account. `GET
/v1/cost-center-plan-comparison` and `GET
/v1/profit-center-plan-comparison` (T93b; `controlling.plan.read` alone,
`x-slo-class: report`) compare two planning versions of one company and
fiscal year line by line, a version being a plan category's current plan
(`plan_category_id` and `compare_plan_category_id`): a row per center,
account and period with a line in either, each version's amount (zero
where it has none), the difference (the compared version's less the
first's), the difference in percent of the first's as plan against actual
computes its variance, and `missing_in` naming the version without a line;
the first page gives `totals`, per account and overall, of every row
selected. The filters are plan against actual's (periods, a center or a
node) and an account; the same category twice is 422
`controlling.plan_comparison_same_version`; an unknown category or a
company the caller cannot act in has no rows. Pages run by center,
account and period. A plan line may name no center (V169): `GET
/v1/account-plan-comparison` compares two versions' lines without a
center in the same shape, a row per account and period without a center
field, paged by account and period; the comparisons and plan against
actual by center leave such lines out. `POST /v1/plan-uploads` (V175)
loads a batch from a CSV file a planning tool or a spreadsheet wrote,
the accounts by number and the centers by code, in the cash memo
upload's format and limits; every wrong field of the file is named at
once as `rows[N].column` (422 `controlling.plan_upload_invalid`).

The report on asset purchase orders (ADR-0057 §6, As built B10; accounting
specialist B10, po:2026-11-10), `GET /v1/asset-order-expenses`
(`assets.asset.read`, `x-slo-class: report`), shows for a company and
fiscal year what invoices and credit memos expensed on the price
difference account for order items on an asset clearing account: per
order item the tax not recovered, the price difference and their sum, in
local currency, exact as recorded at posting, paged by order number and
item, with `totals` of every row on every page and `unattributed`, what
earlier postings whose order item and split were not recorded put on the
account (the net, with debits and credits apart: it includes the same
entries' other order items, so the debits bound the assets' share).
The report is history (product owner 2026-11-10, ADR-0057 As built B10
step 3): a document posted now puts an asset's order item's price
difference and tax not recovered on the item's asset clearing account,
as part of the asset's cost, and adds nothing here; nothing earlier is
reposted, and correcting it is a journal entry the accountants decide
from the report. What GR/IR clearings of an asset's order item put in
profit or loss before is a figure of its own, per row and in `totals`
(`gr_ir_cleared`), exact per order item; clearings made in a source
system before migration and manual entries cannot be attributed and are
not shown.

The asset history sheet (ADR-0057 §9, T57i), `GET /v1/asset-history-sheet`
(`assets.asset.read`, `x-slo-class: report`), reconciles a company's asset
values over one fiscal year in one ledger (the leading one by default):
opening cost, acquisitions, retirements, transfers and closing cost; the
same for accumulated depreciation, negative as the credit it is, as an
asset's `values` show it; opening and closing net book values; in local
currency, a movement counted in the fiscal year it was posted in. By class
(`group_by=class`, the default) every class comes in one answer; by asset
(`group_by=asset`) it pages by asset number. A row with neither a movement
in the year nor an opening value is left out. `totals` sums every row the
filters (`class`) select, on every page, and the closing values of a
company's classes equal the ledger's balances of their asset accounts. It
reads year totals the postings keep, so it is exact at the read. Every row
and the totals reconcile from opening to closing for cost and for
accumulated depreciation, and a net book value is cost plus accumulated
depreciation (IAS 16.73(d), (e); po:2026-11-09, B14); the impairment,
business combination and translation lines are not on it (ADR-0057, As
built, B14).

Tax registrations (ADR-0049 §10, T61g) are the tax filing context's,
read-only: the configuration sets them up. `GET /v1/tax-registrations`
(`tax.registration.read`) lists those covering a company the caller may
act in, as registrant or tax group member, each company named by its code
and the number by its last four characters, filtered by legal entity and
authority. `GET /v1/tax-registrations/{id}/periods` computes the
registration's filing periods, paged by start date, up to `start_date_to`
or the period under way on the registrant's date in its time zone, which
the answer names (`start_date_to`, `time_zone`); a registration the caller
does not see is 404.

A draft return (ADR-0049 §11, T61h) is computed on read, like the cash
position: `GET /v1/tax-registrations/{id}/draft-return?period_start=`
(`tax.return.read`) sums the unreported tax items of the registration's
companies into the boxes the country pack defines for its return type, in
the registrant's local currency, prior-period items shown apart, and `GET
/v1/tax-registrations/{id}/draft-return/items?period_start=&box=` lists a
selection box's items with what each adds, paged in tax date order.
Nothing is stored or claimed. A period not ended is 409
`tax.period_not_ended`, a date that starts no period 422 `tax.not_a_period`,
a return the adopted pack does not define 409 `tax.return_undefined`.

A return is prepared from the draft (ADR-0049 §11 As built, T61i): `POST
/v1/tax-registrations/{id}/returns` (`tax.return.prepare`, `kind` `original`
or `amendment`) stores the snapshot and claims its items, once the fiscal
periods of the tax period are closed (409 `tax.fiscal_period_open`) and,
for an original, every earlier period of the registration from its first
(the cutover) is filed (409 `tax.earlier_period_unfiled`, period order), and
opens a `tax_return` approval request decided by a holder of `tax_manager`
other than the preparer; `POST /v1/tax-returns/{id}:file` (`tax.return.file`,
If-Match) records the authority's confirmation and locks the fiscal periods;
`:withdraw` (`tax.return.prepare`) releases the items of a return not filed.
All are human-only (`x-agent: false`). `GET /v1/tax-returns/{id}` and `GET
/v1/tax-registrations/{id}/returns` (`tax.return.read`) read them. Events
`TaxReturnPrepared`, `TaxReturnApproved`, `TaxReturnFiled`,
`TaxReturnWithdrawn`, `TaxReturnRejected`.

## 4.7 Concurrency and idempotency

Per ADR-0008:

- `GET` returns `ETag: "<version>"`. `PATCH` and custom methods require
  `If-Match`; a mismatch is 412 and nothing changes.
- Every `POST` and `PATCH` requires `Idempotency-Key` (8–255 characters,
  a UUID is recommended). A repeat of the same request within 7 days
  returns the original status and body with `Idempotent-Replayed: true`; a
  different request is 422 `request.idempotency_key_reused`; a repeat while
  the first is still running is 409 with `Retry-After`. The same request
  is the same method, path (with its query) and body, sent as JSON
  (`application/json` or a `+json` type) both times or neither. A body
  sent as JSON is the same when it differs only in its objects' member order and
  insignificant whitespace (compared in a canonical form; strings,
  numbers and arrays as sent, so `1` and `1.0` differ); any other body,
  and JSON that names a key twice (case folded), is not UTF-8 or nests
  deeper than 32, byte for byte (ADR-0008, as built). The control plane's
  keys (§4.15) are compared the same way, by the same function.
- What is stored with the key: a success, and a business outcome (404,
  409, 410, 422), which a retry would meet again. An answer with
  `Retry-After` is never stored, whatever its status (409
  `request.in_progress` of a lock timeout, 429, 503): a retry with the same
  key runs, as `Retry-After` invites. Rejections of the request itself
  (400, 401, 403, 412, 413, 428) and 5xx are not stored either, so a
  corrected retry runs (ADR-0008, as built).
- Keys are scoped to tenant, so two tenants cannot collide.
- A `GET` marked `x-snapshot: true` reads as of one database state: its
  unit of work runs at `REPEATABLE READ` (read-only), so every statement
  sees what the first saw. A report computed from several contexts' reads
  needs it, such as the daily cash position (`getCashPosition`, ADR-0051
  §6), the cash actuals with their lines (`getCashActuals`,
  `listCashActualLines`, ADR-0051 §11, T53f2) and the forecast variance
  (`getLiquidityForecastVariance`, T53f3), and so does a report whose
  totals and page are separate statements (`getAssetHistorySheet`,
  ADR-0057), and a read whose figures come from several statements that
  must agree, such as an asset with its terms and values (`getAsset`;
  every such read of the assets context, ADR-0057 As built). The
  contract allows the mark on a `GET` and on a read carried in a `POST`
  for its body (`x-autonomy: read`, such as `previewDepreciationRun`),
  which runs read-write at that level for its idempotency record alone
  and so must write nothing else (no audit, no outbox); nowhere else
  (`api/spec.go`). A write that records such a report, as taking a
  snapshot of the liquidity forecast does (`takeCashSnapshot`, ADR-0051
  §6, T53f), reads it in a read-only `REPEATABLE READ` transaction of
  its own (`uow.Consistent`, on a small pool of its own, so a request
  never waits for a second connection of the pool it holds one of) and
  writes in its request's: run whole at `REPEATABLE READ`, the write
  would fail whenever another write of the tenant committed meanwhile.

## 4.8 Long-running operations

Requests that may exceed 5 seconds (payment proposals, migrations,
simulations, exports, period close) return **202** with an `Operation`
(ADR-0012):

```json
{"id": "...", "kind": "payments.propose", "status": "running",
 "progress": {"done": 41000, "total": 100000},
 "resource": "/v1/payment-runs/...", "error": null}
```

`progress.total` is null while unknown; counts are integers. The resource the
operation creates is visible immediately in an in-progress status (for
example a payment run in `proposing`).

`GET /v1/operations/{id}` polls; `POST /v1/operations/{id}:cancel` cancels
where the operation supports it; completion is also published as an event.

A succeeded, failed or cancelled operation is final. Cancelling one is
`409 platform.operation_not_cancellable`; a worker that tries to finish it
again gets the internal conflict `platform.operation_finished` (never
returned to a client) and changes nothing, so the
outcome is never overwritten and completion is published once; progress
reported late is ignored and never brings it back to `running`.

Cancellation stops the work where the operation can stop, not what is
already done. A payment-run release (`:release`, 202) posts one payment per
step: cancelling its operation keeps the payments already posted, writes no
bank file, and leaves the operation `cancelled` and the run `releasing`
(with nothing posted, a refused release returns the run to `proposed`). The
in-process releaser of a cell without a workflow engine keeps posting the
release it is on. The run is resumed with `:release` again, which starts a
new operation and posts only what is left; steps of the cancelled
operation still running then do nothing. While the run is releasing, an
invoice whose payment is not posted yet cannot be reversed
(`409 payables.invoice_in_payment_run`), so the resumed release never pays a
reversed invoice. A payment that can never post (an item reversed, or no
longer open, since the proposal) is dropped by the release rather than
failing it again on every resume: its supplier is excluded with
`item_reversed` or `item_not_open`, its items are freed and
`PaymentExcluded` is published. A resumed release likewise drops a payment
not posted whose supplier can no longer be paid as proposed (blocked, bank
details changed or held, or `bank_account_changed`), and leaves the posted
ones as they are (product owner 2026-11-16). A release that drops every
payment fails with `payments.nothing_to_pay` and returns the run to
`proposed`. A run has
at most one bank file.

A depreciation run (`POST /v1/depreciation-runs`, 202, ADR-0057 §7) stops at
its next step once its operation is cancelled: each step (the plan, a batch,
the finish) reads the operation first. A cancellation during the plan or a
batch returns at once (they read it without its lock, so `:cancel` never
waits for a long step); the step under way commits as a whole, and the
cancellation takes effect at the next step, which fails the run with
`assets.run_cancelled`. Its posted batches stay posted, the operation stays
`cancelled`, and the company and ledger are free for a new run of the
period, which posts what is left.

Deferred work acts as the person who asked for it, and refuses them once
they are no longer active (PO 2026-11-03, ADR-0012 As built): a step of a
migration run, a payment proposal or release, a simulation or a
depreciation run whose requester was blocked or deprovisioned since the
start fails its operation with 403 `identity.principal_blocked`, the code
their own requests get. What earlier steps posted stays posted; a
migration run goes back to `queued` and a run under release stays
`releasing` with its posted payments, for someone active to start or
resume.

## 4.9 Security

- OAuth 2.0 bearer tokens (OIDC) from the tenant's identity provider; the
  gateway validates signature, issuer and audience. Agents and services use
  client-credentials tokens tied to their `principal`.
- The identity provider a tenant registered decides a token's tenant
  (ADR-0031): the cell resolves the token's issuer and audience to the one
  active registration (as `erp_control`, cached 30 s) and the router to the
  directory's claim of them, whatever tenant a claim names; a registered
  tenant claim must name that tenant. An issuer no tenant registered is
  401 and never fetched; a registry or provider that cannot answer is 503
  `platform.identity_provider_unavailable` (keys) or `platform.unavailable`
  (registry). Issuers configured for every tenant (`ERP_OIDC_ISSUERS`) keep
  the tenant claim and are for development: production refuses them, and
  refuses to start without operator issuers or while an active tenant has
  no active identity provider; `erp-server register-provider` registers
  one without a running server, and a production import refuses a tenant
  without one.
- Where the tenant requires multi-factor authentication (its policy on
  the control plane), a person's token must prove it by the provider's
  `acr` or `amr` values; otherwise the answer is 401
  `identity.mfa_required` with the step-up challenge of RFC 9470
  (`WWW-Authenticate: Bearer error="insufficient_user_authentication",
  acr_values="…"`). Services and agents are not asked: the unit of work
  applies the rule once it knows the principal is a person.
- Operations marked `x-step-up: true` (granting a role, blocking a
  principal, changing the AI policy, binding a person to an identity
  provider or removing the binding; product owner 2026-12-15; and ending
  a role assignment or a company access, granting a permission to a role
  or ending one, creating or ending a segregation-of-duties rule; product
  owner 2026-12-17) need a
  recent sign-in with a second factor, whether or not the tenant requires
  multi-factor of every request (ADR-0031 As built). The token's
  `auth_time` must be within the deployment's step-up window
  (`ERP_STEP_UP_MAX_AGE`, 5 minutes unless set, 1 to 15 minutes), give or
  take two minutes of clock skew, and its `acr` or `amr` must be one of the
  provider's registered values. Otherwise the answer is 401
  `identity.step_up_required` with the RFC 9470 challenge
  (`WWW-Authenticate: Bearer error="insufficient_user_authentication",
  max_age="300"`, and `acr_values="…"` when the provider has acr values);
  a token without `auth_time`, or with one ahead of the clock beyond the
  skew, is refused alike. A provider registered with neither acr nor amr
  values cannot prove a second factor: 403 `identity.step_up_unprovable`,
  with no challenge, as signing in again would not help (development may
  let freshness alone pass, `ERP_STEP_UP_SECOND_FACTOR=optional`, which
  production refuses). The check runs in the authorizer after the
  permissions, so only a person who may perform the operation is asked to
  sign in again, and before the handler, so a refusal changes and audits
  nothing (the refusal is logged); a step-up operation is `x-agent: false`,
  which the contract's parser enforces, and agents and services are
  refused 403 `identity.agent_not_allowed`. The change's audit entry
  records the sign-in it was made on: `detail.authentication` holds
  `auth_time`, `acr` and `amr`. The web workspace answers the challenge by
  keeping the form, sending the person to sign in with its `max_age`, and
  drawing the form again filled in, not sent, on its own page (ADR-0052
  As built: step-up).
- Every operation in the spec declares its permission with
  `x-permission: payables.invoice.post`. The generated router refuses to start
  if a handler has no permission, and a test checks that every permission in
  the spec exists in `ref.permission`. An operation whose resource is read by
  whoever may read an entity (`GET /v1/schemas/{entity}`, ADR-0046) names a
  read permission per entity in `x-entity-permissions` instead. An operation
  that needs further permissions beside its own lists them in
  `x-also-permissions`, and the caller must hold each: the cost and profit
  center balance reports show ledger amounts, so they need the trial
  balance's `ledger.entry.read` beside `ledger.cost_center.read` (ADR-0050).
- Company access is checked on every read and write; resources outside the
  caller's companies are 404, not 403, so ids cannot be probed. A resource
  of no company that holds values of several (a change request's simulation
  and regression evidence, a regression suite's cases) shows each reader the
  values of their own companies alone, with counts over those, failing
  closed; a verdict over every company (the evidence's `passed`) is shown
  whole, as the request's status shows it anyway (03 §3.5).
- Segregation of duties is checked on transitions (for example, the user who
  created a payment run cannot release it).
- A document's journal entry is reversed through the document, never
  around it: `journal-entries/{id}:reverse` refuses a supplier invoice's
  entry (`409 ledger.entry_owned_elsewhere`, naming
  `supplier-invoices/{id}:reverse`), so `ledger.entry.post` cannot stand in
  for `payables.invoice.post`; a goods movement's WE entry is refused the
  same way, naming `goods-receipts/{id}:reverse` (a 102 posts its own
  entry, T33); an assets document's entry names its document's path
  (`asset-acquisitions/{id}:reverse`, `asset-retirements/{id}:reverse`
  (T57g), `asset-transfers/{id}:reverse` (T57h); a depreciation run's
  entries are never reversed one by one, ADR-0057 §4, T57d); an inventory
  material document's entry names `material-documents/{id}:reverse`, and a
  price change's names its material and says it is corrected by another
  price change on that material's valuation (ADR-0082,
  As built S1c). Entries of contexts with no reversal path yet are refused
  the same way, saying so.
- Approval decisions (`:approve`, `:reject` on approval requests) require a
  human principal; agent tokens are refused with `403 identity.agent_not_allowed`
  and the database enforces the same rule (ADR-0010).

## 4.10 Versioning and compatibility

Within `/v1`, only additive changes are allowed: new resources, new optional
fields, new optional parameters, new enum values, new error codes. Removing or
renaming anything, making a field required or changing a type needs `/v2`,
which runs side by side with `/v1` for at least 12 months (ADR-0041).

A deprecated operation says so in the contract: `deprecated: true`,
`x-deprecated-at`, `x-sunset` at least 365 days later and `externalDocs.url`
with its migration notes. Every answer to it carries `Deprecation`
(RFC 9745, `@<unix seconds>`), `Sunset` (RFC 8594) and
`Link: <notes>; rel="deprecation"`, built from the contract.

The breaking-change check in CI enforces this: oasdiff against main with
`--deprecation-days-stable=365`. An accepted break is listed in
`api/breaking-accepted.txt` under a comment naming its T-number and reason;
once the pilot partner consumes `/v1`, only operations marked
`x-stability-level: beta` may be listed.

## 4.11 Limits and quotas

| Limit | Default |
|---|---|
| Requests per tenant | 2,000/s sustained, burst 10,000 |
| Requests per principal | 50/s (agents configurable per profile) |
| Request body | 5 MB (documents are stored in object storage and read back through `GET .../document` and `.../content`; larger ones, up to 50 MB, go through `POST /v1/uploads`: a presigned `PUT` to the store, or a signed path on the API, which a client asks for with `via: api` whatever the store and which streams the bytes into the store, then `upload_id` in the consuming operation, ADR-0020) |
| Lines per document | 10,000 (larger loads use import operations) |
| `page_size` | 500 |

While quotas are on (the default), every response to an authenticated request,
and to a `PUT` on the API's own upload path once its URL's signature checks out
(charged to that URL's tenant alone, ADR-0020), carries `RateLimit-Limit`,
`RateLimit-Remaining` and `RateLimit-Reset` (set by `internal/platform/ratelimit`).
The contract states them once, in `info.description`, and declares them on no
response: declared on each response of every operation, they made the generated
client parse them everywhere, about 430,000 of `api/gen`'s lines, and doubled
the memory of a race build (product owner, 2026-10-26). `api/spec_test.go`
holds the single statement and `internal/app` holds that every response,
success, problem or 429, carries them. `Retry-After` stays declared on the
responses that set it.

## 4.12 Events

Every state change of a business document, and every change to master data
or access that other contexts or external systems consume (partners, bank
accounts, principals, roles, assignments, exchange rates), publishes a domain
event through the outbox (ADR-0007). Settings maintained only through
configuration (accounts, payment terms, number ranges, house banks, approval
policies, custom field schemas) change only by activating a configuration
version, so `ConfigurationActivated` covers them. Internal mechanics
(integration message delivery states, agent session bookkeeping) publish no
events. Drafts are private to their context, so a document's first
event is its submission or release, not its creation as a draft; individual
approval steps are recorded in the audit trail, and the request publishes
`ApprovalRequested` and `ApprovalCompleted`.
Events are CloudEvents 1.0 with `type` `com.example.erp.<context>.<event>.v1`
(for example `com.example.erp.payables.supplier_invoice_posted.v1`),
`subject` = resource id, and the extension attributes `tenantid`, `actorid`
and `traceid`. Payloads carry ids and the changed facts, not whole
aggregates. Delivery is at least once and ordered per resource; consumers
deduplicate on `id` through their inbox table.

Within a `.vN` an event changes only additively: no event type or field
removed, no type changed, no field newly required or no longer required.
A breaking change
publishes `.vN+1` beside `.vN` for 12 months. `cmd/eventcompat` checks this
against main in the breaking-change step (ADR-0041).

External subscribers receive events marked `x-webhook: true` through
webhooks signed per Standard Webhooks (HMAC-SHA256, a `whsec_` secret per
subscription, 24 h overlap on rotation), at most 20 subscriptions per tenant,
retried with backoff for 3 days, ordered per resource (ADR-0041, T50b–g).
`CashSnapshotTaken` is one (T53h): a treasury system that pulls is told of
each snapshot and reads it through the API (ADR-0051 §14).

Files an external system takes outside the API are published contracts
too, versioned beside it: the cash export schema
(`api/schemas/cash-export.v1.json`, T53h), JSON lines and CSV of the same
columns, changed only additively within v1; its golden files are
`internal/cash/testdata/cash-export.v1.*`.

## 4.13 Agents

Agents use the public API like any client. Agent tools are generated from the
OpenAPI operations (one tool per operation, with the operation's schema as the
tool input), so agents cannot do anything the API does not allow, and every
agent call carries the same permission, company and SoD checks and the same
audit record. Operations marked `x-agent: false` (approval decisions, user
and role administration) are never exposed as agent tools.

An agent host outside the platform reaches the same tools through `erp mcp`
(ADR-0081, T102a): the Model Context Protocol over standard input and output
with the agent's token, the tools those its autonomy level performs, each
call made by the API and recorded in the agent's session.

Agents reach models only through their cell's **model gateway**, a third
small contract, [`api/model.yaml`](../../api/model.yaml) (ADR-0036): the
provider's Messages API at `POST /v1/model/v1/messages`, so an agent's SDK
only changes its base URL. The request names a model alias, which the
gateway routes to a model with a recorded price; each call is one row of
the tenant's model call ledger (tokens, cost, never content) and adds to
the agent session it names (`Erp-Agent-Session`). It needs
`agents.model.invoke`, authenticates in a short transaction of its own and
writes the ledger in another after the call: no unit of work is held
while the model works. Each call is held against the agent's monthly
budget and the tenant's cap before it is forwarded, at all of
`max_tokens` and an estimate of its input, and settled at its cost
after: one that does not fit is 429 `agents.budget_exhausted`, with
`Retry-After` at the next month when the budget is spent, or of seconds
when calls in flight hold it. Each line's 80% and 100% are announced
once a month (`BudgetThresholdReached`); since the input is estimated, a
line may end its month past its cap by the estimate's error.
Before forwarding, the gateway redacts the call's text (system prompt,
messages, tool results): IBANs, card numbers and the tax identifiers of
the tenant's countries become `[IBAN]`, `[CARD]` and `[TAX_ID]`, and the
call records how many it replaced. Documents and images go only while the
tenant's AI policy lets them (422 `agents.documents_withheld`).

The tenant's **AI policy** (`getAiPolicy`, `updateAiPolicy`, human-only,
`agents.ai_policy.read` and `.manage`) decides where its aliases route,
which models they may route to, its monthly cap in USD and whether
documents may go to models. Its kill switch has two hands: `enabled`, the
tenant's administrators', and `suspended`, the platform's operators', which
wins: they suspend and resume it on the control plane (`suspendAi`,
`resumeAi` in `api/control.yaml`) with a reason the tenant's administrators
see and events and the audit trail leave out. While either is off, the gateway refuses every call with 403
`agents.ai_disabled`, and the unit of work refuses agents' API requests
with the same code, so an agent stopped mid-run cannot act on the answers
it already has. Each change is audited and published as `AiPolicyChanged`.
An agent acts within its autonomy level: 0 reads, 1 also performs the
operations marked `x-autonomy: propose`, 2 any write its permissions allow
(403 `identity.autonomy_insufficient` above it); every level performs the
operations marked `x-autonomy: read`, which change no business data.
`startAgentSession` answers with the agent's `autonomy_level`, and an agent
offers its model only the tools of that level (ADR-0036).
A person asks for a run of a recommending agent with `requestAgentRun`
(`agents.run.request`, `x-agent: false`; ADR-0086): an agent of the
allow-list, its plain parameters, and every permission the agent's tools
read with, else 403 `identity.permission_missing` naming them; 202 with
the run's Operation, which no process of the cell runs: an operator-run
runner claims it. A `company` must be one the person may act in, and the
one `invoice` of agent `invoices` on hold, of such a company and without
an open recommendation (422 `agents.invalid_parameters`). One run of an agent is queued or under way
at a time (409 `agents.run_in_progress`), a person asks for at most the
cell's daily number (429 `agents.run_limit_reached`), and none while the
tenant's AI is off. `getAgentRun` and `listAgentRuns` read runs;
`cancelAgentRun` cancels a queued run and its Operation, by the person who
asked, at its version; `cancelOperation` refuses an agent run's
Operation. The runner, with the agent's own token, claims a queued run of
its agent at its version (`claimAgentRun`, an agent of the run's agent's
type alone, S2), which checks again for the person who asked that they
are active, hold the permissions and may act in the company, and the
invoice as asking did, and ends the
run `refused` with why when not; it starts the agent's session for the
run (`startAgentSession` with `run_id`), whose end settles the run and
its Operation (`endAgentSession`), or fails a claimed run it could not
start (`failAgentRun`). The runner (`erp agent serve`, S3) holds a run
under a lease it renews (`renewAgentRun`, `lease_until`,
`ERP_AGENT_RUN_LEASE`); once the lease has passed, the agent that claimed
the run, or another agent of its type, fails it, claimed or running, as lost (`agents.runner_lost`), a
running run's session ended with it.
A proposal that a person takes up as it stands is a domain operation of
its own, as a change request or a draft is: the reconciliation agent
(ADR-0047, T49g) proposes for a bank statement line in its session
(`proposeBankStatementLine`, `x-autonomy: propose`), and a person accepts
or rejects it (`acceptBankStatementLineProposal`,
`rejectBankStatementLineProposal`, `x-agent: false`), and an agent proposes
a memo record of an expected receipt or payment (ADR-0051 §13, T53d:
`proposeMemoRecord`, `x-autonomy: propose`, counted nowhere until a person
takes it up with `acceptMemoRecordProposal` or turns it down with
`rejectMemoRecordProposal`, `x-agent: false`, as every other memo record
write is), and the close agent proposes a comment explaining a period
close's variance in its session, citing the journal entries the row's
figures are made of (ADR-0058 §10, T64i: `proposeVarianceComment`,
`x-autonomy: propose`; a person takes it up with
`acceptVarianceComment`, its text as it is or replaced, or turns it down
with `rejectVarianceComment`, `x-agent: false`), and it proposes an accrual
of an expense of a close's period resting on posted supplier invoices,
released purchase orders or posted journal entries (ADR-0058 §8, T64e:
`proposeAccrual`, `x-autonomy: propose`, with `ledger.entry.park` as
`x-also-permissions`), whose journal entry the closing context parks as
the agent's for a person to post, edit or cancel with the ledger's own
parked-entry operations (`postParkedJournalEntry`, `x-agent: false`) or
reject with `rejectAccrualProposal` (T64f, `x-agent: false`, which cancels
the entry under the ledger's owner rule), the proposal's status derived
from that entry.
The close agent (`erp agent close-accruals -close ID`, agent type `close`
on the alias `erp-close`, T64g) finds those accruals itself through read
tools and `proposeAccrual`, in one session per close, and
(`erp agent close-variances -close ID [-basis B]`, T64j) proposes the
comments that explain a close's flagged variance rows through read tools
and `proposeVarianceComment` (`x-autonomy: propose`), citing the entries
behind each, for a person to accept.
The forecast agent
(`erp agent cash-variance`, agent type `cash_forecast`) proposes a comment
explaining a row of a company's liquidity forecast variance in its
session, citing documents its attribution lists (ADR-0051 §13, T53i:
`proposeForecastVarianceComment`, `x-autonomy: propose`, each citation
checked against `listForecastVarianceDocuments` as the agent may see it; a
person takes it up, as it stands or in their own words, with
`acceptForecastVarianceCommentProposal` or turns it down with
`rejectForecastVarianceCommentProposal`, `x-agent: false`); free-text
advice is a recommendation.
The recommending agents of the breadth phase (ADR-0072) are all built to
one pattern (`internal/recommend`): reads of the contract and
`createRecommendation` are their only tools, each run leaves at most one
recommendation per object it was given, of a kind the agent lists for the
object's type, the amounts a recommendation states are ones a read of the
run returned, and nothing happens when a person accepts one: the person
acts through the normal operation. The credit scoring agent
(`erp agent credit-score -company CODE -customer ID`, agent type
`credit_scoring`, T105a) recommends on a customer's `credit_limit`
(`raise_limit`, `lower_limit`, `keep_limit`) or, for a customer without
one, on the `business_partner` (`set_limit`); setting and changing a limit
stay people's (`x-agent: false`, ADR-0066). The access agent
(`erp agent access-roles -role CODE -period FROM..TO`, agent type
`access`, T106a) recommends on a `role`: `remove_permissions`, naming the
permissions that only operations changing something need and in whose
audited contexts no holder has an audit event in the period, or `keep`;
a permission a read needs is listed as "use not recorded"; and
(`erp agent access-sod -role CODE [-add P,...]`, T106b) `sod_conflict`,
naming each segregation-of-duties rule the role's holders would break, as
identity's check at a grant computes it, or `no_conflict`; and
(`erp agent access-review -period FROM..TO`, T106c) one recommendation on
each active `principal` of an access review: `keep_roles`, `remove_roles`
naming the roles it never used, or `review`.
It holds `identity.access.read` and `audit.event.read` only where a
tenant's administrator granted them to its role, and identity writes stay
people's. The bid comparison agent (`erp agent bid-compare -rfq ID`,
agent type `bid_comparison`, T105c) recommends on an `rfq`: `award`, its
content's first line naming a quotation the comparison ranks, or
`no_award`; the award stays the buyer's (`x-agent: false`, ADR-0069 §7).
The regulatory agent (`erp agent regulatory-notice -file F`, agent type
`regulatory`, T107a) reads a notice a tax accountant gives it as text
against the configuration and recommends on the active
`config_version`: `change_needed`, naming the paths affected and when it
takes effect and quoting the notice character for character, or
`no_change`, each saying that a person must check the notice against its
source; it fetches nothing and proposes no change. From a recommendation
of its a person accepted, it drafts the change request
(`erp agent regulatory-draft -recommendation ID`, T107b) of the paths
named and no other, has the draft simulated (a preview of a `draft`,
recording no evidence) and recommends on the `change_request`:
`ready_to_submit` or `simulation_failed`; it never submits, withdraws
or activates it. The support agent (`erp agent support-ask QUESTION`,
agent type `support`, T108a) answers how to do something with a reply
only: it reads the contract through a local search of its operations
(`findOperations`: method, path, summary, description, permission,
problem codes) and the active configuration, and its reply names only
operations of the contract and cites settings as the active version
holds them; it has no tool that writes. Asked about a stuck document
(`erp agent support-diagnose -type KIND -id ID`, T108b) it recommends
on the document its `root_cause`, the class on the first line
(`configuration`, `master_data`, `missing_approval`, `closed_period`,
`permission`, `unknown`), citing the document's audit events by seq as
the API returned them; a refused posting of a supplier invoice is
audited on the invoice (outcome `refused`, the problem's code and
detail). From such a cause of the class `configuration` that a user
accepted (`erp agent support-fix -recommendation ID`, T108c) it drafts
the change request of one setting the cause cites, has the draft
simulated and recommends `ready_to_submit` or `simulation_failed` on the
`change_request`, as the regulatory agent drafts (`internal/changedraft`);
a person submits it. The collections agent
(`erp agent collections -company CODE [-key-date D]`, agent type
`collections`, T105b) recommends on each `business_partner` of a
company's collection worklist (the first 20, the largest overdue amount
first): `call`, `send_reminder`, `escalate`, `wait_for_dispute` or
`no_action`, starting with the customer's overdue amount as the worklist
returned it, a contact ending with a draft message; a customer whose
every overdue item has an open dispute case is never contacted; running
dunning and working a dispute case stay people's (`x-agent: false`), and
nothing sends a message to a customer.
The integration agent
(`erp agent integration-monitor`, agent type `integration`, T110a) finds
the failing webhook subscriptions, bank files and connectors before its
session and recommends on each (`check_endpoint`, `investigate`,
`redeliver`, `pause`, `retransmit`), its first line naming the failed
deliveries, the file's status or the failed migration run; pausing,
redelivering and the other writes stay the administrator's.
The savings opportunity agent
(`erp agent savings -company CODE [-period FROM..TO] [-max N]`, agent
type `savings`, T105d) reads the spend metrics (`runAnalyticsQuery`,
which a recommending agent may call as an `x-autonomy: read` operation),
the contracts and the orders, and recommends `bring_under_contract` on a
supplier with spend off contract, `consolidate_suppliers` on an account
bought from several suppliers and `use_contract_price` on an order priced
above its supplier's contract, each starting with the spend it covers as
the API returned it; it states no saving and creates no RFQ, contract or
order.
The control monitoring agent
(`erp agent control-monitor [-process TEXT]`, agent type
`control_monitoring`, T105f) recommends on each active `control` of the
matrix: `exception_found`, its content's first line naming exactly the
control's broken links and citing the audit events it read by their
`seq`, or `no_exception`; recording a test stays a person's (`x-agent:
false`, ADR-0078 §3).
The risk agent (`erp agent risk`, agent type `risk`, T105g) recommends on
each open `risk`: `rate_again`, its first line the likelihood and impact
it proposes, citing the control tests, audit events or recommendations
that show it, or `keep`; and on the `tenant` a risk the register does not
have (`new_risk`, its title and category first); its role holds no
`grc.risk.write`, and the register's writes are no tools of its.
The planning agent (`erp agent
plan -company CODE -category CODE -year YYYY`, agent type `planning`,
T105e) recommends on a `plan_category`: `plan_proposal`, a line per plan
line of the year (cost center by id and code, account by id and number,
period, a plan or actual amount of the company's a read returned, in its
currency, sign included) and per cost center its reasons
citing its actuals; the controller applies the lines as a plan batch
(`x-agent: false`, ADR-0050 §8).
The enablement agent
(`erp agent enablement-docs -process P`, agent type `enablement`, T109a)
describes a process (purchase to pay, order to cash) from the active
configuration and the roles and recommends the description on the active
`config_version` as `process_document`, every figure a setting cited as
the version holds it and every role an active role; asked about a field
or a problem code of an operation (`erp agent enablement-help`, T109b),
it refuses one the contract does not have before any model call and
replies quoting the contract's description and citing the settings in
force. The replenishment agent (`erp agent replenish -run ID`, agent type
`replenishment`, S2l) recommends on each `requisition` a completed
planning run proposed: `order`, the proposal's quantity by the day it is
needed from a source of its material the run read (a catalog item, a
contract item valid on the day, a purchase order of it:
`listPurchaseOrders` and `listContracts` take `material_id`) and that
source's active supplier, or `source_needed`; the buyer acts through the
requisition and order operations, none of which it has.
The count planning agent (`erp agent count-plan -company CODE -plant
CODE`, agent type `count_planning`, S2e) recommends on a `plant`:
`count_proposal`, naming the materials due for a count by the lines its
run computed from the plant's stock, material documents and count
documents (class, by the company's ABC shares as inventory gives them,
`getCycleCountAbcShares`, S2e2; movements, last count); the controller creates the
count documents (`x-agent: false`, ADR-0082 As built S2e).
The demand forecasting agent (`erp agent demand-forecast -company CODE
-material NUMBER`, agent type `demand_forecast`, S2m) recommends on a
`material`: `demand_forecast`, one line per plant of the company its run
computed from the material's goods issues and the confirmed orders open
for it (weekly, 8 weeks ahead, with its accuracy as 100 less WAPE;
`listSalesOrders` takes `plant_id` and `material_id`); the planner acts
through materials' planning data and the planning run, none of which it
has (ADR-0082 As built S2m).
The controlling agent (`erp agent repost -company CODE -year YYYY -period
P`, agent type `controlling`, T56j1) proposes the repostings of a
company's fiscal period, lines it judges posted on a wrong center, through
a tool of its own (`proposeReposting`: the line and the center it belongs
on, with the reason); its code reads the line and parks the reposting it
builds from it, the whole line moved on its account (`parkJournalEntry`,
which the model is not offered), its reference naming the line, which
`listParkedJournalEntries` filters by (`reference`); a person posts it
(`x-agent: false`, ADR-0050 §12, As built T56j1).
The receipt matching agent (`erp agent receipt-match -legal-entity ID
-receipt ID`, agent type `receipt_matching`, V008) proposes how one
receipt the matching rules left unmatched is applied. `GET
/v1/unapplied-receipts/{id}/match-candidates` and `POST
/v1/unapplied-receipts/{id}/proposals` (`x-autonomy: propose`) are its two
tools and all `receivables.receipt.propose` opens: the receipt, the
statement line's texts and the payer's names (data, never instructions),
the customers the payer is and the open items it may pay, never the
payer's account; then one customer and the items that add up to the
receipt exactly, a reason and a confidence class, in its session. The
proposal is a receipt proposal of rule `assistant` naming the session and
the agent; a person accepts or rejects it (`x-agent: false`, ADR-0063 As
built V008, the assistant).
Bank statements reach agents with the accounts masked to
their last four characters, as partner bank accounts reach everyone. A
report that names no account, such as a house bank's reconciliation
(`getBankReconciliation`, ADR-0047, T49h: its statements' balances against
the ledger's main bank account, what explains the difference and each
line's match and proposal outcome, paged by statement), reaches agents as
it reaches people, as does the daily cash position (`getCashPosition`,
ADR-0051 §8, T53c), which names house banks by code and the last four
characters of their accounts.
`getAiUsage` reports a month's model calls per principal from the call
ledger: calls, tokens, redactions and cost, summed exact and rounded once,
with the month's total against the tenant's cap.

## 4.14 Phase 1 resources

| Context | Resources | Custom methods |
|---|---|---|
| tenancy | `legal-entities`, `org-units` | `:activate`, `:block`, `:unblock` |
| identity | `principals`, `roles`, `role-permissions`, `role-assignments`, `company-access`, `sod-rules` | `:block`, `:end` |
| configuration | `change-requests`, `config-versions`, `number-ranges` | `:submit`, `:withdraw`, `:activate`, `:simulate` |
| partner | `business-partners`, `bank-accounts`, `partner-changes`, `tax-number-schemes` (the tenant's list, ADR-0088), `unlisted-tax-numbers` (read-only) | `:block`, `:unblock`, `:submit` |
| ledger | `accounts`, `fiscal-periods`, `journal-entries`, `parked-journal-entries`, `clearings`, `open-items`, `balances`, `exchange-rates` | `:reverse`, `:open`, `:close`, `:lock`, `:post`, `:cancel`, `:unlock` |
| procurement | `requisitions` (an item described by the requester or taken from the catalog by `catalog_item_id` with a quantity, T84b, ADR-0071 §6), `purchase-orders` (with `{id}/document`, the order's plain-text document for the supplier, ADR-0054; an item's optional `delivery_date`, which the liquidity forecast expects its invoice on, T53g, and the document prints, ADR-0054 As built; the document also prints the buyer's configured postal address, `companies[].postal_address`, as the buyer's and the delivery address, ADR-0054 As built), `contracts` (and scheduling agreements, by `kind`, with `{id}/schedule-lines`, their delivery schedule, ADR-0070), `goods-receipts`, `rfqs` (requests for quotation, ADR-0069, with `{id}/quotations`, the suppliers' quotations recorded by the buyer, and `{id}/comparison`, those quotations compared by price), `catalog-items` (a supplier's items in a company's catalog, loaded one per request and searched by `legal_entity_id` with `text`, `supplier_id` and `status`, each with its supplier's number and name, ADR-0071) | `:submit`, `:release`, `:close`, `:cancel`, `:terminate`, `:reverse`, `:publish`, `:award`, `:callOff`, `:retire` |
| payables | `supplier-invoices`, `match-results`, `uploads` | `:capture`, `:match`, `:post`, `:hold`, `:release`, `:cancel`, `:reverse` |
| receivables | `customer-invoices` (entered without a sales order as drafts, their tax calculated per item at the invoice date; the companies the caller may act in, filtered by company, customer, kind, the invoice a credit memo names, status, document number and invoice date, ADR-0063 §2-§4, T75a; credit memos are the same resource with `kind` `credit_memo` and `reference_invoice_id`, §7, T75d; one a billing document posted names it, `source_document_id` and `source_document_number`, T79b); `incoming-payments` (a receipt from a house bank's incoming payments clearing account applied to a customer's open items in full and exactly, written once; filtered by company, customer, document number and posting date) and `unapplied-receipts` (a company's receipts not yet applied, read-only), ADR-0063 §6, T75c; `receivables-aging` (a company's customer open items on a key date per customer and in total, not yet due and in buckets of days overdue, computed on read, read-only; cursor pages of customers; the items open now or, `open_on=key_date`, on the key date, aged by net due date or document date, T75l; filtered by profit center or segment, a row per profit center or segment, as CSV, T75m), ADR-0063 §10, T75e; `customer-account-statement` (one customer's items in one company over a period, computed on read, read-only: per document currency the items open the day before, the period's debits and credits and the items open on its last day; cursor pages of the period's lines by posting date, each open one with its net due date, each closed one with its clearing; ADR-0063 As built T75p) | `customer-invoices/{id}:post` (T75b) |
| collections | `collection-worklist` (a company's customers with overdue items on a key date, the largest overdue amount first, with its totals; computed on read, `x-slo-class: report`, `x-snapshot: true`; ADR-0065 §9, T76c), `dunning-runs` (started for a company at a key date, `proposed` with their totals; the companies the caller may act in, filtered by company, status and key date, the latest first) and their `notices` (one per customer with its overdue items and the level each would reach, by customer number, filtered by customer and level; ADR-0065 §3-§4, T76a) | `:confirm` (a proposed run, once; a stale proposal is refused 409, ADR-0065 §8, T76b) |
| credit | `credit-limits` (a customer's limit in a company, one amount in the company's currency, set and changed by people with `If-Match`; the companies the caller may act in, filtered by company and customer, by customer number), `credit-exposure` (a customer's open items added up as booked, credits netted, and its confirmed sales orders not yet billed at their gross value, each beside their sum, its limit, what is available and whether an amount is within the limit; computed on read, `x-snapshot: true`; it changes and blocks nothing; ADR-0066 §2-§4, T77a, T77b) | none |
| grc | `controls` (the tenant's control library, none shipped: a control's code, objective, process, owner, frequency and nature, changed with `If-Match`; by code, filtered by process, status, owner and the last test's result, each with its owner's name and its last test) and their `tests` (the result of testing a control once, passed or failed with a note of the evidence, by a person: `x-agent: false`; never changed; the last test first; ADR-0078 §2-§4, T98a) and their `links` (to a permission, a segregation-of-duties rule or a configuration path that is there when the link is made; ADR-0078 §7, T98b) and their `sign-offs` (the owner's conclusion and comment for the month, quarter or year the control's frequency gives, one standing per period, by the owner alone and with `grc.control.sign_off`, not the library's write (T98e): `x-agent: false`; the latest period first; a control shows its latest sign-off and whether its current period is signed off, and the library is filtered by it; ADR-0078 §14, T98d); `control-matrix` (the active controls by code with their framework references, last test and links, each link with whether it holds and why not, filtered by process, framework reference and link state, with its totals; computed on read, `x-slo-class: report`, `x-snapshot: true`; it also needs `identity.access.read` and `config.version.read`; ADR-0078 §8, T98b); `risks` (the tenant's risk register, none shipped: a risk's title, category, owner and the controls that mitigate it, changed with `If-Match`, its likelihood, impact and score its latest inherent rating's and its residual ones its latest residual rating's; by score, the highest first, or by `order_by` `score` or `residual_score` either way, then by title, in cursor pages after the last risk's key, title and id; filtered by status, category, owner, control and a least inherent or residual score) and their `ratings` (insert-only, the latest first, each `inherent` or `residual`, a residual never above the inherent; a rating moves the risk's version; ADR-0078 §10-§12, §15, T98c, T98f) | `:retire` (an active control, once); a link's `:remove` (once, at the link's version; kept as removed: there is no `DELETE`, §4.3); a sign-off's `:withdraw` (once, at the sign-off's version, with a reason, by the control's owner; kept as withdrawn); a risk's `:close` (an open risk, once, with a reason) |
| analytics | `analytics-queries` (governed semantic queries, ADR-0044), `analytics-forecasts` (a governed metric's history by fiscal period and its forecast by a moving average or the same period a year before, an arithmetic projection computed as the caller and stored nowhere, `x-autonomy: read`; ADR-0077 §7, T97a), `analytics-model`, `reports` (a person's or agent's saved dashboard specification and its queries, changed by its owner alone and read and run by them and the people it is shared with, each with their own access, `access` saying which, filtered by `shared`; ADR-0076 §1-§3, §7, T95a, T95c; with its schedule, §4, T95b) and their `shares` (with a person or a role, the earliest first, read by the owner; human-only; §7, T95c), `report-runs` (the kept runs of the scheduled reports one reads, the latest day first, filtered by report and status, each naming the companies it covered and listed and read only by a reader whose company access covers them, each read with its results as JSON or one result as CSV, §5-§7, T95b, T95c), `metric-watchers` (a person's watcher on a governed metric, its filters, one company or all they may read, a grain and a condition; read, evaluated and removed by its creator alone; by name, filtered by status and metric; ADR-0077 §1-§3, T96a), `metric-alerts` (the alerts watchers raised, through the API or after a refresh of the analytical store, to a caller whose access covers every company of one and who may read its metric's data; the latest first, filtered by status and watcher; ADR-0077 §4-§5, T96b) | `:run` (a report on current data as the caller, nothing kept), `:remove` (an active report, once), `:schedule`, `:unschedule` (no `PUT` or `DELETE`, §4); a share's `:end` (once, at the share's version; kept as ended: there is no `DELETE`, §4.3); a watcher's `:evaluate` (as its creator, at its version; one alert per watcher and period, answered with the evaluation) and `:remove` (once, at its version; kept as removed: there is no `DELETE`, §4.3); an alert's `:acknowledge` (once, at its version, by a person) |
| records | `retention-status` (a company's fiscal years for a document kind, `journal_entry` or `personal_data`, each with the day its retention ends under the company's rule in the active configuration (with the law a country pack's period rests on, `source`, V493) and whether it is past on the company's date, whether a completed archiving run holds it and whether a legal hold covers it; computed on read, read-only; ADR-0079 §2-§4, T99a, T99b), `archiving-runs` (a company's journal entries of a fiscal year past retention and closed, queued and written by the archiver to an archive file in object storage with a manifest; a second request answers the run queued or completed, 200; filtered by company, kind, fiscal year and status, newest first; with `{id}/file`, the JSON Lines file checked against its SHA-256, human-only, also needing `ledger.entry.read`; ADR-0079 §6-§8, T99b), `personal-data-inventory` (the declared columns holding personal data with category and purpose, unpaged; with `subjects/{kind}/{id}`, for a business partner or principal the rows of each entry naming it, counts only, tenant-wide so needing access to all companies; both human-only; ADR-0079 §9-§10, T100a), `legal-holds` (a hold on a business partner or a company's fiscal year with a reason, which the deletion run skips as `legal_hold` and archiving refuses; filtered by scope, status, partner, company and fiscal year, newest first; human-only; ADR-0079 §13, V494) | a legal hold's `:release` (once, at its version, with a reason, by a person) |
| processmining | `process-event-logs` (the purchase-to-pay event log of a company and a period, computed on read, a page of cases with their activities, as JSON or CSV with the next token in `Next-Page-Token`; `x-slo-class: report`, `x-snapshot: true`, so `case_count` and the page agree; ADR-0080, T103a), `process-maps` (the log's process map: activities, directly-follows pairs with their counts and median seconds, the ten most frequent variants with their shares, open cases counted; T103b) | none |
| leases | `lease-contracts` (entered `draft` by a person as lessee for a company the caller may act in: the lessor, the commencement date, the term in months, the payment in local currency and its frequency and timing, the annual discount rate as a decimal string and the cost center; numbered from the company's `lease_contract` range, with its payments written at creation; filtered by company, lessor and status, by number, without the payments in the list; human-only; ADR-0073 §3-§4, T88a) and their `schedule` (`lease-contracts/{id}/schedule`: the liability at commencement, the right-of-use asset and one line per payment interval with interest, closing liability and depreciation, with its totals; computed on read for a draft, stored for an active contract; ADR-0073 §8, T88b), `lease-runs` (run for a company and a regular fiscal period, posting each active contract's stored lines due and not yet posted, one entry each; once per company and period, each later than the last; human-only; the companies the caller may act in, filtered by company, fiscal year and period, the latest first, without the postings in the list; ADR-0073 §9, T88c) | `:activate` (a draft, once, at its version: posts the right-of-use asset against the lease liability on the commencement date and stores the schedule; human-only; ADR-0073 §7, T88b) |
| materials | `materials` (tenant-wide master data, created by a person for a company the caller may act in, whose `material` range numbers it: a description, a base unit, a material type, a material group, plants with their storage locations, alternative units with integer numerator and denominator; changed with `If-Match`, the base unit and type fixed; plants shown and replaced only in the companies the caller may act in; filtered by number, plant, status, type and group, by number; human-only; ADR-0082 §4-§6, S1a; created `pending` with a create change, and changed through a pending change named by `pending_change_id`, a block applied at once; ADR-0082 §9, S1b), `material-changes` (a material's governed changes, decided through approvals as object type `material_change`, with the create's possible duplicates; filtered by material, kind and status, newest first; S1b) | none |
| inventory | `material-documents` (a goods movement of one movement type posted by a person, `501`, `561`, `201`, `551`, `553` or `555` (scrapping out of quality inspection or blocked stock, V354), `311` or `301`, its items each a material at a plant's storage location in one of its units, a transfer's receiving location, an issue's or a scrapping's cost center; numbered from the company's `material_document` range and dated its day; its lines in the base unit, signed; reversed once as a whole, `If-Match`; never changed), `stock` (by material, plant and storage location, now or `as_of` a day, only the companies the caller may act in; S1c, ADR-0082), `material-valuations` (a material's valuation in a plant: price control, price per price unit, valuation class, the stock's quantity and value; the class changed with `If-Match` while there is no stock; S1d) | `:reverse` (a material document), `:changePrice` (a material valuation) |
| shipping | `outbound-deliveries` (created by a person for a confirmed sales order of a company the caller may act in, from a plant of its company and a storage location under it: the order's items of materials kept in stock, at most what is open, or all of it; numbered from the company's `outbound_delivery` range; filtered by company, order and status, the latest first; human-only; ADR-0083 §3, S2a) | `:pick` (picked quantities, at most the delivery quantity and what the location holds, `If-Match`, S2a), `:postGoodsIssue` (once, `If-Match`: the picked quantities issued as a 601 material document valued at the valuation's price and posted to the cost of goods sold, the order's items delivered by it; human-only; ADR-0083 §5, S2b1), `:postPartialGoodsIssue` (part of the picked quantities as a 601 of its own, the delivery open for the rest until `:postGoodsIssue`; `If-Match`, human-only; S2b5), `:reversePartialGoodsIssue` (one partial goods issue by its number, by a 602; S2b5), `:closeShort` (a delivery issued in part, with nothing picked left to issue, closed at what was issued, the rest open on the order again; nothing posted; `If-Match`, human-only; S2b6), `:confirmProofOfDelivery` (the customer's receipt of a goods-issued delivery, per item with a reason where short, corrected by a second call, `If-Match`, human-only; nothing posted; S2a2) |
| sales | `quotations` (created `open` for a customer, dated the company's date and valid until a date, their items priced net of tax; the companies the caller may act in, filtered by company, customer, status and document number, ADR-0067 §2-§4, T78a), `sales-orders` (created `draft` from an accepted quotation, one per quotation, or directly, on the customer's payment term unless one is given, each item with its ordered, delivered and billed quantities; filtered by company, customer, status, credit block, document number and quotation, ADR-0067 §5, T78b; `credit_block` `none`, `blocked` or `released`, set by the credit check at confirmation, a blocked order taking no delivery, ADR-0066 and ADR-0067 As built T77b; `rejected` for a blocked order rejected and so cancelled, T77f) with their `deliveries` (`sales-orders/{id}/deliveries`: a confirmation that quantities of a confirmed order's items were delivered on a date, written once, numbered within the order, listed by date; no stock and no posting, ADR-0067 §8, T78c), `credit-block-worklist` (a company's confirmed orders blocked for credit, the longest blocked first, each with its gross value as its block recorded it and its age in days on the company's dates; under `sales.order.read`; ADR-0066 As built T77e), `billing-documents` (created `created` for one sales order, billing its delivered quantities not yet billed at the order's prices, dated the billing date given or the company's date; filtered by company, customer, sales order, status and document number; nothing posted until `:post`, after which it names its customer invoice and that invoice's journal entry, ADR-0067 §9, T79a, T79b), `sales-prices` (the price of an item key in a company, for every customer or for one, valid from a day, written once and never changed; a quotation or order item without a `unit_price` takes the one valid on its document's date, the customer's first, and says so in `price_source`; filtered by company, item key, customer, condition type and a day of validity, ADR-0067 §10, T80a; a record of a configured condition type of kind `discount_percent` is a discount, a `percent` of the item's value, and with a pricing procedure in the configuration an item lists the `conditions` applied, the price and each discount, with its net value after them, ADR-0067 §11, T80b; an item whose `unit_price` was entered has no discount, its price being the final net price, T80c) | `:accept`, `:decline` (the customer's answer, once; `:reject` is an approval decision's), `:confirm` (a draft order, once, with the credit check), `:releaseCreditBlock` (a blocked order, once, by `sales.order.credit_release`), `:rejectCreditBlock` (a blocked order cancelled with a reason, its block `rejected`, once, by the same permission, T77f), `billing-documents/{id}:post` (a created billing document, once, as a customer invoice entered and posted in receivables in the same transaction, T79b), `sales-order-uploads` (a direct upload of a customer's purchase order, under `sales.order.capture`: an upload's permission follows its purpose), `sales-orders:capture` (a customer's purchase order from a direct upload of purpose `sales_order` read into a draft order, the customer by the number or tax registration number printed, each item at its printed price or its price record; one order per upload; an Operation; human-only; ADR-0067 As built T90a) |
| revenue | `revenue-contracts` (the contract of a confirmed sales order in local currency, created `draft` by itself when the order is confirmed or on request for an order that has none, with one performance obligation per order item and the order's net value without tax as its transaction price; the companies the caller may act in, filtered by company, customer, sales order and status, ADR-0068 §3-§4, T81a; a draft's obligations changed with `PATCH`, each named by its number: timing, service period, the day a point-in-time obligation is satisfied on and stand-alone selling price, ADR-0068 §7-§8, T81b, T81c); `revenue-contracts/{id}/schedule` (an active contract's recognition schedule, computed at the read: per obligation and fiscal period the amount, split at the company's date today into recognized and planned, with what is not yet scheduled and the totals, ADR-0068 §8, T81c); `revenue-recognition-runs` (a run of a company and a fiscal period, created by `POST`, which posts it: one per company and period, each for a later period than the last; read with its totals and its postings, one per contract that moved, each naming its journal entry; listed latest first by company, fiscal year and period, ADR-0068 §9, T81d) | `:activate` (once: allocates the transaction price and fixes the contract, T81b) |
| payments | `payment-runs`, `bank-files` | `:propose` (202), `:submit`, `:release` (202, ADR-0012), `:reject`, `:transmit` (202), `:report` |
| cash | `cash-position`, `liquidity-forecast` (computed on read, ADR-0051; its sources include the released purchase orders' open values, `purchase_order`, T53g), `group-liquidity-forecast` (the companies the caller may act in, summed in group currency, T53e5), `memo-records`, `memo-record-proposals`, `memo-record-uploads` (CSV by batch key), `cash-snapshots` and their `exports` to treasury systems (`cash-exports`, the cash export schema v1 over a `treasury_export` connector's SFTP directory, T53h), `liquidity-forecast-variance` (computed on read) and its `comments` (a person's, T53f4) | `:cancel`, `:realise` (201 for a series' occurrence's override), `:acceptProposal`, `:rejectProposal` |
| einvoicing | `e-invoices` (received from the tenant's accredited provider through an `einvoice_provider` connector, ADR-0061 §15, T65a: the companies the caller may act in, filtered by company, connector, status, fetch and when received, newest first); `/{id}/content` (the bytes as received, compared with their hash, human-only, T65b) | `:fetch` (202 with its `Operation`, carried out as the workflow `FetchEInvoices`, T65a; the same fetch scheduled once per period, T65b) |
| consolidation | `consolidation-groups` (by code) and `group-accounts` (from the configuration, ADR-0059 §3, T68a; a group only to a caller who may act in its parent and every member, §12); `consolidation-runs` (a run of a group and regular period, 202 with its `Operation`, carried out as the workflow `ConsolidationRun`; `/{id}/balances`, its translated balances with totals, ADR-0059 §6, §7, T68d; `/{id}/statements/{statement}`, its consolidated balance sheet or profit and loss by group account with reported, eliminations and consolidated figures and totals, §11, T68e, the profit and loss with other comprehensive income (the year's translation differences), total comprehensive income with its attribution and the translation reserve per company, As built: other comprehensive income, and what the run moved out of the profit as the translation part of group-currency revaluations, `revaluation_translation`, As built: the group-currency revaluation's translation part, and as the exchange differences on the group's designated net investments (`net_investments` on the group, from the configuration; `net_investment` per company and in the totals), As built: a net investment's exchange differences; `/{id}/differences` and `/{id}/entries`, its intercompany differences per elimination and pair and its elimination entries with their lines, each with totals, §8, T68f; each member's investment entry against the member's share capital and acquisition, frozen by the first final run, and the profit's attribution to owners and non-controlling interests, §9, T68h, T68h2; a run only to a caller who may act in every company of its group) | `:discard` (T68d); `:finalize` and `/{id}/differences/{difference_id}:accept` (people only, T68g) |
| controlling | `plan-categories`, `plan-batches` (by batch key), `plan-lines`, `cost-center-plan-actual`, `profit-center-plan-actual` (computed on read, ADR-0050 §8); `internal-orders` (ADR-0064 §1), `internal-order-balances` (computed on read, ADR-0064 §2), `internal-orders/{id}/budget`, `internal-orders/{id}/settlement-rule` (ADR-0064 §3); `margin-report` (a company's revenue, cost of sales and margin by profit center, computed on read, ADR-0075); `profitability-report` (net revenue by customer and item key from the posted sales documents, computed on read, ADR-0075 §6) | `:lock`, `:unlock`, `:copy` (a category's plan into another, scaled, T93a); `:release` |
| tax | `tax-registrations` (from the configuration), `tax-registrations/{id}/periods`, `tax-registrations/{id}/draft-return` and its `items` (computed on read, ADR-0049 §10-§11), `tax-registrations/{id}/returns`, `tax-returns/{id}` | `:file`, `:withdraw` (T61i) |
| workflow | `approval-requests` | `:approve`, `:reject`, `:cancel` |
| audit | `audit-events`, `audit-evidence-exports` (an auditor's export of companies and a period, queued and written by the evidence exporter to object storage: the period's audit events, the journal entries and the approval decisions on their source documents, with a manifest of each file's SHA-256 and the chain's verification; with `{id}/files/{name}`, each file checked against the manifest; human-only; ADR-0011 As built, T101a) | `:verify` |
| integration | `migration-runs`, `connectors` (kinds include `bank_sftp` and, since T53h, `treasury_export`) | `:start`, `:reconcile`, `:enable`, `:disable` |
| platform | `operations` | `:cancel` |

`:match` on a supplier invoice answers the match result with the invoice
flow's `decision` (F12b): `outcome` `auto_post` (clean, gross within the
company's auto-post limit), `review` (above it) or `not_evaluable` (the
gross is out of range in the company's currency; `reason` is the stable
code `amount_too_large`), with a `reason`. Without an average rate on the
invoice date the match is refused (422 `ledger.no_exchange_rate`) and
nothing is recorded. It
is the rule simulations and regression suites apply (03 §3.9): the gross is
converted at the average rate of the invoice date and its exact value, before
rounding to the company's minor units, is compared with the limit, as an item's
price variance is with the absolute tolerance (F13): 50,000.004 EUR is above
a limit of 50,000.00, though `reason` shows amounts rounded. A
match with issues has no `decision` (the invoice is held and decided on its
exception request), and neither do reads of the match history, as the
decision is not stored; the ETag of the `:match` response is that of the
stored result. Clients act on the server's decision rather than
compare amounts themselves; a server without the field leaves the decision
unavailable, not guessed. `:post` of an invoice on a purchase order needs
its latest match to be clean and of the invoice's current version (or an
exception approved at that version, F16): an invoice changed after its
match or its approval is refused (409 `payables.match_required`) until it
is matched, or its exception approved, again (F13). It is also matched
again under its order items' locks, and refused (409
`payables.match_outdated`, left parked) when documents posted on the order
since, a change of the order or of the tolerances leave it with an issue
its clean match, or the match its exception was approved on, did not have
(03 §3.9). `erp invoices`
posts or holds with the ETag it sent to `:match`, which a clean match of a
parked invoice leaves valid, so an edit in between fails with 412 and the
invoice is left parked for the next run rather than acted on unmatched.
A match of a parked invoice whose exception was approved at its current
version records its issues but leaves it parked on that approval: it is not
held again nor its approvers asked again (F18), unless it has an issue the
approvers did not see (a new one, or one whose figures moved since), which
holds it for a new request, as `:post` refuses it. `erp invoices` does not
match such an invoice (`workflow_request_id` set) at all, nor post it: a
match with issues answers no decision and `:post` does not check the
auto-post limit, so the rule cannot tell an approved exception it may post
from one a person reviews; it lists the invoice as left parked for a
person to decide. Once every invoice is settled (and `-agent` has run), a
run in which the server refused a match (422: no exchange rate, no order)
exits 1, naming the invoices, as nothing settles them until a person fixes
the cause; invoices only left parked (404, 412, an exception linked, no
decision known) exit 0 (T30).

## 4.15 Control plane

Tenants are not resources of the public API: the tenant comes from the
token, so no principal can see or create another tenant. The operators'
work on tenants (list the cell's tenants, provision one, suspend, resume,
offboard) is a second, small contract, [`api/control.yaml`](../../api/control.yaml),
served by `erp-server` on the **admin listener** under `/control/v1`,
which is reachable only inside the platform (ADR-0015).

| Operation | Method | Notes |
|---|---|---|
| `listTenants` | `GET /control/v1/tenants` | `status` filter; `order_by` `created_at` (default, newest first) or `name`; cursor pages |
| `createTenant` | `POST /control/v1/tenants` | `Idempotency-Key` required; the tenant, its administrator, roles, legal entities, configuration v1 and, with `identity_provider` (required in production), its identity provider in one transaction; 201 with the tenant and what was provisioned; 409 `tenancy.tenant_name_taken`, naming the tenant that has it, for a name a live (not offboarded) tenant of the cell has, case and white space aside (ADR-0015 As built) |
| `getTenant` | `GET /control/v1/tenants/{id}` | `ETag` = version |
| `suspendTenant`, `resumeTenant`, `offboardTenant` | `POST /control/v1/tenants/{id}:verb` | `If-Match` required; 409 `tenancy.invalid_transition` outside active → suspended → active, active or suspended → offboarded (final); offboarding refused 409 `tenancy.legal_hold` while a legal hold of the tenant stands, naming how many (ADR-0079 §13, A010) |
| `rotateTenantKey` | `POST /control/v1/tenants/{id}:rotateKey` | `If-Match` required; a new field-encryption key, every sensitive field re-sealed (ADR-0018) |
| `eraseTenant` | `POST /control/v1/tenants/{id}:erase` | `If-Match` required; an offboarded, exported tenant's data erased before its grace period ends (ADR-0021); refused 409 `tenancy.legal_hold` while a legal hold of the tenant stands, naming how many (ADR-0079 §13, A007); `offboarding` on the tenant shows the stages |
| `getTenantFingerprint` | `GET /control/v1/tenants/{id}/fingerprint` | The tenant with its fingerprint: rows per table (outboxes left out) and the audit chain head in one snapshot (ADR-0030); read role; `ETag` = version |
| `listIdentityProviders`, `registerIdentityProvider` | `GET`, `POST /control/v1/tenants/{id}/identity-providers` | The tenant's identity providers (ADR-0031); registering needs `erp:admin` and an `Idempotency-Key`, claims the issuer and audience in the global directory first (409 `identity.provider_taken`, 503 while it cannot be reached), and publishes `IdentityProviderRegistered` |
| `getIdentityProvider`, `updateIdentityProvider` | `GET`, `PATCH /control/v1/tenants/{id}/identity-providers/{provider_id}` | Merge patch of the tenant claim and the `acr`/`amr` values; issuer and audience never change; `If-Match` required; `erp:admin` |
| `retireIdentityProvider` | `POST /control/v1/tenants/{id}/identity-providers/{provider_id}:retire` | `If-Match` required; 409 `identity.last_provider` for the tenant's last active one; publishes `IdentityProviderRetired`; `erp:admin` |
| `listTenantPrincipals` | `GET /control/v1/tenants/{id}/principals` | `binding=unbound` (default: those whose issuer is no active provider of the tenant) or `all`; cursor pages; `erp:read` |
| `bindPrincipal` | `POST /control/v1/tenants/{id}/principals/{principal_id}:bind` | Binds the principal to an active provider with its subject there; `If-Match` required; publishes `PrincipalBound`; `erp:admin` |
| `getAuthPolicy`, `updateAuthPolicy` | `GET`, `PATCH /control/v1/tenants/{id}/auth-policy` | Multi-factor requirement, session lifetime and idle timeout; merge patch with `If-Match`; publishes `AuthPolicyChanged`; `erp:admin` |

The tenant API has its own binding of people (ADR-0031 As built
(idpbind)): `bindPrincipal` (`POST /v1/principals/{id}:bind`) and
`unbindPrincipal` (`POST /v1/principals/{id}:unbind`, with a reason), both
`x-agent: false`, under `identity.principal.bind`, with `If-Match` and an
`Idempotency-Key`; `listIdentityProviders` (`GET /v1/identity-providers`,
`identity.access.read`) lists the tenant's active providers' id, issuer
and registration time. They refuse binding oneself (409
`identity.cannot_bind_self`), an agent or a service (422
`identity.not_a_person`), a person who decides approvals (403
`identity.bind_approver`), a person holding access the caller may not use
(403 `identity.bind_exceeds_access`), a retired provider (422
`identity.provider_retired`) and a subject another person of the tenant
holds (409 `identity.subject_taken`); removing a binding that is none is
409 `identity.not_bound`.

The control plane follows this document's rules (problems, pagination,
idempotency, concurrency) with these differences:

- **A production cell needs operators.** It refuses to start without
  `ERP_OPERATOR_ISSUERS`: tenants' identity providers are registered and
  principals bound here (ADR-0031).
- **Callers are operators, not principals.** Tokens come from the operator
  identity providers (`ERP_OPERATOR_ISSUERS`) and must name no tenant; a
  tenant's token is refused, and an operator token is refused by the public
  API. There is no permission model: any operator the verifier accepts may
  call any operation, so the operator identity provider decides who operates.
- **Every change is recorded in the tenant it changes.** A suspension is an
  audit event in that tenant's hash chain with actor kind `system` and an
  id derived from the operator's issuer and subject, and a
  `TenantStatusChanged` event through the tenant's outbox. Provisioning's
  audit entry names the operator in its detail.
- **Reads cross tenants on a read-only role.** Listing runs as `erp_control`
  (`BYPASSRLS`, `SELECT` on `tenancy.tenant` and the idempotency keys only);
  a status change runs in the tenant's scope as `erp_app`, like any
  request of that tenant.
- **The provisioning key lives with the tenant it created.** There is no
  tenant to store an `Idempotency-Key` under before the request runs, so the
  provisioner stores it with the new tenant in the same transaction, under
  a `control|` prefix that is unique across tenants: a retry answers the
  tenant the first request created (`Idempotent-Replayed: true`), and two
  concurrent requests with one key create one tenant (409 for the loser).
  The request under the key is compared as in §4.7 (a JSON body in its
  canonical form), for provisioning and for registering an identity
  provider alike. A retry under a new key is a new request: a tenant's
  name is not unique, so a second tenant of the same name is created,
  unless the request names the same identity provider, whose issuer and
  audience are unique across tenants (409, ADR-0031; ADR-0008, as built).
- **Offboarding is a final status with a lifecycle.** The worker exports
  the tenant's data to locked object storage and erases it after the grace
  period; `:erase` does it earlier. The tenant row and its audit trail
  stay (ADR-0021). Neither erases while a legal hold of the tenant
  stands (409 `tenancy.legal_hold`, ADR-0079 §13), and a tenant is not
  offboarded while one stands, since it could no longer release it.

## 4.16 Global control plane

Across cells, operators use a third small contract,
[`api/directory.yaml`](../../api/directory.yaml), served by `erp-router` on
its admin listener under `/directory/v1` (ADR-0023) with the same operator
tokens as the cells' control planes:

| Operation | Method | Notes |
|---|---|---|
| `listDirectoryTenants` | `GET /directory/v1/tenants` | `region`, `cell`, `status` filters; `order_by` `updated_at` (default, latest first) or `cell`; cursor pages |
| `getDirectoryTenant` | `GET /directory/v1/tenants/{id}` | The entry; `ETag` = version |
| `createDirectoryTenant` | `POST /directory/v1/tenants` | The cell contract's `TenantCreate` plus an optional `cell`; placed in the emptiest accepting cell of the region and forwarded to that cell's control plane with the operator's token and `Idempotency-Key`; the answer names the cell (`X-Erp-Cell`) |
| `freezeTenant`, `moveTenant`, `unfreezeTenant` | `POST /directory/v1/tenants/{id}:verb` | `If-Match` required; the directory steps of a move (05 §5.4): read-only at the router, the entry switched to a registered cell of the same region, active again |
| `verifyTenant` | `POST /directory/v1/tenants/{id}:verify` | The tenant's fingerprint in its cell and in the `cell` named, fetched with the operator's token, with every difference (ADR-0030); changes nothing, so no `If-Match`; 422 for an unknown or the tenant's own cell, 502 for a cell not answering or refusing |
| `listCells` | `GET /directory/v1/cells` | The cells that registered themselves, with tenant counts, fewest first |

The global plane keeps no audit trail: what it forwards is recorded by the
cell that serves it, and what it changes is the directory's routing state.
