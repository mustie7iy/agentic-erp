# ADR-0064: Internal orders and allocations (controlling II)

**Status:** accepted (T60a, 2026-11-11; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding). It is the ADR that ADR-0050 §2 and
its boundary with T60 ask for. It decides at the level the slices T60a-T60g
of `docs/design/plan-breadth-week1.md` need; each slice records what it
built under "As built".

## Context
ADR-0050 gave the ledger cost centers, profit centers and segments as
dimensions of the journal, and a `controlling` context for plan values. It
left to T60: internal orders "as a second real cost object (so 'exactly one
real object' becomes a choice), secondary cost elements, assessment and
distribution cycles posting through the ledger with sender/receiver
centers, settlement" (ADR-0050, Boundaries), and one open question: whether
the order master "is controlling's behind a ledger port
(`ledger.CostObjects`, like `Partners`) or the ledger's" (ADR-0050 §2).

The product owner's breadth-first decision (2026-11-10) asks for a first
usable version of every capability by 2026-12-01, the main path only. The
plan splits the tracker's groups Internal orders (CO-OM-OPA) and Overhead
allocation into seven slices: T60a order created and released, T60b costs
posted to an order, T60c budget against actual, T60d settlement rule, T60e
settlement and close, T60f distribution cycle, T60g assessment cycle. What
each leaves for after 1 December is in the plan's "Later" paragraphs and
the tracker's "later:" leaves; none of it is decided here.

What exists: `controlling` (schema, outbox, plan categories and batches,
T56g) depends on the ledger and reads it through
`ledger.AssignmentBalances`; the ledger's derivation (`assign`,
`assignment.go`) gives every line its cost center, profit center and
segment in `postAll`, which every posting path ends in; `ledger.Postings`
is the port other contexts post through, with `source_context` and
`source_document_id`; `cost_element: secondary` is reserved in the
configuration and refused (ADR-0050 §4).

## Decision

### 1. The order master is controlling's
**Internal orders live in the controlling context** (table
`controlling.internal_order`), not in the ledger. An order has a lifecycle
(created, released, later budgeted, settled and closed) that is
controlling's work, and none of the journal's own invariants needs it as a
table of the ledger's schema: what a posting needs to know of an order is
small and stable (it is released, it is of the line's company, its
responsible cost center), and the ledger asks for it through a port (§2).
This is the alternative ADR-0050 rejected for centers and left open for
orders; the reasons it was rejected for centers (validity periods read by
foreign key in every posting, one leaf per center in a hierarchy) do not
apply to an order.

An order belongs to one legal entity and has a **code** unique in it
(`^[0-9A-Z_-]{1,12}$`, entered; number ranges and order types come later), a
**name**, a **responsible cost center** (an active cost center of the same
company, checked through `ledger.AssignmentBalances`) and a **status**:
`created`, then `released`. T60e adds `closed`. Company and code never
change, and a release is not taken back; the database holds both.

- **Created and released directly by permission**, with no approval
  request (plan default 9): `controlling.order.write` creates,
  `controlling.order.release` releases, `controlling.order.read` reads.
  Release reads the order `FOR UPDATE` at the caller's version
  (`If-Match`, ADR-0008) and moves it once.
- **People only.** Creating and releasing are `x-agent: false`, and
  `controlling.order.release` is an approval permission (`is_approval`),
  which agents cannot hold, as locking a plan category is (ADR-0050 §12):
  master data that decides where costs may be posted is a person's. Agents
  read orders.
- **Company access** as everywhere (04 §4.9): an order of a company the
  caller may not act in is answered as missing.
- Each change is audited (ADR-0011) and published as
  `InternalOrderChanged` through the controlling outbox (ADR-0007).

### 2. The order is the second real cost object, behind `ledger.CostObjects`
`ledger.journal_line` gains `internal_order_id` (nullable, no default, **no
foreign key**: the order is another schema's; a partial index per
partition for the order's lines). The ledger owns an interface,
`ledger.CostObjects`, that the controlling context implements and
`internal/app` wires, exactly as `ledger.Partners` is implemented by the
partner context: the ledger asks, for the orders its lines name, each
one's company, code, whether it takes postings, and its responsible cost
center.

**Dependency direction.** Unchanged: `controlling` imports `ledger`
(ADR-0050 §2); `ledger` imports no context. The port is an interface in
the ledger's published API, so the ledger calls controlling without
importing it. `internal/layout`'s rules hold as they are.

**The rule** (ADR-0050 §5's table, its `primary_cost` row): a line on a
primary cost account carries **exactly one real cost object, a cost center
or an order**.
- A line naming an order must not name a cost center (422, naming the
  line). The order must be known, of the line's company and released (422
  naming the line and why).
- The line's **profit center and segment derive from the order's
  responsible cost center**, in its period on the posting date, as they
  derive from a line's own cost center; the line's `cost_center_id` stays
  empty, so the cost center reports and the order's actuals never show the
  same amount twice.
- An order on a line whose account takes no cost object (`cost_element:
  none`) or on a revenue account is refused in the first version: an order
  collects costs.
- The responsible cost center's locks are for its own postings and do not
  refuse a line posted to the order.
- A **reversal copies** the original's order and is not checked again, as
  it copies centers (ADR-0050 §5); since T60e it holds the order as a
  posting does, and an entry on an order closed since is not reversed.
- Derivation runs once per posting group, so every ledger's copy carries
  the same order (ADR-0045).
- The posting holds the orders it names until its transaction ends, so a
  status change (which takes the order `FOR UPDATE`) waits for postings
  under way and postings after it see it.

**Actuals** of an order are the leading ledger's lines carrying it, by
account and period, read by the ledger and shown by controlling
(`GET /v1/internal-order-balances`), with totals.

### 3. Budget, settlement rule, settlement (T60c-T60e)
- **Budget**: one overall amount per order in the company's currency
  (`controlling.order_budget`), changed with the caller's version and
  audited with the amounts before and after. The read shows budget, actual
  and what remains and says when the actual exceeds the budget; **no
  posting is refused for it** (plan default 10; question 1 below) unless
  the budget is given an availability control (T60h, As built). Since
  T60m the budget may also be given per fiscal year beside its overall
  amount, the years within it, and a posting is then checked in its
  fiscal year too (As built). Since T60o each change carries its kind
  (original, supplement, return), a supplement or return may be of one
  fiscal year's budget, and the read shows each budget's original,
  supplements and returns (As built).
- **Settlement rule**: one receiver per order, a cost center of the
  order's company, taking the whole (`controlling.settlement_rule`).
- **Settlement** posts through `ledger.Postings.Post` with
  `source_context` `controlling`: per account, a credit on the order and a
  debit on the receiving cost center for the order's unsettled balance up
  to a period, so each account's balance is unchanged, as the manual
  reposting between centers of ADR-0050 §5 (plan default 11; question 2).
  Settling again with nothing new posts nothing. An order with a zero
  balance may be **closed**; a closed order takes no posting.

### 4. Secondary cost elements (T60g)
A secondary cost element is **an account of the chart with `cost_element:
secondary`**, which the configuration accepts from T60g. The ledger takes
lines on such an account only from entries whose `source_context` is
`controlling`; a manual entry on one is refused, and the database holds
the rule. Primary costs stay on their accounts. Every entry on it
balances on the account itself, so **it nets to zero in the company** and
never carries a balance; what it changes is which cost center, and so
which profit center and segment, bears a cost. What follows from that for
balances, statements and the other contexts is under "As built", T60g.

### 5. Cycles post through the ledger (T60f, T60g)
A cycle (`controlling.allocation_cycle`, its receivers and its runs) has
one sender cost center and receiver cost centers with fixed percentages
adding up to 100, all active and of one company.
- A **distribution** moves the sender's primary costs of a period to the
  receivers on their original accounts; an **assessment** charges them in
  one amount on the cycle's assessment account, a secondary cost element.
- Shares are split with `money.Allocate`, so they add up to the sender's
  amount to the minor unit (ADR-0005).
- A run is one balanced entry through `ledger.Postings.Post`
  (`source_context` `controlling`), **one run per cycle and period**,
  synchronous, not reversible in the first version (plan default 12;
  reversible since T60k, one run in force per cycle and period). A
  sender without costs posts nothing.
- An assessment leaves the sender's primary costs on their accounts, so
  **a sender assessed for a period is not run for it again**, by any of
  its cycles: a second run would charge the same costs twice (T60g).

## Alternatives
- **The order master in the ledger**, with foreign keys from the journal
  line. The database would hold "the order is of the line's company", but
  the ledger would own a lifecycle (budget, settlement, close) that is not
  the journal's, and every later order slice would change the ledger.
  Rejected; the port keeps the check in one place and the order's company
  and status are held for the posting's transaction by a row lock.
- **The order as a custom field** (ADR-0046). No release, no derivation of
  the profit center, no balances. Rejected, as for cost centers.
- **A statistical order beside a real cost center on one line.** SAP
  allows it; it is in the plan's "Later" list and not built.
- **Allocations as controlling's own lines, outside the journal.** Reports
  would have to merge two sources and the ledger would no longer be the
  only place a cost is recorded. Rejected: cycles and settlements are
  journal entries (ADR-0050 §2, the universal journal's shape).

## Consequences
- Posting can be refused for an order (new 422s), which clients handle as
  they handle center refusals.
- Every posting that names an order calls the controlling context once; a
  posting that names none does not.
- The journal line's order has no foreign key: the application check, in
  `postAll`, is the only writer's check, as partner blocks are.
- Cost center reports do not include costs posted to orders until they are
  settled to a cost center (T60e).

## Decided by default (ADR-0053 d), for the product owner to overrule
1. Orders are created and released by permission, without an approval
   request (plan default 9).
2. Creating and releasing an order are people's: `x-agent: false`, and
   `controlling.order.release` is an approval permission.
3. An order's code is entered, up to 12 characters of `0-9`, `A-Z`, `_`
   and `-`, unique per company.
4. The order response and the event carry the responsible cost center's
   code beside its id.
5. An order, once created, is not changed or deleted in the first version
   (changes by approval are in the plan's "Later").

## Questions for the product owner or a specialist (none blocks a slice)
1. **Order budget** (product owner; plan question 5): should a posting
   that exceeds the budget be refused or warned about?
2. **Settlement and assessment accounts** (accounting specialist; plan
   question 6): is settlement on the original accounts acceptable, and a
   secondary cost element kept as an account in the chart?
   Since T60e also: a settlement is posted in local currency and its
   group amount converted at the settlement date's rate, so an order's
   balance in group currency need not be zero afterwards; and it settles
   the leading ledger's balance in every ledger the company keeps. Is
   either to be settled differently?
   Since T60g also, each stated here without a source and for the
   specialist to confirm: a secondary cost element is an expense account
   of the chart (SAP S/4HANA keeps secondary cost elements as G/L
   accounts of the type "secondary costs", ADR-0050 "What SAP does";
   this chart has no such type); it carries no balance, so it is in no
   opening balance, no carry-forward and no revaluation, and reads as
   zero in a company's statements; an assessment charges the sender's
   primary costs only, not what other cycles charged to it; one lock on a
   cost center, for actual costs, refuses primary and secondary costs
   alike (SAP locks them apart, `docs/migration.md`, BKZKS).

## As built

### T60a: an internal order created and released (migration 000267)
- **Table** `controlling.internal_order`: `legal_entity_id`, `code`
  (`internal_order_code_once`, unique per tenant and company), `name`,
  `responsible_cost_center_id`, `status` (`created`, `released`),
  `version` and the audit columns; row-level security; never deleted. A
  trigger (`internal_order_lifecycle`) holds that an order starts as
  `created`, keeps its company and code, and stays released. Schema test:
  `db/internal_order_test.go`.
- **API**: `POST /v1/internal-orders` (201; 409
  `controlling.internal_order_exists`; 422
  `controlling.internal_order_cost_center_invalid` with the field error's
  code `unknown`, `not_in_company` or `not_active`; a legal entity the
  caller may not act in is 422 `request.reference_not_found`),
  `GET /v1/internal-orders` (filters `legal_entity_id`, `code`, `status`,
  `responsible_cost_center_id`; cursor paging, by `code`),
  `GET /v1/internal-orders/{id}`, `POST /v1/internal-orders/{id}:release`
  (`If-Match`; 409 `controlling.internal_order_released`).
- **The cost center** is read through a new method of the ledger's port,
  `ledger.AssignmentBalances.CostCenterRefs` (company, code, active), used
  for the check and to name the center on every order shown. An active
  cost center stays active, so the read takes no lock.
- **Event** `InternalOrderChanged` (`created`, `released`); audit actions
  `controlling.internal_order.create` and `.release`.
- **Permissions** `controlling.order.read`, `controlling.order.write`,
  `controlling.order.release` (approval).
- **Walkthrough**: `step_internal_order`, Carla creates and releases
  Maple's order `FAIR-<year>` under cost center CC-1100.

### T60b: costs posted to an internal order (migrations 000268-000270)
- **Column** `ledger.journal_line.internal_order_id`, nullable, no foreign
  key; the check `journal_line_one_cost_object` (a cost center or an
  order, never both), added `NOT VALID` (000268) and validated partition
  by partition (000269); the partial index
  `journal_line_by_internal_order` per partition (000270,
  `migrate:partitioned-index`). Schema test: `db/internal_order_test.go`.
- **The port** `ledger.CostObjects` (`Orders(ids, hold)`, in
  `assignment.go`), implemented by `controlling.CostObjects` and wired in
  `internal/app` on the ledger's API endpoints. With `hold` it reads the
  orders `FOR SHARE` in id order. A posting whose lines name no order asks
  nothing. A line naming an order where the port is not wired
  (`ledger.Postings` and `ledger.ManualEntries`, whose lines cannot name
  one yet) is an error, never a line posted unchecked.
- **Derivation** (`assignOrders` before `assign`, in `postAll`): the order
  is known, of the posting's company and released, and the line names no
  cost center; the account is a primary cost account; the profit center
  and segment are the responsible cost center's in its period on the
  posting date (a different profit center given: 422
  `ledger.profit_center_mismatch`; a center without a profit center leaves
  the company's default, as for a cost center). Refusals are 422
  `ledger.internal_order_invalid` on `lines[i].internal_order_id` with the
  reason `unknown`, `not_in_company`, `not_released`, `with_cost_center`,
  `not_a_cost_account` or `cost_center_not_valid_on_date`. The responsible
  cost center's own locks (`lock_actual_cost`) do not refuse the order's
  line: the order is the cost object. The center and its periods are
  read under the posting's locks, as a line's own cost center is.
- **Decided by default:** an order is posted only on primary cost
  accounts (no revenue, no balance sheet line); the default cost center of
  an account is not taken by a line naming an order; an order's line is
  accepted whether or not cost center accounting is on for the year.
- **Parked entries and entry templates keep no order** in this version: a
  line naming one is refused (422 `ledger.internal_order_not_parkable`),
  also when a service principal's entry above its limit would be parked,
  rather than parked without it. Orders on kept lines are a gap for the
  product owner (not in the plan's lists).
- **API**: `internal_order_id` on `JournalLineInput`; `internal_order_id`
  and `internal_order_code` on `JournalLine` (the code read through the
  port after the entry's ETag is taken; an order is never deleted);
  `JournalEntryPosted` lines carry `internal_order_id`. Additive
  (ADR-0041). `ledger.PostingLine` gains no order yet: T60e adds it with
  the settlement, which is the first posting of another context on an
  order.
- **Actuals**: `GET /v1/internal-order-balances` (`controlling.order.read`
  and `ledger.entry.read`): one order's actual costs of a fiscal year per
  account and period from the leading ledger's lines
  (`ledger.AssignmentBalances.OrderActuals`), debit, credit and balance in
  the company's currency, with the order's code and name and the
  selection's totals on every page; cursor over account number, account
  and period. An order unknown or of a company outside the caller's access
  is 422 `request.reference_not_found`. Budget:
  `TestInternalOrderBalancesBudget` (p95 1 s; 20,001 lines of an order
  among 400,002).
- **Walkthrough**: `step_internal_order` extended: Alex posts CAD 1,500.00
  to the order, a line with an order and a cost center is refused, and
  Carla reads the order's actuals.

### T60c: an order's budget against its actual costs (migration 000274)
- **Table** `controlling.order_budget`: at most one row per order (the
  primary key; `order_budget_order`, a foreign key to the order), `amount`
  in minor units of the company's currency (`order_budget_not_negative`),
  `version` and the audit columns; row-level security; never deleted. An
  order without a row has no budget. Schema test:
  `db/internal_order_test.go` (`TestOrderBudgetRules`).
- **API**: `PATCH /v1/internal-orders/{id}/budget` sets or replaces the
  budget (200 with the budget against the actual; 412
  `request.version_mismatch`; 422 `controlling.order_budget_invalid` on
  `budget.currency` or `budget.amount`; 404 for an order unknown or of a
  company outside the caller's access). `GET
  /v1/internal-orders/{id}/budget` gives `budget`, `actual`, `remaining`
  (the budget less the actual, negative once exceeded) and `exceeded`
  (the actual is above the budget), each amount with its currency, with
  the order's code and name.
- **`PATCH`, not the plan's `PUT`.** The plan names `PUT` for the budget
  and the settlement rule; the API has no `PUT` (04 §4.2: `GET`, `POST`
  and `PATCH` alone, held by `api` `TestOperations`), and a part of a
  resource changed with `If-Match` is a JSON Merge Patch elsewhere (the
  tenant's auth policy). The paths are the plan's; the body's one field,
  `budget`, is required and replaced whole.
- **The caller's version** is the budget's own, not the order's: `GET`
  answers it as `ETag` and in `version`, 0 for an order whose budget was
  never set, so the first `PATCH` sends `If-Match: "0"`. The order is read
  `FOR UPDATE` for the change, so two changes at one version serialize
  and the second is refused; the order's own version does not move, and a
  budget change does not disturb a release.
- **The actual** is the order's balance in the leading ledger over every
  fiscal year, since the budget is one overall amount: a new method of
  the ledger's port, `ledger.AssignmentBalances.OrderBalance`, read from
  the lines through the order's index (000270); it is the total of `GET
  /v1/internal-order-balances` over the years. Budget:
  `TestInternalOrderBudgetReadBudget` (p95 1 s; 20,001 lines of an order
  among 400,002).
- **Nothing is refused** (plan default 10): a posting beyond the budget
  is accepted, and a budget may be set below the actual.
- **Event** `InternalOrderBudgetChanged` (`budget`, `previous_budget`
  when there was one, `version`); audit action
  `controlling.internal_order.set_budget` on the order, with
  `budget_before` (when there was one), `budget_after` and `currency`.
- **Permission** `controlling.order.budget` (not an approval permission).
- **Decided by default:** setting a budget is a person's (`x-agent:
  false`), as creating and releasing an order are (§1); agents read it.
  Both operations also need `ledger.entry.read`, as the order's balances
  do, because the answer carries the actual, a ledger amount. A budget
  is zero or more, zero included; it may be set on an order in any
  status; it is replaced, never removed; a `PATCH` of the amount already
  set is a change like any other (a new version, audited and published).
- **Walkthrough**: `step_order_budget`, Carla gives `FAIR-<year>` a
  budget below its costs (shown as exceeded, CAD -500.00 remaining),
  corrects it to CAD 5,000.00 and reads CAD 3,500.00 remaining after the
  CAD 1,500.00 posted in `step_internal_order`.

### T60d: an order's settlement rule (migration 000275)
- **Table** `controlling.settlement_rule`: at most one row per order (the
  primary key; `settlement_rule_order`, a foreign key to the order),
  `receiver_cost_center_id` (the ledger's, no foreign key), the audit
  columns and a `version` that only counts the row's replacements (an
  updatable table has one, `platform.touch`); row-level security; never
  deleted. Schema test: `db/internal_order_test.go`
  (`TestSettlementRuleRules`).
- **API**: `PATCH /v1/internal-orders/{id}/settlement-rule` (the plan's
  `PUT`, as for the budget) sets or replaces the receiver (200 with the
  rule; 412 `request.version_mismatch`; 422
  `controlling.settlement_rule_receiver_invalid` on
  `receiver_cost_center_id` with the reason `unknown`, `not_in_company`,
  `not_active` or `not_valid_today`; 404 for an order unknown or of a
  company outside the caller's access). `GET
  /v1/internal-orders/{id}/settlement-rule` gives the receiver's id and
  code with the order's code and name; an order without a rule is
  answered 200 without a receiver, so the read always carries the `ETag`
  the `PATCH` takes.
- **The order's version** is the caller's (the plan: "replaced with the
  order's version"): `If-Match` names it, the order is read `FOR UPDATE`,
  and its version moves with the rule, so of two changes at one version
  the second is refused, and a release and a rule change at one version
  do not both pass.
- **The receiver** is checked when the rule is set: known, of the
  order's company, active (`ledger.AssignmentBalances.CostCenterRefs`)
  and with a period in force today (a new method of the port,
  `CostCenterValidOn`). Today is the company's date in its time zone
  (`config.DocumentDay` over `controlling.Settings` and the endpoints'
  clock, wired in `internal/app`), as center changes are judged
  (T72n4). The check holds no lock: a center change may end the period
  later, and the settlement (T60e) posts to the receiver on its own
  date, where the ledger checks it again.
- **Audit** action `controlling.internal_order.set_settlement_rule` on
  the order, with the receiver's id and code before (when there was one)
  and after. **No event**: the plan adds none for the rule; T60e
  publishes the settlement.
- **Decided by default:** setting the rule needs
  `controlling.order.write` (the plan adds no permission for it) and is
  a person's (`x-agent: false`), as creating an order is (§1); agents
  read it. The receiver may be the order's responsible cost center. The
  rule may be set on an order in any status; it is replaced, never
  removed. A `PATCH` naming the receiver the rule already has is a change
  like any other: both versions move and it is audited, as for the
  budget. The rule shows the receiver's code beside its id, as the order
  shows its responsible cost center (§1, default 4).
- **Walkthrough**: `step_order_settlement`, Carla names CC-1100 as the
  receiver of `FAIR-<year>`; a cost center that is none and a change at
  the replaced version are refused.

### T60e: an order settled and closed (migrations 000280-000282)
- **The journal takes controlling's entries.** `ledger.journal_entry`'s
  list of source contexts gains `controlling` (000280 replaces the check
  `NOT VALID`; 000281 validates it partition by partition, as T60b's
  check was), and the API's open enumerations of `source_context` name
  it. Schema test: `db/internal_order_test.go`
  (`TestJournalSourceControlling`).
- **Table** `controlling.order_settlement` (000282): the order (foreign
  key), its company, the fiscal year and period settled up to, the
  posting date, the receiver, the journal entry (once,
  `order_settlement_entry_once`) with its document number, the amount
  moved in minor units of the company's currency and the number of
  accounts; row-level security; insert-only (no `UPDATE` or `DELETE` is
  granted). The order's status gains `closed`, from `released` alone and
  for good (`internal_order_lifecycle`). Schema test:
  `TestOrderSettlementRules`.
- **The ledger's port** (the files touched: `ports.go`,
  `assignmentbalances.go`, `assignment.go`, `journal.go`).
  `ledger.PostingLine` gains `InternalOrderID` and `ledger.Postings` a
  `CostObjects` field, which `internal/app` wires for the controlling
  context alone; a line naming an order is checked as a manual entry's
  is, and without the port it is an error. A new read,
  `ledger.AssignmentBalances.OrderAccountBalances`, gives the order's
  balance per account, the accounts whose balance is not zero in account
  number order, over every period up to one named (earlier years
  included) or over all. `ledger.CostOrder` gains `Closed`: a line naming
  a closed order is refused with the reason `closed` (422
  `ledger.internal_order_invalid`).
- **Settlement** (`POST /v1/internal-orders/{id}:settle`, body
  `fiscal_year` and `fiscal_period`): the order is read `FOR UPDATE`; it
  must be released (409 `controlling.internal_order_not_released`, 409
  `controlling.internal_order_closed`) and have a rule (409
  `controlling.settlement_rule_missing`); the period is a regular posting
  period of the company's year (`ledger.Calendar.Periods`; 422
  `ledger.no_fiscal_period`, 422 `controlling.period_not_regular`). The
  unsettled balance is the order's balance per account up to the period.
  With none, nothing is posted, kept or published and the answer says
  `settled: false`. Otherwise one entry is posted through
  `ledger.Postings.Post` (`source_context` `controlling`, document type
  `SA`, local currency, dated the period's last day, its source document
  the settlement): per account, in account number order, the order
  credited with its balance and the receiver debited with it. The entry
  balances per account, so each account's balance is unchanged. The
  settlement is kept, audited (`controlling.internal_order.settle`) and
  published (`InternalOrderSettled`); the answer carries it with its
  entry's id and number. Because the settlement's own lines are in the
  period, the order's balance up to it is zero afterwards and a second
  settlement of that period posts nothing; a cost posted later into a
  settled period is unsettled again and moves with the next settlement.
  A period **before** the one the order was last settled up to is
  refused (409 `controlling.settlement_period_before_last`, review round
  1): that settlement's credit is dated its own period, so the balance up
  to an earlier period still holds what it moved and settling it would
  move the same cost twice. The last period is read from the order's
  settlements under the order's lock.
- **`GET /v1/internal-orders/{id}/settlements`**: the order's
  settlements, latest first, by cursor (`posting_date`), each with the
  receiver's code, the amount with its currency and the entry.
- **Close** (`POST /v1/internal-orders/{id}:close`, `If-Match` the
  order's version): the order is read `FOR UPDATE`, must be released,
  and its balance must be zero on every account over every year (409
  `controlling.internal_order_not_settled`, naming an account and its
  balance); it moves to `closed` once, audited
  (`controlling.internal_order.close`) and published as
  `InternalOrderChanged` (`closed`).
- **A closed order takes no posting**: a line naming it is refused (the
  reason `closed`), and so is the reversal of an entry that posted to it
  (409 `ledger.internal_order_closed`): a reversal copies its original's
  order without deriving it again (§2), so `postAll` now holds the orders
  a reversal's lines carry `FOR SHARE` and refuses a closed one; its
  balance was zero when it was closed and nothing settles it afterwards.
- **The lock order** (T60b's review asked for it to be settled here). A
  posting takes its period statuses `FOR SHARE`, then the orders its
  lines name `FOR SHARE`, then its centers, then the number range
  (`postAll`). A settlement takes its order `FOR UPDATE` first and then
  posts, so inside it the same order follows: period statuses, the order
  again (its own lock), centers, number range. A close takes the order
  `FOR UPDATE` and nothing after it but its own update. The order stays
  acyclic: the only locks a posting can hold while it waits for an order
  are its period statuses, `FOR SHARE`, which the settlement takes `FOR
  SHARE` too, and a new `FOR SHARE` does not queue behind a period
  close's waiting `FOR UPDATE` (03 §3.7, entry locks); a posting never
  holds a center lock or the number range while it waits for an order,
  since it takes them after. A settlement therefore never waits for a
  posting that waits for it. What the lock gives: a posting to the order
  is either committed before the settlement reads the balance (and
  moved) or waits for the settlement (and stays unsettled until the
  next); a posting after a close finds the order closed; two settlements
  never move one balance. Proved by
  `TestInternalOrderSettlementLockOrder` (a posting held waiting for the
  order while the settlement posts) and `TestInternalOrderSettledOnce`.
- **Not a report read**: the settlements are a plain listing of a
  table by its index, so they get no budget test (07 §7.7 item 7).
- **Permission** `controlling.order.settle` (not an approval
  permission), for settling and for closing.
- **Decided by default:**
  1. A settlement names a fiscal year and period, and its entry is dated
     the period's last day (as a depreciation run's, ADR-0057 §7).
  2. `:settle` takes `If-Match` (every custom method does, 04 §4.7): the
     order's version, which moves with its rule, so an order whose
     receiver was replaced since the caller read it is refused (412). A
     settlement does not move the version.
  3. Settling and closing are a person's (`x-agent: false`), as the
     other order writes (§1), under the one permission the plan adds.
     Settling, closing and reading settlements also need
     `ledger.entry.read`, since they show ledger amounts, as the budget
     does (a close's refusal names the balance left).
  4. The receiver is checked on the period's last day before anything is
     posted (409 `controlling.settlement_receiver_not_valid`: replace
     the rule); a receiver locked for actual costs, a closed period and
     every other refusal of the entry are the ledger's own problems.
  5. A credit balance is settled as one: the amount is negative.
  6. Only a released order is closed; one never released is not.
  7. The order's line keeps the profit center and segment of the order's
     responsible cost center and the receiver's line takes the
     receiver's, so a settlement to a cost center of another profit
     center moves the cost between profit centers.
  8. A settlement is not reversed (plan, Later): the ledger refuses to
     reverse an entry another context posted. Since T60i the order's
     latest settlement is reversed through its own path (As built, T60i).
  9. An order is settled up to the period of its last settlement or a
     later one, never an earlier one (SAP's settlement likewise does not
     go back before the last settlement period; stated from memory, for
     the specialist to confirm). Once that period is closed in the
     ledger, a cost posted later is settled up to a later, open period,
     the next fiscal year's if need be.
- **Known limits, for a specialist** (question 2 below): the entry is in
  local currency and its group amount is converted at the settlement
  date's rate, so an order's balance in group currency need not be zero
  after settlement when rates moved since its costs were posted; and the
  balance settled is the leading ledger's, posted to every ledger the
  company keeps, so a cost posted to an order in one ledger alone is not
  settled ledger by ledger.
- **Walkthrough**: `step_order_settlement` extended: the unsettled order
  cannot be closed; Carla settles `FAIR-<year>` up to the current period
  (CAD 1,500.00 to CC-1100 on account 510000, the entry's two lines
  shown), the order's balance is zero and CC-1100's report shows the
  cost; settling again posts nothing; the order is closed and a posting
  to it is refused (`closed`).

### T60f: a distribution cycle run (migration 000283)
- **Tables.** `controlling.allocation_cycle`: a company's cycle with a
  code unique in it (`allocation_cycle_code_once`), a name, a `kind`
  (`distribution` alone) and its sender cost center; it keeps its company,
  code, kind and sender (`allocation_cycle_identity`).
  `controlling.allocation_receiver`: a cycle's receivers in their order,
  each cost center once (`allocation_receiver_once`) with its share in
  basis points (a percentage with two decimals); insert-only. Two deferred
  constraint triggers hold, when the transaction commits, that a cycle's
  shares add up to 10,000 basis points and that no receiver is the sender
  (`allocation_receiver_shares_whole`, `allocation_receiver_not_sender`).
  `controlling.allocation_run`: a run of a cycle for a fiscal period with
  its posting date, journal entry (once), document number, the amount
  moved and the number of accounts; one per cycle and period
  (`allocation_run_once`); insert-only. Row-level security on all three;
  the centers and the entry are the ledger's, without foreign keys.
  Schema test: `db/allocation_test.go` (`TestAllocationRules`).
- **Shaped for T60g.** An assessment is a further `kind` of the same
  cycle: T60g widens the kind's check and adds the assessment account to
  `allocation_cycle` (required exactly for that kind); receivers, runs,
  the operations and the events stay as they are, `kind` already on the
  cycle, the run and both events. The run's lines are built by
  `distributionLines` alone, so an assessment adds its own beside it.
- **API.** `POST /v1/allocation-cycles` (201; 409
  `controlling.allocation_cycle_exists`; 422
  `controlling.allocation_cycle_invalid`, naming every field that cannot
  stand: `kind` `unsupported`; `sender_cost_center_id` and
  `receivers[i].cost_center_id` `unknown`, `not_in_company`, `not_active`,
  `is_sender`, `duplicate`; `receivers[i].percentage` `invalid`;
  `receivers` `not_100`), `GET /v1/allocation-cycles` (filters
  `legal_entity_id`, `code`, `kind`, `sender_cost_center_id`; by `code`),
  `GET /v1/allocation-cycles/{id}`, `POST /v1/allocation-cycles/{id}:run`
  (body `fiscal_year`, `fiscal_period`; `If-Match` the cycle's version),
  `GET /v1/allocation-runs` (filters `legal_entity_id`,
  `allocation_cycle_id`, `fiscal_year`, `fiscal_period`; latest first by
  `posting_date`), `GET /v1/allocation-runs/{id}`. Cycles and runs show
  their centers' codes and the run its cycle's code, name and kind, its
  amount with its currency and its entry's id and number.
- **A run** holds every cycle of its sender `FOR UPDATE` (the cycle
  itself among them, locked in id order after a first read without a
  lock that names the sender, which a cycle keeps) before it looks for a
  run and reads the costs, so the runs of one sender follow one another:
  two runs of a cycle serialize, and two cycles of one sender never both
  read a cost and both move it (review round 1; proved by
  `TestDistributionRunsOfOneSender`). A period the cycle was already run
  for is refused (409
  `controlling.allocation_run_exists`, naming the run's entry), and the
  database holds it. The sender's costs of the period are the ledger's
  actuals of the center (`ledger.AssignmentBalances.CostCenterActuals`,
  what the cost center report shows, read page by page), less the
  accounts that are no primary cost accounts and those whose cost is zero
  (a new read of the port, `CostAccounts`: number and whether primary
  cost), in account number order. Per account the sender is credited
  with its cost and each receiver, in the cycle's order, debited with its
  share on the same account; the shares are the cost times each
  receiver's basis points over 10,000, divided by `money.Allocate`
  (largest remainder), so they add up to the cost to the minor unit and
  the entry balances per account; a share that rounds to nothing has no
  line. The entry is posted through `ledger.Postings.Post`
  (`source_context` `controlling`, document type `SA`, local currency,
  dated the period's last day, its source document the run). The run is
  kept, audited (`controlling.allocation_cycle.run`) and published
  (`AllocationRunPosted`). An Idempotency-Key replay answers the same.
- **Events** `AllocationCycleChanged` (`created`, with the receivers and
  their percentages) and `AllocationRunPosted`; audit actions
  `controlling.allocation_cycle.create` and `.run`.
- **Permissions** `controlling.allocation.read`, `.write`, `.run` (none
  an approval permission).
- **Not a report read**: the runs are a plain listing of a table, so
  they get no budget test (07 §7.7 item 7).
- **Decided by default:**
  1. A sender without primary costs in the period posts nothing and
     **keeps no run** (`posted: false`): a run is not reversed, so a kept
     empty run would close the period to the cycle for good.
  2. A percentage is above 0 and at most 100 with up to two decimals,
     kept as integer basis points; no float touches an amount.
  3. A cycle has 1 to 100 receivers, none of them the sender, each once.
  4. A cycle, once created, is not changed or deleted in the first
     version (the event is named for the changes to come); its `version`
     is the `If-Match` of `:run`, as every custom method takes one.
  5. Defining and running a cycle are a person's (`x-agent: false`), as
     the order writes are (§1); agents read cycles and runs. Running and
     reading runs also need `ledger.entry.read`, since they show ledger
     amounts.
  6. The centers are checked active when the cycle is defined and valid
     on the period's last day when it is run (409
     `controlling.allocation_center_not_valid`, naming the center); a
     center locked for actual costs, a closed period and every other
     refusal of the entry are the ledger's own problems.
  7. A credit balance on a cost account moves as one (negative shares).
     Revenue posted to the sender stays on it.
  8. A cost posted to the sender in a period after the cycle's run of
     that period stays on the sender (no second run, no reversal in the
     first version); it is not picked up by a later period's run.
  9. Two cycles may name the same sender; their runs follow one another
     (the lock above), and the second run of a period finds what the
     first left (nothing, unless costs were posted since). A receiver of
     one cycle that is the sender of another running at the same moment
     keeps the share it receives after its own run, as any cost posted
     after a run does (8).
  10. Each receiver's line takes the receiver's profit center and
      segment, the sender's line the sender's, as a settlement's do.
- **Known limits, for a specialist** (question 2): as for a settlement,
  the entry's group amounts are converted at the run date's rate, and the
  leading ledger's costs are moved in every ledger the company keeps.
- **Walkthrough**: `step_distribution` (Step 52): Sam sets up CC-1200
  (shared services) and CC-1300, Alex posts CAD 999.99 to CC-1200, Carla
  defines the cycle `SHARED` (CC-1100 60 %, CC-1300 40 %; percentages
  short of 100 are refused) and runs it for the current period: CAD
  599.99 and 400.00 on account 510000, the sender's cost gone, the
  centers' reports showing the shares; a second run is refused.

### T60g: an assessment cycle run (migration 000284)
- **The configuration** (`internal/config/controlling.go`) accepts
  `cost_element: secondary`, on an expense account alone
  (`config.CostElementSecondary`; `Account.CostElementProblem`, which
  country packs check their accounts with too). A secondary cost element
  is refused wherever the company names an account something other than
  an allocation posts to: the accounts of automatic postings
  (`Company.AutomaticAccounts`: account determination, tax codes and
  their components, withholding taxes, the revaluation's accounts, house
  banks, statement posting rules), an asset class's depreciation and loss
  accounts, a default assignment (which was already for primary cost
  accounts alone), and with `open_items`. Reconciliation accounts and
  revalued accounts are balance sheet accounts by their own rules, so
  none of them is one.
- **The ledger's account** (migration 000284; `internal/ledger`:
  `secondaryaccounts.go`, new; `setup.go`). The check
  `gl_account_cost_element` allows `secondary` on an expense account. An
  account is a secondary cost element **from its creation and stays
  one**: a trigger refuses an update that turns an account's cost element
  to or from `secondary` (`gl_account_secondary_kept`), as only a new
  account becomes an asset reconciliation account (ADR-0057 §3). An
  existing account may hold lines other contexts posted, or take one in
  flight while it is turned; a secondary one turned into a primary cost
  account would pass its assessments off as primary costs to the next
  run. `ledger.Setup.Check` reports both on submission
  (`checkSecondaryNew`); the activation is refused by the trigger (409
  `ledger.secondary_account_not_new`). A secondary cost element the chart
  no longer has is deactivated, as any account.
- **The ledger's posting rule** (`internal/ledger`: `secondaryaccounts.go`,
  `journal.go`, `assignment.go`). A line on a secondary cost element is
  posted only in an entry whose `source_context` is `controlling`:
  `ledger.check_line`, the trigger every journal line passes, refuses
  every other (`journal_line_secondary_account`), and the posting paths
  refuse it first, naming the line (422 `ledger.secondary_account`,
  `lines[i].account_id`, code `secondary_cost_element`; `refuseSecondary`
  in `prepare`, which manual entries, parked entries, entry templates and
  every caller of `ledger.Postings` pass). Controlling's own line on it
  names a cost center (422 `ledger.cost_center_required`: the account has
  no default one), which is validated as a primary cost line's is: valid
  on the posting date and **not locked for actual costs** (422
  `ledger.cost_center_invalid`, `locked_for_costs`). Its profit center
  and segment derive from that cost center. A line on it naming an
  internal order is refused as before (`not_a_cost_account`, §2). Schema
  test: `db/secondary_account_test.go` (`TestSecondaryCostElements`).
- **The ledger's port** (`assignmentbalances.go`). `CostAccounts` takes
  the legal entity and reads the accounts set up in it, each with whether
  it is a primary cost account, a secondary cost element and active.
- **The cycle** (migration 000284). `controlling.allocation_cycle.kind`
  may be `assessment`, and the cycle then names its
  `assessment_account_id` (the ledger's, no foreign key), a distribution
  none (`allocation_cycle_assessment_account`); the cycle keeps it
  (`allocation_cycle_identity`). Schema test: `db/allocation_test.go`.
  `POST /v1/allocation-cycles` takes `assessment_account_id`: required
  with `assessment` (`required`), an active secondary cost element set up
  in the cycle's company (`unknown`, `not_secondary`, `not_active`), and
  refused with `distribution` (`not_allowed`), each a field error of 422
  `controlling.allocation_cycle_invalid` beside the others. The cycle,
  its audit record and `AllocationCycleChanged` show the account's id and
  number. The account is checked when the cycle is defined; at a run, an
  account deactivated or blocked since is the ledger's refusal of the
  entry.
- **A run of an assessment** (`allocationrun.go`). The sender's costs are
  read as a distribution reads them: its primary costs of the period per
  account, from the leading ledger. Their total is what the run charges.
  One entry, all on the assessment account, credits the sender with the
  total and debits each receiver, in the cycle's order, with its share:
  the total times the receiver's basis points over 10,000, divided by
  `money.Allocate` (largest remainder), so the shares add up to the total
  to the minor unit and the entry balances on the account; a share that
  rounds to nothing has no line. The entry is posted as a distribution's
  (`source_context` `controlling`, document type `SA`, local currency,
  dated the period's last day, header text `Assessment <code>`). The
  sender's primary costs stay on their accounts. The run's `amount` is
  the total and its `account_count` the number of the sender's accounts
  whose costs it charged. Everything T60f decided for a run holds: the
  locks, one run per cycle and period, `If-Match`, the permissions,
  people only, the centers' validity on the posting date, the events.
- **A sender assessed for a period is not run for it again** (409
  `controlling.allocation_sender_assessed`, naming the assessment's cycle
  and entry), by the same cycle (409 `controlling.allocation_run_exists`
  first), another assessment or a distribution of that sender: the
  primary costs are still on the sender, and the next run would read and
  charge them again. T60f's "the second run finds what the first left"
  holds for distributions, which leave nothing; the check is made under
  the lock on the sender's cycles, so no such run is under way (proved by
  `TestAssessmentRunsOfOneSender`). A distribution first and an
  assessment after it is allowed: the assessment charges what was posted
  to the sender since, or nothing.
- **What a secondary cost element is refused for, and how it reads.**
  1. *Opening balances and migration loads*: refused; a migration run's
     entries (`integration`) are not controlling's, and the account has
     no balance to load. The SAP configuration draft does not take SAP's
     secondary cost elements over (unchanged: a note for the reviewer,
     `internal/delivery/sapconfig`).
  2. *Tax*: no tax code's account, and no line on it carries a tax code,
     since controlling's entries name none.
  3. *Foreign currency*: not revalued, and not an account a revaluation
     posts to. The entry is in local currency; its group amounts are
     converted at the run date's rate (the known limit of T60e and T60f).
  4. *Year-end carry-forward*: a profit and loss account, so its balance
     would go to the year's result; the balance is zero in the company,
     so it adds nothing and nothing is carried.
  5. *Financial statements*: in a company's trial balance it shows equal
     debits and credits and a balance of zero, and adds nothing to the
     result. In group reporting it is mapped to a group account like
     every account of a company in a group (ADR-0059 §3) and adds zero.
     By profit center or segment it need not net to zero: an assessment
     from a center of one profit center to a center of another moves the
     cost between them, as a settlement does (T60e, default 7).
  6. *Cost center reports* (`GET /v1/cost-center-balances`, plan against
     actual): the sender shows its primary costs on their accounts and
     the credit on the assessment account, the receivers their debits on
     it. The reports' queries are unchanged.
  7. *Internal orders and settlement*: no line on a secondary cost
     element names an order, and only cost centers receive in T60f and
     T60g, so an order never carries an assessment's line and a
     settlement, which moves an order's balance per account, never moves
     one.
  8. *Other contexts*: the ledger's reads of an account another context
     may be given to post to answer no for it, as they do for a
     reconciliation account and the GR/IR account
     (`ledger.Accounts.IsPostable`, `CloseAccounts.Accounts`,
     `AssetReads.OffsetAccount`; files `ports.go`, `closeparked.go`,
     `assetreads.go`; review round 1), so a requisition, order, supplier
     or customer invoice item, an accrual proposal and an asset's offset
     on it are refused when they are entered, by each context's own
     problem. Whatever still reaches a posting is refused by the ledger
     (422 `ledger.secondary_account`).
- **Decided by default:**
  1. A secondary cost element is an expense account (the chart's types
     have no "secondary costs"), new when it becomes one, and stays one.
  2. Only controlling posts to it; a migration run does not.
  3. A cost center's lock for actual costs refuses an assessment's line,
     on the sender and on a receiver.
  4. An assessment charges the sender's **primary** costs only: what
     other cycles charged to the sender on a secondary cost element is
     not passed on (iterative cycles are in the plan's "Later"), so a
     receiver's own distribution or assessment does not move what it
     received by assessment.
  5. Costs that add up to nothing (a debit on one account, a credit of
     the same amount on another) post nothing and keep no run, as a
     sender without costs (T60f, default 1). A credit total is charged
     as one (negative shares), as for a distribution (T60f, default 7).
  6. A sender assessed for a period is not run for it again (above). A
     cost posted to it in the period afterwards stays on it (T60f,
     default 8).
  7. One assessment account per cycle, entered when the cycle is
     defined; several cycles may name the same account.
- **Gaps for the product owner** (not in the plan's lists, not built):
  the accounts API does not show an account's cost element, so a client
  finds the assessment account in the configuration document; a run and
  its event name the cycle's kind but not the assessment account, which
  the cycle and the run's entry show (review round 1, a nit); the SAP
  configuration draft does not take over SAP's secondary cost elements
  or cycles.
- **Walkthrough**: `step_assessment` (Step 53): Ada adds account 6990, a
  secondary cost element, through a governed change; Sam sets up CC-1400
  (facilities), Alex posts CAD 1,000.01 of rent to it, and a manual entry
  on 6990 is refused; Carla defines the cycle `FACILITIES` (CC-1100 70 %,
  CC-1300 30 %; without its account it is refused) and runs it for the
  current period: CAD 700.01 and 300.00 on account 6990, the sender
  credited with 1,000.01 there and its rent still on account 510000, the
  centers' reports showing the assessment account's lines; a second run
  and a distribution of the same sender are refused.

### T60h: budget supplements and returns, and availability control (migration 000357)
The order budget variants of plan-depth-1 §T60h. SAP S/4HANA is the
reference, stated from memory for the specialist to confirm: a budget
supplement (KO24) and return (KO25) change the current budget, and the
availability control of a budget profile has tolerance limits per
activity group, each a usage percentage with an action (warning, warning
with mail to the person responsible, error).
- **Table** `controlling.order_budget` gains `warn_percent` and
  `refuse_percent` (each 1-999, the warning below the refusal); a new
  insert-only table, `controlling.order_budget_change`, keeps one row per
  version of a budget from T60h on (budgets set before have no row for
  their earlier versions: the amounts they replaced were never kept).
  Schema test: `db/internal_order_test.go` (`TestOrderBudgetChangeRules`).
- **API**: `POST /v1/internal-orders/{id}/budget-changes` (`kind`
  `supplement` or `return`, a positive `amount` in the company's
  currency, an optional `text` of up to 200 characters; `If-Match` the
  budget's version; 201 with the change and the budget's new version as
  `ETag`); `GET` on the same path lists the versions, latest first
  (cursor over `version`). The budget's `PATCH` takes
  `availability_control` beside `budget` (each optional, at least one;
  null removes the control; an order without a budget needs `budget`),
  and its read adds `consumed_percent` (absent for a budget of zero),
  `availability_control` and `availability` (`within`, `above_warning`,
  `above_refusal`).
- **Consumption** is the order's actual costs over every year, the
  leading ledger's balance of its lines (the same figure as the read's
  `actual`), plus what the posting adds. Commitments are not counted:
  orders on purchase requisitions and orders are in the order master's
  "Later" and do not exist yet; once they do, they count here.
- **The check** is a second method of `ledger.CostObjects`, `Consume`,
  asked by the ledger's `assignOrders` after the orders are held, for the
  orders a posting debits on balance (the local amounts of its lines on
  the order total more than zero), when the posting reaches the leading
  ledger: the actual is the leading ledger's, so an entry in parallel
  ledgers alone is not checked (review round 1). The ledger draws the
  posting group's entry ids before it asks, and passes the leading
  entry's id. Controlling holds the budgets that
  have a control `FOR UPDATE` in order id order, reads the actual under
  that lock and returns the first order above its refusal limit, which
  the ledger refuses on the first line naming it (422
  `ledger.internal_order_invalid`, reason `budget_exceeded`); an order
  above its warning limit is published as `InternalOrderBudgetWarned`
  (every such posting, not only the first to cross the limit), naming
  the leading entry (`journal_entry_id`), and posted. "Above" is strict: a consumption equal to a limit is within
  it (`money.AbovePercent`, exact in big integers).
- **The lock order** extends T60e's: period statuses `FOR SHARE`, orders
  `FOR SHARE`, the orders' budgets `FOR UPDATE`, centers, number range.
  A budget change takes the order `FOR UPDATE` and then its budget, so it
  never holds the budget while a posting holds the order; two postings to
  one order wait on the budget and the second reads the first's lines
  (`TestInternalOrderAvailabilitySerialized`). A settlement holds its
  order `FOR UPDATE` and credits it, so it never asks.
- **A return** is refused below the order's actual costs (or below zero
  for an order with a credit balance) (409
  `controlling.order_budget_return_too_large`, naming what may be
  returned): budget that is used is not returned (SAP likewise, from
  memory). A `PATCH` may still set any budget of zero or more, below the
  actual included, as T60c built.
- **Events and audit**: `InternalOrderBudgetChanged` gains `kind`, the
  limits after the change and the text; audit actions
  `controlling.internal_order.supplement_budget` and `.return_budget`
  beside `.set_budget`, each with the kind, the amounts and the limits
  before and after. The warning is published, not audited: it changes
  nothing of the order's, and the ledger audits the posting.
- **Decided by default:**
  1. The limits are per order budget, not in a budget profile per order
     type (order types are in the order master's "Later") nor per
     activity group (postings are the only activity there is).
  2. A posting that lowers an order's consumption (a credit, a
     settlement) and a reversal (which copies its original and is never
     derived again, §2) are never refused or warned for the budget; a
     budget lowered below the consumption, or a limit lowered, shows
     `above_refusal` without refusing anything already posted.
  3. The warning is an event, not a part of the posting's answer
     (`JournalEntry` is the ledger's and carries no warnings); a warning
     on the answer is in the "Later" list.
  4. Supplements and returns are a person's (`x-agent: false`), under
     `controlling.order.budget`, and need `ledger.entry.read` as the
     budget's `PATCH` does; reading the history needs
     `controlling.order.read` alone, since it shows no ledger amount.
  5. A supplement or return needs a budget set (409
     `controlling.order_budget_missing`); its text is optional.
  6. A budget of zero with a control refuses or warns of any cost.
- **Walkthrough**: `step_order_budget` extended: Carla supplements
  `FAIR-<year>`'s budget by CAD 1,000.00 and returns CAD 2,000.00 (a
  return of CAD 3,000.00 is refused: CAD 2,500.00 may be returned), gives
  it a warning limit of 30 % and a refusal limit of 100 % (the order at
  37.50 %, `above_warning`), lists its five versions; Alex's CAD 2,600.00
  posting to the order is refused (`budget_exceeded`).

### T60i: a settlement reversed (migration 000358)
The settlement variant of plan-depth-1 §T60i. SAP S/4HANA's KO88 in
reversal mode is the reference, stated from memory for the specialist to
confirm: it reverses the last settlement run of a period, and an earlier
run only once the later ones are reversed.
- **Table** `controlling.order_settlement_reversal` (000358): one row per
  reversed settlement (primary key; a foreign key to the settlement), the
  reversal's entry (once) and its number; insert-only. Schema test:
  `TestOrderSettlementReversalRules`.
- **API**: `POST /v1/internal-orders/{id}/settlements/{settlement_id}:reverse`
  (`controlling.order.settle` and `ledger.entry.read`, `x-agent: false`,
  `If-Match` the order's version, which the reversal does not move; 200
  with the settlement and its reversal). `InternalOrderSettlement` gains
  `reversal_journal_entry_id`, `reversal_journal_entry_number`,
  `reversed_at` and `reversed_by`, also in the listing. Event
  `InternalOrderSettlementReversed`; audit action
  `controlling.internal_order.reverse_settlement`.
- **The reversal** is the ledger's (`ledger.Postings.Reverse`, the
  settlement's entry reversed in every ledger it was posted to) on the
  settlement's own posting date, so the settled period must still be
  open (409 `ledger.period_not_open`); the lines copy the order and the
  receiver, so the order's balance per account is what it was before
  the settlement and the receiver's report gives the cost back.
- **Refused**: a settlement that is none of the order's (404), an order
  not released or closed (409, as for settling), a settlement reversed
  already (409 `controlling.settlement_reversed`), and one that is not
  the order's latest settlement in force (409
  `controlling.settlement_not_latest`; latest by creation, which among
  the settlements in force is also latest by period). Both are read under
  the order's lock, so two reversals serialize and the second is refused
  (`TestInternalOrderSettlementReversedOnce`).
- **Settling after a reversal**: `notBeforeLastSettlement` reads only
  settlements in force, so the order may be settled again up to the
  reversed one's period or any period not before the last one in force.
- **The ledger's `:reverse`** of a controlling entry names the path
  (409 `ledger.entry_owned_elsewhere`): a settlement is reversed here, so
  that its reversal is kept; a cycle run's entry is not reversed (since
  T60k it is, by `allocation-runs/{id}:reverse`).
- **The lock order**: the settlement's entry lock first (a new port
  method, `ledger.Postings.LockEntries`, exclusive, as the ledger's
  reversal takes it), then the order `FOR UPDATE`, then the ledger's
  reversal (the entry lock again, held already; period statuses; the
  order `FOR SHARE`, its own; the number range). The ledger's reversal of
  a manual entry naming the order takes the entry lock and then the
  order `FOR SHARE`, the same order, so the two cannot wait for each
  other in a cycle when their entries share a lock bucket. While the
  reversal waits for the entry lock it holds nothing of the order's: a
  posting to the order goes through
  (`TestInternalOrderSettlementReversalLockOrder`).
- **Decided by default:**
  1. The reversal is dated the settlement's own posting date, never a
     later one: reversing into a later open period, when the settled
     one is closed, is in the plan's "Later".
  2. Only the latest settlement in force is reversed; earlier ones
     after it (SAP likewise, from memory).
  3. Reversing is a person's under `controlling.order.settle` (the plan
     adds no permission), as settling is.
  4. A closed order's settlement is not reversed: closing needed a zero
     balance, and a reversal would leave a closed order holding costs.
- **Walkthrough**: `step_order_settlement` extended: after settling
  `FAIR-<year>`, Carla reverses the settlement (the order's totals CAD
  3,000.00 debit, 1,500.00 credit, 1,500.00 balance; CC-1100's report
  back where it was), a second reversal is refused, she settles the
  order again (CC-1100 shows the CAD 1,500.00 once) and the listing
  shows both settlements, the first reversed; the order is then closed.

### T60j: receiver shares from statistical key figures (migrations 000385-000386)
The allocation variant of plan-depth-3 §T60j. SAP S/4HANA is the
reference, stated from memory for the specialist to confirm: statistical
key figures (KK01) of a controlling area with a unit, their values
posted per cost center and period (KB31N), totals values adding up
within a period, and a cycle segment's receiver rule "variable portions"
taking the receivers' tracing factors from a key figure's actual values.
- **Tables** (000385): `controlling.statistical_key_figure` (a company's,
  code unique in it, a name, a unit of measure of `ref.unit_of_measure`;
  it keeps its company, code and unit, `statistical_key_figure_identity`),
  `controlling.statistical_key_figure_posting` (a key figure's posting
  for a fiscal year and period of its company; insert-only) and
  `controlling.statistical_key_figure_value` (a posting's value per cost
  center, once, numeric(20,6), not zero; insert-only). A cycle gains
  `share_basis` (`fixed_percentages`, the default every cycle before
  has, or `statistical_key_figure`) and `statistical_key_figure_id`,
  exactly by key figure and a key figure of the cycle's company (a
  foreign key, the key figure being controlling's own); the receivers of
  a cycle by key figure hold no `share_bp`, and the deferred rule of
  000283 reads the basis (`allocation_receiver_shares_whole` on fixed
  percentages, `allocation_receiver_shares_by_basis` by key figure). The
  cycle's new constraints are added `NOT VALID` and validated by 000386.
  Schema tests: `db/key_figure_test.go` (`TestStatisticalKeyFigureRules`,
  `TestKeyFigureCycleRules`).
- **API**: `POST /v1/statistical-key-figures`, `GET` (list by `code`,
  filters `legal_entity_id`, `code`), `GET /v1/statistical-key-figures/{id}`,
  `POST /v1/statistical-key-figures/{id}/postings` (201 with the posting
  and its lines, each value as the column keeps it), `GET
  /v1/statistical-key-figures/{id}/values` (a period's value per cost
  center in the order of the center's id, cursor paged, with the `total`
  of every page); permissions `controlling.key_figure.read` and `.write`.
  `POST /v1/allocation-cycles` takes `share_basis` and
  `statistical_key_figure_id`; a cycle shows both and the key figure's
  code, and its receivers' `percentage` only on fixed percentages (the
  property became optional, oasdiff's warning, recorded in
  `api/breaking-accepted.txt` all the same). Events `StatisticalKeyFigureChanged`,
  `StatisticalKeyFigurePosted`; `AllocationCycleChanged` .v2 for every
  cycle, with `share_basis` and the key figure, beside .v1, published for
  a cycle by fixed percentages alone (.v1 requires a percentage per
  receiver; ADR-0041) until 2027-11-18. Audit actions
  `controlling.statistical_key_figure.create` and `.post`.
- **A run by key figure** reads, for its receivers, the sums of the key
  figure's values in the period run, exact (numeric text read as
  `big.Rat`, never a float), after the sender's costs and only when there
  is something to charge (a sender without costs posts nothing, as
  before). Each amount is split by each receiver's value over the
  receivers' total with `money.Allocate`, so the shares add up to it to
  the minor unit; a receiver without a value takes nothing. The values
  used are in the run's audit record (`key_figure_values`). The values
  are read without a lock: postings only add rows, and a value posted
  after the run's read is not charged by that run, as a cost posted after
  a run stays on the sender (T60f, default 8).
- **Decided by default:**
  1. Values are totals values per period (SAP's totals values): a
     posting adds to what was posted before, a correction is a further
     posting with a negative value; fixed values carried to later
     periods are in the plan's "Later".
  2. A posting names active cost centers of the key figure's company,
     each once, in a regular period of its fiscal year; a period is not
     locked for key figure postings in the first version ("Later").
  3. A negative value of a receiver in the period refuses the run (409
     `controlling.allocation_key_figure_negative`), and so do values that
     add up to nothing (409 `controlling.allocation_key_figure_missing`):
     no share can be taken from them, and posting nothing silently would
     leave the costs on the sender unnoticed.
  4. The sender's own value is not read: only the receivers' values
     share the costs.
  5. A key figure is not changed or deleted in the first version, as a
     cycle; defining one and posting its values are a person's
     (`x-agent: false`) under `controlling.key_figure.write`, reading
     needs `controlling.key_figure.read`; the values are no ledger
     amounts, so no `ledger.entry.read` is asked.
  6. A cycle stays one segment: several segments or senders in a cycle
     are in the placeholder.
- **Rolling update**: the previous version scans a receiver's share as
  not null, so a cycle by key figure defined while it still serves fails
  its reads there until the update completes (minutes); nothing is
  written wrongly.
- **Walkthrough**: `step_distribution` extended (`key_figure_shares`):
  Carla defines `EMPL` (unit EA), posts 4 for CC-1100 and 1 for CC-1300
  and corrects CC-1100 by -1 (values 3 and 1, total 4), defines
  `SHARED-EMP` from CC-1200 by the key figure (a receiver with a
  percentage refused), Alex posts CAD 100.01 to CC-1200 and the run
  splits it CAD 75.01 and 25.00.

### T60k: fixed amounts per receiver, and an allocation run reversed (migrations 000387-000389)
The allocation variants of plan-depth-3 §T60k. SAP S/4HANA is the
reference, stated from memory for the specialist to confirm: a cycle
segment's sender rule "fixed amounts" charges the receivers amounts
entered in the segment whatever the sender's posted costs; a cycle run
is reversed for its period (KSU5/KSV5, reversal), after which the cycle
may be run for the period again.
- **Fixed amounts** (000387): `share_basis` `fixed_amounts`, an
  assessment's alone (`allocation_cycle_fixed_amounts`); each receiver
  holds its `amount` in minor units of the company's local currency,
  above zero (`allocation_receiver_amount`), and no share; the deferred
  rule requires an amount on every receiver of such a cycle and none on
  another (`allocation_receiver_shares_by_basis`,
  `allocation_receiver_shares_whole`). `POST /v1/allocation-cycles` takes
  `receivers[i].amount` (`required`, `not_allowed`, `.currency` and
  `.amount` `invalid`; amounts whose total no amount holds, `receivers`
  `too_large`; a distribution by fixed amounts, `share_basis`
  `not_allowed`), and the cycle, its audit record and
  `AllocationCycleChanged` .v2 show each receiver's amount with its
  currency. A run reads no costs: one entry on the assessment account
  credits the sender with the amounts' total and debits each receiver
  with its amount, posted whatever the sender's costs, also when it has
  none; its `account_count` is 0 (the response's minimum lowered from 1,
  accepted in `api/breaking-accepted.txt`).
- **A run reversed** (000387-000389): `controlling.allocation_run_reversal`
  (one per run, its entry once, insert-only); the run's `attempt` within
  its cycle and period, unique (`allocation_run_attempt_once`, built
  concurrently by 000388) and, by a trigger, the next after runs all
  reversed (`allocation_run_in_force_once`), so one run per cycle and
  period is in force; 000389 drops `allocation_run_once`, which it
  replaces, and validates 000387's checks. Schema tests:
  `db/allocation_reversal_test.go`. `POST /v1/allocation-runs/{id}:reverse`
  (`controlling.allocation.run` and `ledger.entry.read`, `x-agent:
  false`, `If-Match` the cycle's version, which it does not move; 200
  with the run) reverses the run's entry through `ledger.Postings.Reverse`
  on its own posting date, in every ledger it was posted to, so the
  run's period must be open (409 `ledger.period_not_open`); a second
  reversal is 409 `controlling.allocation_run_reversed`. The run shows
  `reversal_journal_entry_id`, `reversal_journal_entry_number`,
  `reversed_at`, `reversed_by`; `GET /v1/allocation-runs` filters
  `reversed`. A reversed run is no longer the cycle's run of the period
  (`runOf`) nor the sender's assessment of it (`senderAssessed`).
  Event `AllocationRunReversed`; audit action
  `controlling.allocation_cycle.reverse_run`. The ledger's `:reverse` of a
  run's entry names the path (409 `ledger.entry_owned_elsewhere`).
- **Locks**: a reversal holds every cycle of the run's sender FOR UPDATE
  (`heldCycle`), as a run does, reads the run again under it, then the
  ledger's reversal takes the entry's lock, the period statuses and the
  number range; a run takes the same cycles and then the ledger's posting
  locks. So a reversal and a run of one sender follow one another
  (`TestAllocationRunReversalThenRun`, `TestAllocationRunReversedOnce`),
  and no path takes an entry's lock before a cycle's.
- **Decided by default:**
  1. Fixed amounts are an assessment's alone: a distribution moves the
     costs posted account by account, and splitting fixed amounts across
     accounts is in the plan's "Later".
  2. Fixed amounts are charged whatever the sender's costs, also above
     them or without any (SAP's fixed amounts, from memory); the sender
     may then show a credit on the assessment account.
  3. Any run in force may be reversed, not only the sender's latest:
     each run's entry is its own, and a reversal gives back exactly what
     the run charged, even when a receiver passed it on since.
  4. The reversal is dated the run's own posting date; into a later
     period when the run's is closed is in the plan's "Later".
  5. Reversing is a person's under `controlling.allocation.run` (no new
     permission), as running is.
  6. An assessment by fixed amounts is an assessment of its sender for
     the period: no other cycle of the sender runs for it while that run
     is in force (409 `controlling.allocation_sender_assessed`), since
     the receivers were charged for the period already; reversing it
     releases the sender (review round 1, a nit).
  7. A cycle's receivers' `percentage` became optional in the cycle
     responses (present on fixed percentages alone), recorded in
     `api/breaking-accepted.txt` with T60j's reason (review round 1).
- **Walkthrough**: `step_assessment` extended (`run_reversed_and_fixed`):
  Carla reverses the `FACILITIES` run (the receivers' charges and the
  sender's credit on 6990 gone; a second reversal refused), a
  distribution by fixed amounts is refused, and `FAC-FIXED` charges
  CC-1100 CAD 250.00 and CC-1300 CAD 150.00 from the facilities for the
  period (`account_count` 0).

### T60l: a settlement run of many orders (migration 000510)
The first item of the leaf "later: order settlement variants". SAP
S/4HANA's collective settlement (CO88 for orders, KO8G for selected
ones) is the reference, stated from memory for the specialist to
confirm: it settles every order of a controlling area and period whose
status allows it, logs per order what it settled and what it could not,
and a second run of the period settles only what was posted since.
- **Built on the single order's settlement.** `SettleInternalOrder`'s
  work moved into `settleOrder` (the order held `FOR UPDATE` by its
  caller): `ruled` (released and a rule), the regular period,
  `notBeforeLastSettlement`, the unsettled balance up to the period,
  `receiverValid` on the period's last day and the posting. The handler
  keeps its `If-Match`; a run passes each order to `settleOrder` under
  its own lock, without a version: the run settles to each order's rule
  as it stands when its batch runs.
- **Selection (decided by default 1).** Orders carry no order type yet
  (ADR-0064 §1), so a run selects either every *released* order of the
  company that holds a balance on an account up to the period, or the
  orders a person names (`internal_order_ids`, 1 to 500 and none twice,
  which the contract's `uniqueItems` refuses with 400
  `request.invalid_body`; each of the company, 422
  `controlling.settlement_run_orders_invalid` naming the first other),
  whatever their status or balance. An order without a
  rule is selected when it holds a balance and is reported as refused
  (`controlling.settlement_rule_missing`), so a forgotten rule shows
  instead of the cost staying on the order unseen. The balances come
  from one ledger read, `ledger.AssignmentBalances.UnsettledOrders`
  (each order's total and the number of accounts holding a balance, as
  `OrderAccountBalances` gives them one order at a time).
- **Preview** (`POST /v1/internal-order-settlement-runs/preview`,
  `x-autonomy: read`, paged by order code, the page token scoped to the
  request): per order `settle` with the receiver, amount and accounts,
  `nothing_to_settle` (a named order without a balance) or `refused`
  with the problem controlling's own checks give (`ruled`,
  `notBeforeLastSettlement`, `receiverValid`), without the order's lock.
  What the ledger refuses of an entry shows only when the run posts, as
  for `:settle`. TestProblemCodes lists the single order's codes on the
  preview (the graph knows no branch conditions, ADR-0052 G7): the
  contract says the preview gives each as an order's refusal.
- **A long-running job, as the depreciation run (ADR-0057 §7).** `POST
  /v1/internal-order-settlement-runs` writes the run `queued` with its
  Operation (kind `controlling.settle`); the dispatcher starts the
  workflow `SettlementRun` (`{tenant}-settlement_run-{run}`), or the
  in-process `Settler` carries it out in a cell without a workflow
  engine. Its steps are the depreciation run's, now shared
  (`batchSteps`, `batchWorkflow`): the plan selects the orders as the
  preview does and keeps them by id (`selected_order_ids`, status
  `running`); each batch of 50 orders, in id order, is one transaction;
  the finish completes the run and succeeds its Operation; a business
  problem fails the run (`FailSettlementRun`), the batches before it
  staying settled. One run of a company queued or running at a time
  (409 `controlling.settlement_run_in_progress`, the partial unique
  index `settlement_run_one_at_a_time` behind it).
- **One order's refusal does not stop the others.** Each order is
  settled under a savepoint: a business problem (below 500) rolls back
  that order's work and its buffered audit records (`audit.Mark`,
  `DiscardFrom`) and is kept as the order's outcome `refused` with its
  code and detail; an error of the machinery fails the batch, which is
  tried again. A settled order's settlement is kept, audited and
  published as InternalOrderSettled exactly as `:settle` does.
- **Idempotent.** Every step holds the run `FOR UPDATE` first; the plan
  of a running run returns its batches, a batch skips the orders that
  have an outcome (`controlling.settlement_run_order`, one per order and
  run, insert-only), and a finish or failure of a run that ended does
  nothing. A second run of the period settles nothing twice: the first
  run's settlements are in the balance up to the period.
- **Locks (review round 1).** The run's row first, then every pending
  order of the batch `FOR UPDATE` in one statement in id order, then per
  order the ledger's posting (the order `FOR SHARE` again, its own;
  period statuses; the number range). The batch keeps the company's `SA`
  number range from its first posting to its commit, so it takes no
  order lock after its first posting: an order locked then would reverse
  03-data-model's order (orders before the number range) against a
  person's `:settle`, a reversal or a posting naming that order, which
  hold it and then want the range. Holding the batch's orders first, a
  batch waits for such a person before it posts anything
  (`TestSettlementRunLockOrder`), and a posting naming several orders
  takes them in the same id order (`CostObjects.Orders`). Other `SA`
  postings of the company wait at most one batch of 50 entries.
- **Requester.** Each step acts as the person who started the run; one
  blocked or deprovisioned since fails the run at its next step with
  `identity.principal_blocked` (PO 2026-11-03), and a requester who may
  no longer act in the company with `controlling.settlement_run_company`,
  checked by the plan, every batch and the finish (review round 1), so
  the run's orders are never recorded as not found. Only a problem below
  500 without Retry-After is an order's refusal; any other fails the
  batch, which is tried again.
  Cancelling the Operation fails the run at its next step with
  `controlling.settlement_run_cancelled`.
- **Reads.** `GET /v1/internal-order-settlement-runs/{id}` (counts of
  settled, nothing to settle, refused and pending, and the total
  settled, each settlement's amount as posted), the listing by company
  and status, and `GET .../{id}/orders` by order code with each order's
  outcome and settlement (as the order's settlements listing gives it,
  its reversal included). People only: `x-agent: false`; the controlling
  agent's and the close agent's never lists name
  `startInternalOrderSettlementRun`; their TestNever requires it
  (batch 100F: the controlling agent's by the path
  `/v1/internal-order-settlement-runs`, the preview, `x-autonomy: read`,
  left out; the close agent's by name).
- **Beside the period lock, the close and the plans (batch 100F).** A
  run of a period closed or locked after it started (a signed-off
  period is locked, ADR-0058) refuses each order the ledger refuses
  with `ledger.period_not_open`, records it as the order's outcome and
  completes, posting nothing into the period
  (`TestSettlementRunPeriodNotOpen`). A settled order's cost is in its
  receiver's actual once, on the store and the database path alike, so
  `plan_variance` sets it against the plan once
  (`TestSettledOrderVariance` in internal/analytics/store).
- **Tables** (000510): `controlling.settlement_run` (company, period
  and its last day, the orders named, the orders selected, status,
  error, version; fixed once it ended, `settlement_run_ended_fixed`)
  and `controlling.settlement_run_order` (outcome, settlement or
  refusal; insert-only). The down refuses while a run exists. Schema
  tests: `TestSettlementRunRules`, `TestSettlementRunDownRefused`,
  `TestDownsRevert`.
- **Decided by default:**
  1. The selection above; an order type or a range of order codes waits
     for an order type on the order master.
  2. A run event (as DepreciationRunCompleted) is not added: each
     settlement publishes InternalOrderSettled, and the run is audited
     at its start, its plan and its end.
  3. The preview does not lock and does not ask the ledger whether the
     period is open; the run's posting does, per order. Its totals run
     each selected order's checks on every page (about three reads per
     order); a company with thousands of open orders may want a budget
     test before the pilot (backlog).
  4. Batches of 50 orders per transaction.
  5. Reversing a whole run is not built: each settlement is reversed
     with `:reverse` (T60i), latest first. (Built since as T60n.)
- **Walkthrough**: `step_order_settlement` extended
  (`order_settlement_run`): BOOTH and SIGNS, ruled to CC-1100, and
  PRINT, without a rule, each given a cost reposted from CC-1100; the
  preview shows two to settle (CAD 320.00) and PRINT refused; the run
  settles both and reports PRINT; a second run of the period settles
  nothing; PRINT, given its rule, is settled alone and CC-1100's costs
  end where they began.

### T60m: annual budgets of an order (migration 000512)
The first item of the order budget variants' "Later" (budgets per year).
SAP S/4HANA is the reference, stated from memory for the specialist to
confirm: an order's budget is entered as an overall value and as annual
values (KO22), the annual values together within the overall one, and
the availability control checks a posting against the annual budget of
its fiscal year as well as the overall budget (budget profile with
annual values, from memory).
- **Table** `controlling.order_budget_year`: the annual values belong to
  a version of the budget, one row per fiscal year (1900-2999) of a
  version the budget's change kept (a foreign key to
  `order_budget_change` by order and version), zero or more in minor
  units of the company's currency; insert-only (`forbid_mutation`, no
  `UPDATE` or `DELETE` granted). Every change of a budget that has
  annual values (a `PATCH`, a supplement, a return) writes the values in
  force after it under the version it made, in one statement after the
  change row; the current values are those of the budget's `version`,
  and the change history shows each version's without a second history
  table. A version's years together are at most its overall budget (the
  change's `budget_after`), held by a constraint trigger after each
  insert (`order_budget_years_within_overall`, mapped to 422
  `controlling.order_budget_invalid` on `annual_budgets`) besides the
  application's check. Schema tests: `db/order_budget_years_test.go`
  (rules, as the owner, the down refused). The down refuses while any
  row exists.
- **API** (additive): the budget's `PATCH` takes `annual_budgets` (at
  most 20, each `fiscal_year` and `budget`; replaced whole; an empty list
  removes them), refused with 422 `controlling.order_budget_invalid` on
  `annual_budgets[i].fiscal_year` (a year twice), on
  `annual_budgets[i].budget.currency` or `.amount`, on `annual_budgets`
  (above the overall budget) and on `budget.amount` (the overall budget
  lowered below the years). The read gains `annual_budgets`: per fiscal
  year the year's budget, its actual (`ledger.AssignmentBalances
  .OrderYearBalances`, the leading ledger's lines of the order by the
  fiscal year each was posted in), what remains, `exceeded`,
  `consumed_percent` (absent for a budget of zero) and `availability`
  (with a control). A change in the history gains the `annual_budgets`
  after it. `InternalOrderBudgetChanged` gains `annual_budgets`;
  `InternalOrderBudgetWarned` gains `fiscal_year` for a year's warning.
- **The check**: `ledger.CostObjects.Consume` gains the posting's fiscal
  year, the one `postingPeriod` derived from the posting date and the
  company's calendar (its fiscal year variant), never the calendar year
  (`TestInternalOrderAnnualBudgetFiscalYear`: a company whose years
  start in April holds a May 2026 posting to fiscal year 2027's budget).
  An order whose budget has annual values is checked against the overall
  budget as before and against the year's: its actual in that year plus
  the posting, with the same limits; above either refusal limit the
  posting is refused (`budget_exceeded`), above a warning limit a
  warning is published for each budget it is above, the year's naming
  `fiscal_year`. The annual values are read after the budget rows are
  held `FOR UPDATE`; the lock order is T60h's.
- **A return** is refused below the larger of the order's actual costs
  and its annual values' total (409
  `controlling.order_budget_return_too_large`, whose detail says so); a
  supplement keeps the years as they are.
- **Audit**: the budget's actions as T60h, with `annual_budgets_before`
  and `annual_budgets_after` (each year with its budget) when there are
  any.
- **Decided by default:**
  1. The years' budgets together are at most the overall budget, never
     above it (SAP's overall and annual values relate so, from memory);
     less is allowed, the rest not yet given to a year.
  2. For an order with annual values, a posting in a fiscal year without
     a budget of its own is checked against a budget of zero (refused
     under a refusal limit, warned of under a warning limit), as SAP
     treats a year without an annual budget, from memory; the read lists
     such a year with its actual at a budget of zero. The alternative,
     checking such a year against the overall budget alone, is one line
     in `heldControls`.
  3. Annual values have no limits of their own: the budget's
     availability control applies to each year's budget.
  4. Any fiscal year from 1900 to 2999 may be given a budget, set up in
     the calendar or not, as a budget for next year is entered before
     its periods exist.
  5. Supplements and returns change the overall budget only; a
     supplement or return of one year's budget, and a transfer between
     years, are in the variants' "Later".
  6. Setting annual values is the budget's `PATCH` (a person's, `x-agent:
     false`, `controlling.order.budget`, already on the controlling
     agent's never list): no new operation, no new permission.
  7. A return is refused below the annual values' total rather than
     taking the excess off the years: which year gives budget back is
     the controller's to say (a year's return is in the "Later").
  8. A posting above both warning limits, the overall and its year's,
     publishes `InternalOrderBudgetWarned` once for each, the year's
     naming `fiscal_year`, so each budget's warnings can be followed on
     their own.
  9. A reversal, a settlement and a settlement's reversal count in the
     fiscal year they are posted in, not in their original's (SAP posts
     a reversal's CO values in the reversal's period, from memory). The
     alternative, giving a reversal back to its original's year, would
     need the original's year on every line the check reads.
- **Walkthrough**: `step_order_budget` extended: Carla's annual budgets
  of CAD 2,500.00 and 2,000.00 are refused (above the overall
  CAD 4,000.00); she gives this fiscal year and the next CAD 2,000.00
  each (this year's actual CAD 1,500.00, `above_warning`); a return of
  CAD 1.00 is refused (the years hold the whole budget); Alex's CAD 600.00
  posting, which the overall budget would hold (52.50 %), is refused
  against this year's (CAD 2,100.00 of 2,000.00).
- **Beside the settlement run, reversals and the plans (batch 101F).**
  The annual check counts the postings the overall check counts, each in
  its own posting's fiscal year: the actual is the balance of the order's
  lines, debits less credits, so a settlement's credit lowers the order's
  actual overall and in the fiscal year the settlement is posted in, and
  is never refused (`consume` asks only for an order the entry adds to).
  A settlement run over an order whose year is above its refusal limit
  settles it and reports it as any other order, each activity run twice
  settling it once and publishing no budget warning
  (`TestAnnualBudgetSettlementRun`). A posting on the first day of a
  fiscal year that starts in April is held to that year's budget, and
  a reversal posted in a later fiscal year than its original gives the
  budget back in the reversal's year, the original's keeping its actual,
  as the overall actual counts the reversal when it is posted
  (`TestAnnualBudgetReversalInALaterYear`; decided by default 9, added by
  the batch's integration). A reversal, a settlement's included, is never
  checked, overall or by year (`holdOrders`), as before. The analytics
  semantic layer does not read `controlling.order_budget_year`: an
  order's budget is not a plan category.

### T60n: a settlement run reversed as a whole (migration 000520)
An item of the leaf "later: order settlement variants". SAP S/4HANA's
reversal of a collective settlement (KO88 or KO8G in reversal mode) is
the reference, stated from memory for the specialist to confirm: it
reverses the settlements a collective run posted for a period, and logs
per order what it reversed and what it could not.
- **Built on the single settlement's reversal (T60i).** The handler's
  work after its `If-Match` moved into `reverseSettlement` (the order
  released, `reversible`, the ledger's `Postings.Reverse` on the
  settlement's own date, the reversal kept, audited and published as
  InternalOrderSettlementReversed). A run's reversal passes each order
  the run settled to it under the order's lock, without the order's
  version: no posting, account, date or period rule is added, so the
  reversal's date is the run's period's last day and that period must
  still be open.
- **API.** `POST /v1/internal-order-settlement-runs/{id}:reverse`
  (`controlling.order.settle` and `ledger.entry.read`, `x-agent: false`,
  `If-Match` the run's version, which the request moves; 202 with the
  reversal's Operation, kind `controlling.reverse_settlement`, its
  resource the run). Refused: a run not completed (409
  `controlling.settlement_run_not_completed`), one whose reversal was
  asked for already, whatever became of it (409
  `controlling.settlement_run_reversed`, naming its Operation), one that
  settled nothing (409 `controlling.settlement_run_nothing_to_reverse`).
  `InternalOrderSettlementRun` gains `reversal` (status, outcome once
  completed, Operation, requester and time, the orders to reverse,
  reversed, refused and pending, the total reversed in the company's
  currency, and the problem that failed it);
  `InternalOrderSettlementRunOrder` gains `reversal_outcome` and
  `reversal_refusal`, and the run's orders are filtered by
  `reversal_outcome`.
- **A long-running job, as the run itself.** The workflow
  `SettlementRunReversal` (`{tenant}-settlement_run-{run}-reversal`,
  started by the dispatcher for a queued Operation of the kind) or, in a
  cell without a workflow engine, the `Settler`'s second pass carries it
  out through `batchSteps` and `batchWorkflow`: the plan sets the
  reversal running and returns batches of 50 over the orders the run
  settled, in id order (the run's `settlement_run_order` rows, which no
  longer change); each batch is one transaction; the finish completes
  the reversal and succeeds its Operation; a business problem fails it
  (`FailSettlementRunReversal`), the batches before staying reversed.
  Each step acts as the requester: one blocked or deprovisioned since
  fails the reversal at its next step with `identity.principal_blocked`
  (PO 2026-11-03), one who may no longer act in the company with
  `controlling.settlement_run_company`; a cancelled Operation with
  `controlling.settlement_run_reversal_cancelled`; an error of the
  machinery outlasting five tries with `platform.internal`.
- **One order's refusal does not stop the others.** Each settlement is
  reversed under a savepoint (`inSavepoint`, now shared with the run's
  `settleInRun`): a business problem below 500 without Retry-After
  rolls back that order's work and buffered audit records and is kept as
  `refused` with the single reversal's code: reversed already on its own
  (`controlling.settlement_reversed`), settled again since
  (`controlling.settlement_not_latest`), a period no longer open
  (`ledger.period_not_open`), an order closed or not released
  (`TestSettlementRunPartlyReversed`). A completed reversal's outcome is
  `reversed` (none refused), `partly_reversed` or `not_reversed` (none
  reversed).
- **Idempotent.** Every step holds the run FOR UPDATE first; the plan of
  a running reversal returns its batches, a batch skips the orders with
  an outcome (`settlement_run_reversal_order`, insert-only, one per run
  and order), and a finish or failure of a reversal that ended does
  nothing; each settlement is reversed and published once
  (`TestSettlementRunReversalTwice`). A second request is refused and
  changes nothing.
- **Locks.** The run's row first, then the batch's settlements' entry
  locks (`ledger.Postings.LockEntries`, sorted buckets), then its orders
  FOR UPDATE in one statement in id order, then per order the ledger's
  reversal (the entry lock and the order again, held; the period
  statuses; the number range). The single reversal takes the entry lock
  and then the order, a run's batch and a posting take the order and
  then the number range, and the batch holds every entry and order
  before its first posting takes the number range, so none waits for
  another in a cycle (`TestSettlementRunReversalLockOrder`).
- **Budget.** A reversal debits the order again and is never checked
  against its budget, overall or by year (the ledger's `holdOrders`, as
  T60h and T60m keep it): an order the debit takes above its refusal
  limit is reversed all the same, and the next posting to it is refused
  (`TestSettlementRunReversalBudget`).
- **Tables** (000520): `controlling.settlement_run` gains the reversal's
  status, Operation, requester, time and problem, with checks and its
  trigger widened (`settlement_run_reversal_moves_on`); the new
  `controlling.settlement_run_reversal_order` (insert-only, a trigger
  past the grants). The down refuses while a reversal exists. Schema
  tests: `TestSettlementRunReversalRules`,
  `TestSettlementRunReversalOrderAsOwner`,
  `TestSettlementRunReversalDownRefused`, `TestDownsRevert`.
- **People only.** `x-agent: false`; the controlling agent's and the
  close agent's never lists name `reverseInternalOrderSettlementRun`
  (their TestNever: the controlling agent's by the path
  `/v1/internal-order-settlement-runs`, the close agent's by name).
- **Decided by default:**
  1. A run is reversed once, whatever became of its reversal: a
     settlement it refused, or left by a reversal that failed, is
     reversed on its own with `:reverse` (T60i). Repeating a run's
     reversal for what is left is in the leaf's remainder.
  2. Only a completed run is reversed; a failed run's settlements are
     reversed one at a time.
  3. `If-Match` is the run's version, which the request and each of the
     reversal's steps move; the run's own status, problem and orders do
     not change.
  4. The reversal's outcome is `not_reversed` when it reversed none
     (every one refused), beside `reversed` and `partly_reversed`.
  5. No run event is added: each reversal publishes
     InternalOrderSettlementReversed, and the reversal is audited at its
     request, plan and end, as the run is.
  6. Reversing into a later period when the settled one is closed stays
     in the leaf (a posting-date rule): such an order is refused with
     `ledger.period_not_open`.
- **Checked at integration (batch 102F).**
  - Budget: what an order's budget counts as assigned moves alike in the
    overall and the annual check, each in the posting's fiscal year: the
    settlement's credit takes it to nothing, the reversal's debit, on the
    settlement's own day, back to the order's costs; the reversal asks
    no budget, so it publishes no InternalOrderBudgetWarned, the first
    time or when its batch runs twice (`TestSettlementRunReversalBudget`).
  - Period lock and year-end: a run settles one period, every
    settlement on its last day, so its reversal never spans an open and
    a closed period; that period closed, or locked as a signed-off
    period's or a closed year's are (ADR-0058), refuses every order with
    `ledger.period_not_open`, the reversal ends `not_reversed` and
    nothing is posted (`TestSettlementRunPartlyReversed`).
  - A new run beside the reversal (not exclusive): the reversal's batch
    and a new run's batch over the same order, at once, each hold their
    run, then their orders FOR UPDATE in id order (the reversal its
    entries' locks before them, which a settlement never takes), then
    the number range: no cycle, both end without an error, one outcome
    per order in each run and no settlement reversed twice, whichever
    takes the order first (`TestSettlementRunReversalBesideANewRun`).
  - A run is reversed once (default 1): what a failed or cancelled
    reversal left is read as the run's orders with `reversal_outcome`
    `pending`, each with its settlement's id for the single reversal
    (`TestSettlementRunReversalStopped`); an order reversed so stays
    `pending` there, its settlement showing its reversal.
  - The workflow is new: no existing workflow's commands changed, so no
    `workflow.GetVersion`; a cancelled or a blocked requester's reversal
    run again changes nothing and is audited as failed once
    (`TestSettlementRunReversalWorkflow`,
    `TestSettlementRunReversalRequesterBlocked`). The analytics
    semantic layer and the close agent read neither the run's reversal
    nor `settlement_run_reversal_order`: postings are read from the
    ledger alone.
- **Walkthrough**: `step_order_settlement` extended
  (`order_settlement_run_reversal`): Carla reverses the first run of
  `order_settlement_run` (BOOTH and SIGNS, CAD 320.00), both reversed;
  their balances back (CAD 200.00, 120.00), CC-1100 giving them back; a
  second reversal refused; a new run of the period settles both again
  and CC-1100's costs end where they began.

### T60o: original budgets, and supplements and returns of a fiscal year's budget (migrations 000525, 000526)
An item of the leaf "later: order budget variants". SAP S/4HANA is the
reference, stated from memory for the specialist to confirm: an order's
budget is entered as its original (KO22), raised by supplements (KO24,
KO25 for a released order) and lowered by returns (KO26, KO27), each
overall or for a fiscal year; the current budget is the original plus
the supplements less the returns, and a return gives back only budget
that is not used.
- **The kind of a change.** A budget's change is `original` (a `PATCH`,
  which enters or replaces the original, the annual values or the
  availability control alone), `supplement` or `return`. A `PATCH`'s
  change kept before T60o stays `set`: the history is insert-only and
  never rewritten, and an open enumeration never withdraws a value; the
  budget's read counts a `set` change as it counts an `original` one.
  The audit action of a `PATCH` stays `controlling.internal_order
  .set_budget`, its detail's `kind` `original`.
- **A fiscal year's supplement or return.** `POST
  /v1/internal-orders/{id}/budget-changes` takes an optional
  `fiscal_year` (1900-2999): the year's budget moves by the amount and the
  overall budget with it, in one version, so the years stay within the
  overall budget (`order_budget_years_within_overall` holds them as
  before). The budget needs annual values (409
  `controlling.order_budget_annual_missing`); a supplement gives a year
  without a value its first, while the version holds fewer than 20 years
  (422 `controlling.order_budget_invalid` on `fiscal_year`). A year's
  return is refused (409 `controlling.order_budget_return_too_large`,
  naming the year and what it may give) above the year's budget less the
  order's actual costs in that fiscal year, zero or more: the figure the
  availability control holds a posting in the year to (Consume), the
  leading ledger's lines of the year (`ledger.AssignmentBalances
  .OrderYearBalances`); and the overall budget's T60h floor holds too,
  the order's actual costs over every year, while the annual values'
  total, which falls with the year's, is no floor of a year's return. No
  new rule of what counts as assigned: commitments are still not counted.
- **The read.** `GET` and `PATCH /v1/internal-orders/{id}/budget` give,
  beside `budget` (the current budget), `original`, `supplements` and
  `returns` (absent while the budget was never set), and each fiscal
  year's `annual_budgets[]` entry gives its `original`, `supplements` and
  `returns`; `budget` is the original plus the supplements less the
  returns. A change in the history gains `fiscal_year`;
  `InternalOrderBudgetChanged` gains `fiscal_year` and the kind
  `original`; the audit detail names `fiscal_year`.
- **The figures come from the history** (`budgetfigures.go`), the
  changes up to the budget's version and their annual values in version
  order, not from columns kept beside the budget: during a rolling
  release the previous version writes changes the figures count all the
  same (06 §6.4). The read is bounded by the budget's versions, one for
  each change a person makes. A budget set before T60h has no rows for
  its first versions: what it held when its history starts is its
  original. A supplement or return after which the supplements or
  returns, overall or a year's, would add up beyond the largest amount is
  refused (422 `controlling.order_budget_invalid` on `amount.amount`,
  review round 1): alternating supplements and returns grow both totals
  while the budget stays within an amount, so the write replays the
  history with the change and refuses what the read could not replay; a
  history the previous version wrote that cannot be replayed is a 500 of
  the read, never a wrong figure.
- **Table** (000525, validated by 000526): `controlling.order_budget_change`
  gains `fiscal_year` (`order_budget_change_fiscal_year`, 1900-2999; only
  a supplement or a return names one, `order_budget_change_year_kind`)
  and the kind `original` (`order_budget_change_kind`), the checks added
  `NOT VALID` and validated in the next migration. The down refuses while
  an `original` change or a year's change exists. Schema tests:
  `db/order_budget_kinds_test.go` (`TestOrderBudgetChangeKindRules`,
  `TestOrderBudgetChangeKindsDownRefused`), `TestDownsRevert`.
- **Locks** as T60h: the order `FOR UPDATE`, the budget written at the
  version read; the year's actual is read under the order's lock, which
  a posting holds `FOR SHARE`, so no posting to the order moves it
  between the check and the write.
- **People only.** No new operation: `createInternalOrderBudgetChange`
  and `updateInternalOrderBudget` are `x-agent: false` and on the
  controlling agent's never list already.
- **Decided by default:**
  1. A `PATCH`'s change is `original`; the `set` changes kept before it
     stay `set` and count as original (the history is never rewritten;
     the alternative, rewriting them in the migration, would change an
     insert-only record).
  2. The original can still be changed once a supplement or a return
     exists: the existing `PATCH` keeps working. A `PATCH` that changes
     the overall amount enters the original anew: the read's `original`
     is that amount and the supplements and returns count from it, the
     earlier ones staying in the history; one that leaves the amount as
     it was (the control alone, the annual values alone, the same
     amount) keeps them. A year whose value a `PATCH` changes is entered
     anew likewise; a year it leaves keeps its own. The alternatives,
     refusing a `PATCH`'s amount once a supplement or return exists (the
     original frozen, as a status does in SAP, from memory), or moving
     the original by the `PATCH`'s difference (KO22's change of the
     original, from memory, which can leave a negative original when a
     `PATCH` lowers the budget below its supplements), are each one rule
     in `patchedBudget` or `budgetFigures.applied`.
  3. A year's supplement or return moves the overall budget by the same
     amount, so one change does what the controller means and the years
     stay within the overall budget. The alternative, two changes (the
     overall one first, then the year's), would refuse a year's
     supplement whenever the years hold the whole overall budget.
  4. A year's change needs annual values: a first year would hold every
     other year's postings to a budget of zero (T60m default 2).
  5. A `PATCH` of the availability control alone is an `original` change
     of zero, as it was a `set` one.
- **Walkthrough**: `step_order_budget` extended: after Alex's CAD 600.00
  is refused against this fiscal year's CAD 2,000.00, Carla supplements
  this year's budget by CAD 100.00 (version 7, the overall CAD 4,100.00);
  Alex's CAD 600.00 is posted; a return of CAD 50.00 from this year is
  refused (CAD 0.00 may be returned); the read shows overall CAD 5,000.00
  + 1,100.00 - 2,000.00 = 4,100.00 and this year 2,000.00 + 100.00 - 0.00
  = 2,100.00; Alex reverses the carpet's entry, so the order's costs are
  CAD 1,500.00 again for `step_order_settlement` (whose totals now count
  the carpet's debit and its reversal's credit).
- **Checked at integration (batch 103F).** Merged beside T60p and
  batch 102F's run reversal (T60n); the migrations are renumbered by
  name to 000525 (NOT VALID) and 000526 (VALIDATE), in that order. A
  year's supplement and return after a run's reversal are held to the
  actual the availability check reads after it: the reversal gives the
  order its costs back in the settlement's fiscal year, and the year's
  return may take back only the year's budget less that actual
  (`TestSettlementRunReversalBudget`, extended). A `set` change the
  previous version writes during a rolling release reads as an original
  one (`TestInternalOrderBudgetFiguresFromHistory`, "set changes").
  `step_order_budget`'s carpet is posted and reversed on the same day,
  so the order holds CAD 1,500.00 for `step_order_settlement` and
  nothing it adds is left unsettled for `step_close`'s settlement check.

### T60p: settlement as a close task (no migration)
An item of the leaf "later: order settlement variants". SAP S/4HANA's
closing cockpit (Financial Closing) lists the settlement of internal
orders as a step of the period-end task list, run per company and
period, stated from memory for the specialist to confirm.
- **A check, as the close's other data-checked tasks are** (ADR-0058
  §6): `config.CloseChecks` gains `internal_orders_settled`, so a
  template's task of kind `check` may name it. `:check`, and the
  sign-off, which runs every check again, ask controlling's new
  published port `controlling.CloseChecks.Unsettled` (adapted in
  `internal/app` as `closing.Settlement`; the closing context imports no
  controlling internals) how many of the close's company's orders hold
  costs unsettled up to the close's fiscal year and period, and the first
  20 by code with what each holds. It passes when none does. Its result
  (`CloseCheckResult.internal_orders_count`, `internal_orders`; the check
  codes' open enumerations gain the value) is stored in T64c's columns:
  no migration.
- **What counts as unsettled is the run's selection.** The company's
  released orders that hold a balance on an account up to the period in
  the leading ledger, read through the same ledger read the run's
  selection uses (`ledger.AssignmentBalances.UnsettledOrders`). A
  settlement up to the period, single or a run's, leaves an order
  nothing there, so both count; its reversal (single or the run's, T60i,
  T60n) gives the order its costs back, so the check fails again on its
  next run. Costs posted after the period do not count. A company with no
  internal orders, or none holding costs, passes at once. A company the
  caller may not act in is an error, never a pass.
- **Decided by default:**
  1. It blocks the sign-off, as every check does (ADR-0058 §6, §7): the
     sign-off runs it again and is refused with `closing.checks_failing`
     while it fails. No warning-only mode is added.
  2. An order settled up to a later period by a settlement in force is
     not counted for an earlier period: that settlement moved what it
     held up to the earlier period too (its credit is dated the later
     period), and a settlement of the earlier period is refused
     (`notBeforeLastSettlement`), so the check would otherwise fail for
     good. Whether such an order should be a warning naming the later
     settlement is in the leaf's remainder.
  3. Only released orders are read: a created order takes no posting and
     a closed one was closed at a zero balance and takes no posting
     either, as the run reads them.
  4. The task starts nothing: settling stays the controller's
     (`settleInternalOrder`, `startInternalOrderSettlementRun`), and
     starting a run from the task is in the leaf's remainder.
  5. The amounts named are the orders' total balances up to the period
     in the company's local currency, debit positive, as the run's
     preview shows them; no new permission (`checkCloseTask` keeps
     `closing.close.manage`; reading the orders needs
     `controlling.order.read` as before).
  6. The check reads without locks. The sign-off holds the close FOR
     UPDATE and requires each covered period closed, so no settlement,
     run batch, posting or reversal of a settlement of the period can
     change what it read. Two writes are not serialised with it: a
     posting into an earlier period still open, and the reversal of a
     later period's settlement, which brings back an order default 2
     left out. Both reach a state the same writes reach one step after
     the sign-off commits (it locks the close's period only), and the
     next period's settlement moves everything such an order holds, so a
     lock would not strengthen what the sign-off states (ADR-0058 §6: a
     check is a statement about the moment it ran). Taking the orders
     FOR SHARE in the sign-off would also invert the order settlements
     lock in (the order FOR UPDATE, then the period).
  7. A stored close configuration is not given the check on upgrade
     (batch 103F): a check runs only where a template names it, and
     templates are each tenant's configuration (a tier 2 change); this
     build has no built-in template, so an existing tenant's closes keep
     their tasks and a tenant adds `internal_orders_settled` as it added
     the others. Closes created before such a change keep the tasks they
     were created with.
- **One selection.** The check and a run share `runSelection`
  (settlementrun.go): the run's orders named or released holding a
  balance, the check passing `laterLeftOut` for default 2, so a change
  of the run's selection (by order type, in the leaf's remainder) moves
  the check with it.
- **Agents.** `checkCloseTask`, `settleInternalOrder`,
  `startInternalOrderSettlementRun` and the reversals are on the close
  agent's never list already (`closeagent.Never`, TestNever) and
  `checkCloseTask` is `x-agent: false`; the close agent reads a close's
  tasks through `getPeriodClose` and does nothing with this kind (its
  runs propose accruals and variance comments only), so no evaluation
  case is added. No operation is added.
- **Walkthrough**: `step_close` extended (`close_settlement`, after the
  depreciation check): the template gains `SETTLED`; a new order of
  Maple holding a cost of the period fails the check, named with its
  cost; a settlement run of the period settles it and the check passes.
- **Checked at integration (batch 103F).** Merged beside T60o (budget
  supplements and returns) and batch 102F's run reversal (T60n). The
  leaf, also named T60o by its lane, is T60p. A reversed run's orders are
  counted by the check again and selected again by a new run of the
  period, which leaves only the order it refused
  (`TestSettlementRunReversed`, "the orders settled again", extended);
  the concurrent `TestSettlementRunReversalBesideANewRun` passes on the
  merged tree. In the walkthrough, T60o's carpet in `step_order_budget`
  is posted and reversed, step 51 settles every order up to the period,
  so `close_settlement` finds only its own order, and the sign-off at the
  close passes.

### T60q: internal order types with number ranges (migrations 000535, 000536)
One item of "later: internal order master variants" (plan-breadth-week1
§T60b, Later): order types and number ranges. The rest stays in the leaf.
- **Configuration** `companies[].internal_order_types[]` (config
  `InternalOrderType`, internal/config/ordertypes.go): a `code`
  (`^[0-9A-Z_]{1,10}$`, once per company), a `name` (1-60 characters), a
  `number_range` (a document type of the company's `number_ranges`) and
  `external_numbering`. Validation refuses more than 100 types, a range
  that is not `internal_order` or `internal_order_<letters>` (so a type
  never draws another document's numbers), a range the company has in no
  fiscal year, a range whose prefix and last number exceed an order's 12
  characters, and two types numbering one range the two ways (numbers
  drawn would meet numbers entered). The ranges are the existing
  `number_ranges`, per company, document type and fiscal year; numbers do
  not repeat across years (`RangeRepeats`, as for every document numbered
  across years).
- **Tier.** A type's name is tier 1; a type, its range and its numbering
  tier 2 (operational): they decide how a new order is numbered and post
  nothing, as material types decide what a new material may take
  (S1a4). Ranges stay tier 1 as before.
- **Numbering** (internal/controlling/ordertypes.go `orderCode`): the
  fiscal year is the one the company's date today falls in (its time
  zone, `ledger.Calendar.FiscalYear`), as a material's number is drawn.
  An internally numbered type draws `configuration.Numbers.Next` (the
  range's row locked to the transaction's end, as every document's
  number); an externally numbered type takes the code given if
  `configuration.Numbers.Within` (new) finds it is the range's prefix and
  a number from its first to its last, written without a leading zero;
  nothing is drawn, so `next_value` does not move. Uniqueness stays the
  order's own constraint (409 `controlling.internal_order_exists`).
- **Drawn and entered codes kept apart** (review round 1, a draw that
  met an entered code would roll its number back and stop the range for
  good): a company's internal order ranges are one number space, so
  `RangeRepeats` refuses two of them (any document types, any years)
  that can issue a number in common; a code entered, without a type or
  with an externally numbered one, is refused when a range of the
  company's internally numbered types can draw it in any fiscal year
  (`configuration.Numbers.Issues`, new; 422
  `controlling.internal_order_code_invalid`, field code
  `internally_numbered_range`); and a draw passes over a code an order
  already holds (entered before the type existed, or while the type was
  numbered externally), taking the range's next number, the range locked
  by the first draw to the transaction's end.
- **Table** `controlling.internal_order.order_type` (000535, nullable;
  `internal_order_type_check` added `NOT VALID`, validated by 000536):
  the type an order was created as; `internal_order_lifecycle` now keeps
  company, code and type; 000535's down refuses while a typed order
  exists (`TestInternalOrderTypeDownRefused`, added at integration, batch
  105F). Schema tests in `db/internal_order_test.go`, the downs in
  `TestDownsRevert`.
- **API** (additive): `InternalOrderCreate.order_type`; `code` is no
  longer required by the schema but by the rule: required without a type
  and with an externally numbered type, refused with an internally
  numbered one. New problems: 422 `controlling.internal_order_type_unknown`
  (field `order_type`, code `unknown`), 422
  `controlling.internal_order_code_invalid` (field `code`: `required`,
  `internally_numbered`, `outside_range`, `internally_numbered_range`); the range's own 422
  `config.no_number_range` and 409 `config.number_range_exhausted`.
  `InternalOrder.order_type` and the list's `order_type` filter;
  `InternalOrderChanged` and the audit records carry `order_type` when
  the order has one.
- **Agents.** `createInternalOrder` stays `x-agent: false` and on the
  controlling agent's never list (`controllingagent.Never`); no operation
  is added.
- **Walkthrough**: `step_internal_order` (`order_types`): Ada adds types
  EVENT (internal, range `internal_order`, IO) and CAPX (external, range
  `internal_order_capex`, CX) with this year's ranges through a tier 2
  change Priya approves; Carla's EVENT order is IO1, a code given to it
  and a CAPX code above its range are refused, CX100 is accepted, and the
  list filters by type; FAIR-<year>, created without a type, has none.

Decided by default (T60q), for the product owner to overrule:
1. The type stays optional when the company has types, as a cost
   center's category is optional though categories are configured; an
   order without a type keeps an entered code. Existing orders and
   tenants without types behave exactly as before.
2. Types are per company (`companies[]`), as expense types are, and one
   range may serve several types numbering it alike (SAP lets order types
   share a number range group, from memory).
3. A type's range follows the existing range convention, per fiscal
   year: a new year needs its ranges, as materials' do; an order created
   on a day whose fiscal year has no range is refused.
4. An external number is checked against the range of the fiscal year of
   today, written as the range writes its numbers (no leading zero).
5. The type is kept for good with the code it numbered.
6. The order shows the type's code only, as it shows the responsible
   cost center's code; the type's name is the configuration's.

Specialist list (from memory, not stated as fact in the product): SAP's
order types (KOT2, AUART) and internal order number ranges (KONK, number
range groups with internal and external intervals).

Remainder (in the leaf): an order type's defaults (budget profile,
settlement profile, statistical orders), and the settlement run's
selection by order type, now possible since orders carry a type (in
"later: order settlement variants").

### T60r: a budget transferred between internal orders (migrations 000543, 000544)
An item of the leaf "later: order budget variants" ("transfers of a
budget between orders"; plan-depth-1 §T60h, Later). SAP S/4HANA is the
reference, stated from memory for the specialist to confirm: an order's
budget can be transferred to another order, the sender's budget lowered
and the receiver's raised by the amount in one document, overall or for
a fiscal year, and the budget report shows transfers as their own value
types beside supplements and returns.
- **No new money rule.** The sender gives the amount by T60h's and T60o's
  return rule, reused as it is (`moved`, `returned`, `returnedFromYear`):
  never below the order's actual costs over every year, nor below its
  annual budgets' total for a transfer of the overall budget alone, nor a
  year's budget below the order's actual costs in that fiscal year (409
  `controlling.order_budget_return_too_large`, its text saying "may be
  transferred"). The receiver takes it by the supplement rule: the
  overall budget raised, a year without a budget of its own given its
  first while its version holds fewer than 20 years (422
  `controlling.order_budget_invalid` on `fiscal_year`). Commitments are
  still not counted; no approval and no tolerance apply.
- **API** (additive): `POST /v1/internal-orders/{id}/budget-transfers`
  (`createInternalOrderBudgetTransfer`): the order of the path sends,
  `receiving_internal_order_id` receives, `amount` (positive, the
  company's local currency), optional `fiscal_year` (both orders' budgets
  of that year, each overall budget with it) and `text`. `If-Match` is the
  sending budget's version; the answer (201) is both changes, `sending`
  and `receiving`, with the sending budget's new version as `ETag`. A
  receiver that is the sender (`same_order`), that does not exist or is of
  a company the caller cannot act in (`unknown`), or of another company
  (`other_legal_entity`) is 422 `controlling.order_budget_invalid` on
  `receiving_internal_order_id`; either order without a budget is 409
  `controlling.order_budget_missing`, and either without annual budgets
  for a year's transfer 409 `controlling.order_budget_annual_missing`,
  each naming the sending or receiving order by its code. The changes'
  kinds `transfer_out` and `transfer_in` join the open enumeration; a
  change gains `transfer_id`, `counterpart_internal_order_id` and
  `counterpart_internal_order_code`; the budget's read and each fiscal
  year's gain `transfers_in` and `transfers_out`.
- **The read.** `budget` is `original` + `supplements` - `returns` +
  `transfers_in` - `transfers_out`, overall and per fiscal year, read from
  the history as T60o's figures are (`budgetfigures.go`); what raised the
  budget (supplements and transfers in) and what lowered it (returns and
  transfers out) each stay an amount, so a change after which either
  would not is refused (422 on `amount.amount`), the history always
  replayable.
- **One transaction, both sides.** Each order's budget gains one version,
  written by `writeBudget` as every change is (at the version read, the
  change kept with its annual values), audited on its order
  (`controlling.internal_order.send_budget`,
  `controlling.internal_order.receive_budget`, the detail naming
  `transfer_id`, `counterpart_internal_order_id` and `counterpart_code`)
  and published as `InternalOrderBudgetChanged` with the same three
  fields; a failure of either side rolls both back.
- **Locks.** Both orders `FOR UPDATE` in id order (`lockOrders`, which the
  settlement run's reversal now shares), the order postings take orders
  `FOR SHARE` in: two transfers between the same orders in opposite
  directions wait for each other and the second is then refused (412: the
  first moved the budget it read; `TestInternalOrderBudgetTransfersOpposite`),
  never deadlocked. The change rows' foreign keys to both orders take
  `FOR KEY SHARE` on rows the transfer already holds.
- **Table** (000543, validated by 000544): `controlling.order_budget_change`
  gains `transfer_id` and `counterpart_internal_order_id` (a foreign key to
  the order, `order_budget_change_counterpart`): a transfer's change, and
  only one, names both (`order_budget_change_transfer`), never its own
  order (`order_budget_change_counterpart_other`), one change of each
  kind per transfer (`order_budget_change_transfer_once`); the kinds
  (`order_budget_change_kind`), the direction (a transfer in raises, a
  transfer out lowers, `order_budget_change_direction`) and the kinds that
  name a year (`order_budget_change_year_kind`) widened, `NOT VALID` and
  validated in the next migration. The down refuses while a transfer
  exists. Schema tests: `db/order_budget_transfer_test.go`
  (`TestOrderBudgetTransferRules`, `TestOrderBudgetTransfersDownRefused`),
  `TestDownsRevert`.
- **Rolling release** (06 §6.4; noted in batch 106F's integration). While
  a replica of the previous version still serves, it reads a transfer's
  change, whose kind it does not know, as a plain change of the budget,
  as it reads a `PATCH`: its read shows that order's original as the
  budget after the transfer, and the supplements and returns before it
  as none. The budget itself, the versions and the availability control
  are right on both versions; the figures are read from the history
  (`budgetfigures.go`), so the new version's read is right again as soon
  as it serves. Nothing is written wrongly, so nothing is repaired.
- **Typed orders** (T60q, batch 105F; checked in batch 106F's
  integration): an order of a type sends and receives a transfer as an
  untyped one, read through `orderInCompany` with its type
  (`TestTypedOrdersTransferABudget`).
- **People only.** `x-agent: false` and on the controlling agent's never
  list (`createInternalOrderBudgetTransfer`); the permission is the
  supplement's and return's, `controlling.order.budget`, with
  `ledger.entry.read` for the sender's check of the actual costs.
- **Decided by default:**
  1. The read shows transfers as their own figures, `transfers_in` and
     `transfers_out`, beside the supplements and returns, as SAP's budget
     report does (from memory); counting them as supplements and returns
     would hide that the budget only moved inside the company. A client
     that added up `original`, `supplements` and `returns` alone reads a
     budget that has transfers short or long by them: the fields are new
     and zero until a transfer exists.
  2. `fiscal_year` is optional, as for a supplement or return: absent, the
     overall budgets alone move; named, the same year of both orders.
     Transfers between fiscal years stay in the leaf.
  3. `If-Match` names the sender's version only: the receiver only gains,
     so a version of it the caller read guards nothing a transfer could
     break; it is held `FOR UPDATE` and its new version is in the answer.
  4. An order's status is not checked, as it is not for a supplement or a
     return: a created, released or closed order may send or receive.
  5. The receiver needs a budget set first, as a supplement does.
  6. The text is kept on both changes.
- **Walkthrough**: `step_order_budget` extended (`order_budget_transfer`):
  Carla creates STAND-<year>, gives it CAD 1,000.00 for next fiscal year,
  and transfers CAD 500.00 of the fair's next year to it (the fair's
  version 8, the stand's 2); a transfer of CAD 700.00 of this year's,
  where the fair may give CAD 600.00, is refused; both budgets' figures
  show the transfer overall and per year, and the stand's history names
  the fair. STAND is created, not released, and has no costs, so the
  settlement steps and `step_close` pass it over.

### T60s: receiver shares from actual values (migrations 000565, 000566)
An item of the leaf "later: allocation cycle variants" ("shares from
actual or plan values": the actual half, product owner's approved list
2026-12-02, V141; plan-depth-3 §T60s). SAP S/4HANA is the reference: a
cycle segment's receiver tracing factor may be "variable portions",
the receivers' own values (for example their posted costs on cost
elements the segment selects), and the sender's amount is shared in
proportion to them; a segment says whether actual or plan values are
read (SAP Help, "Allocation Segment" and "Creating a Receiver Tracing
Factor for a Segment", S/4HANA on-premise,
https://help.sap.com/docs/SAP_S4HANA_ON-PREMISE/b6995ca88c524372b0609345b693f8d5/6cbbd953189a424de10000000a174cb4.html
and .../8abbd953189a424de10000000a174cb4.html; the pages were read
through a search index, their body did not render: the selection of
cost elements by a cost element group and the scaling of negative
tracing factors are stated from memory, for the specialist).
- **Table** (000565, validated by 000566): `share_basis`
  `actual_values`, and `controlling.allocation_cycle.basis_account_ids`,
  1 to 20 ledger accounts without a null, exactly on that basis
  (`allocation_cycle_basis_accounts`), kept by the identity trigger. The
  receivers hold no share (000385's `allocation_receiver_shares_by_basis`
  covers the new basis unchanged). Schema tests:
  `db/allocation_actual_test.go`.
- **API** (additive): `POST /v1/allocation-cycles` takes `share_basis`
  `actual_values` and `basis_account_ids`; 422
  `controlling.allocation_cycle_invalid` on `basis_account_ids`
  (`required`, `not_allowed`, `mixed`) and `basis_account_ids[i]`
  (`unknown`, `not_cost_or_revenue`, `duplicate`). The cycle,
  its audit record and `AllocationCycleChanged` .v2 show `basis_accounts`
  with their numbers (.v1 stays for cycles by fixed percentages).
  `AllocationRunResult.base_values` gives each receiver's value, in the
  cycle's order, with the company's currency. New problems on `:run`:
  409 `controlling.allocation_actual_base_negative` and
  `controlling.allocation_actual_base_zero`.
- **A run** reads, after the sender's costs and only when there is
  something to charge (as by key figure), the receivers' actuals of the
  period from the ledger's port (`CostCenterActuals`, the cost center
  report's figures, paged by the same `centerActuals` the sender's costs
  now use) and adds up each receiver's amounts on the basis accounts
  with `money.Sum`; on revenue accounts the credit counts positive. The
  weights are value over total, exact, split by the existing `split`
  (`money.Allocate`), so the shares add up to each amount to the minor
  unit. The values are read before the run posts: the run's own lines
  are not part of them. No new money rule.
- **Decided by default:**
  1. The basis is a list of accounts, not a group: the product has no
     account or cost element group; up to 20 cover a cost or revenue
     range in practice (SAP's cost element group, from memory).
  2. Primary cost accounts or revenue accounts, not both in one cycle:
     a debit and a credit do not add up to one meaningful value.
     Secondary cost elements are not a basis (they hold allocations,
     whose base would then depend on the order of runs).
  3. A receiver's negative value refuses the run (as key figures do,
     T60j default 3) rather than being scaled (SAP offers scaling of
     negative tracing factors, from memory; listed for the specialist);
     values adding up to zero refuse it with their own code.
  4. The values are shown on the run's result and audit record, not
     kept on the run (as key figure values, T60j).
  5. An account's activity is not checked: an inactive account still
     holds the period's postings.
  6. `ledger.CostAccount` gains `Revenue` (internal/ledger/
     assignmentbalances.go), which the cycle reads its accounts' kind
     from.
- **Walkthrough**: `step_distribution` extended (`actual_value_shares`).

### T60t: cycles with several senders and segments (migrations 000567-000569)
An item of the leaf "later: allocation cycle variants" ("several senders
and segments", product owner's approved list 2026-12-02, V144;
plan-depth-3 §T60t). SAP S/4HANA is the reference: an allocation cycle
holds segments, each with its own senders, receivers and receiver
tracing factor, processed in the cycle's order in one run; a segment
may name several senders, and a sender of one segment may be a receiver
of another (SAP Help, "Allocation Segment", cited for T60s; that a cost
center sends in one segment of a cycle is stated from memory, for the
specialist). Iterative cycles, which repeat until the sent amounts
settle, stay in the placeholder.
- **Table** (000567, validated by 000569; 000568 builds
  `allocation_receiver_segment_once` concurrently): the cycle's own
  sender, receivers and basis are segment 1. `controlling.allocation_segment`
  (segment 2 to 20, its basis with its key figure or basis accounts under
  the cycle's checks) and `controlling.allocation_sender` (a further
  sender with its segment and place, from 2 in segment 1;
  `allocation_sender_once` per cycle) are new, insert-only, RLS;
  `allocation_receiver.segment` (default 1) with its place across the
  cycle up to 2000, a center once per segment
  (`allocation_receiver_segment_once` replaces `allocation_receiver_once`,
  which 000569 drops once 000568 has built the new key, so a receiver is
  held unique at every step of the release; batch 112F's integration
  moved the drop there from 000567, expand before contract, 06 §6.4).
  000569's down removes the cycles of several senders or segments, with
  their runs and the runs' reversals (the entries stay in the journal),
  before it puts `allocation_receiver_once` back
  (`TestAllocationSegmentsRevert`).
  The deferred rule (`allocation_shares_whole`) holds 000387's checks per
  segment and besides: every segment has a sender and a receiver, the
  segments are numbered without a gap, every sender and receiver is of a
  segment the cycle has, no receiver sends in its own segment, the
  cycle's sender is not named again, and a segment by fixed amounts has
  one sender on an assessment. It checks a cycle once per transaction (a
  transaction-local mark naming the transaction and the statement, so a
  check fired early by SET CONSTRAINTS IMMEDIATE does not stand in for
  the one at commit): every row written of a
  cycle fires it at commit, and a cycle of 20 segments with 2,000
  receivers and their senders took 25 s checking it whole each time,
  1 s with the mark. Schema tests: `db/allocation_segment_test.go`.
- **Rolling release** (000567): the previous version would run such a
  cycle as its first sender and segment alone, and would neither hold nor
  check for an assessment a cycle naming its sender as a further sender.
  A run now names how many senders it took (`allocation_run.sender_count`,
  1 to 2000, validated by 000569), which the previous version does not
  write; a run without it of a cycle with a further sender or segment, or
  of a cycle whose sender is a further sender of a cycle, is refused
  (`allocation_run_senders_known`, a trigger), so that version's run rolls
  back with its entry: it fails closed until the update completes.
- **API** (additive, no operation added): `AllocationCycleCreate` takes
  `additional_sender_cost_center_ids` (the first segment's) and
  `segments` (up to 19, each `sender_cost_center_ids`, `share_basis`,
  `statistical_key_figure_id`, `basis_account_ids`, `receivers`; the
  receiver item became the named schema `AllocationReceiverCreate`,
  the same JSON). Each segment is checked as the first and named by its
  path; new field codes `sends_twice` and `one_sender`. The cycle shows
  `senders` (always) and `segments`; `GET /v1/allocation-cycles?
  sender_cost_center_id=` finds a cycle by any of its senders.
  `base_values` items carry their `segment`. `AllocationCycleChanged`
  .v2 carries `senders` and `segments` for such a cycle, which has no
  .v1. A run keeps its shape: `sender_cost_center_id` is the cycle's own
  sender, `amount` the sum of what each sender charged (a later sender's
  part including what earlier segments of a distribution gave it, so a
  cost sent on counts again) and `account_count` the sum over the
  senders; the run's schema and `AllocationRunPosted`/`Reversed` .v1 say
  so, which their fields allowed before (one sender charged its costs),
  rather than a .v2 of the run's events: the entry's lines show each
  sender's part.
- **A run** reads every non-fixed-amount sender's primary costs once
  (one `CostCenterActuals` read for them all), then takes the segments
  in order, each sender in its order: its costs as an in-memory book
  holds them, split by its segment's weights (taken once per segment,
  only when a sender has something to charge) with the existing line
  builders. A distribution's lines are booked as they are made, so a
  later sender sends what the earlier segments left it, received shares
  included; an assessment's charges are on the secondary account and are
  not sent on. All lines go into one entry and one run (amount the sum of
  the senders' totals, `account_count` the sum of their accounts), which
  the existing reversal takes back whole. Locks: `heldCycle` holds every
  cycle naming any of the cycle's senders, in any segment, FOR UPDATE in
  id order; `senderAssessed` looks at every sender. No new money rule.
  Every sender and receiver is checked valid on the posting date in one
  read (`ledger.AssignmentBalances.CostCentersValidOn`, batch 112F's
  integration: a cycle of 20 segments names up to about 3,900 centers,
  which took one read each before), the first in the cycle's order named.
- **Beside the period lock and parallel ledgers** (batch 112F's
  integration): a run into a period closed or locked is refused with
  409 `ledger.period_not_open` and records nothing
  (`TestSegmentRunPeriodNotOpen`); a company keeping a parallel ledger
  gets the run's one posting in each ledger, the same lines, the costs
  read from the leading ledger as every cycle's are
  (`TestSegmentRunInParallelLedgers`).
- **Decided by default:**
  1. The cycle row stays segment 1, so every cycle before reads unchanged
     and the contract change is additive; segments are numbered from 2.
  2. Kind and assessment account are the cycle's, not a segment's (SAP
     keeps the assessment cost element per segment; one account per
     cycle keeps T60g's rule and the run's entry simple; listed for the
     specialist).
  3. A cost center sends in one segment of a cycle, once
     (`sends_twice`); it may receive in several.
  4. Key figure and actual values of a later segment are read before the
     run, as T60s: what earlier segments of the same run moved is not part
     of them.
  5. A segment by fixed amounts has one sender (`one_sender`): its
     amounts are a charge, not a share of several senders' costs.
  6. A run's `base_values` name their segment; the key figure values in
     the audit record too.
- **Walkthrough**: `step_distribution` extended (`segment_shares`):
  `PROGRAMME` pools both projects' costs on CC-1700 and sends the pool
  back 70/30 in its second segment, one entry; a sender named in two
  segments is refused.

### T56k2: an order named by a cost object custom field (ADR-0046, no migration)
- A purchase order's or supplier invoice's custom field of `x-cost-object:
  internal_order` names an order (PO 2026-11-30, question 9). The ledger
  judges it through §2's port, `ledger.CostObjects.Orders`, without a hold,
  as `orderState` judges a posting's line: the company's, not closed,
  released. It is a reference only: no budget is consumed and nothing is
  posted or settled by it. ADR-0046 As built T56k2 records the rules.
