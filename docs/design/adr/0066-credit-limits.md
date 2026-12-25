# ADR-0066: Credit limits

**Status:** accepted (T77a, 2026-11-12; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding on T77a's last commit). It decides
the credit management context and the slice T77a
(`docs/design/plan-breadth-week1.md`, Lane B), which records what it built
under "As built". The defaults taken and the questions left are listed at
the end for the product owner's digest.

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's group Finance › Credit management has one placeholder, Credit
limits. `plan-breadth-week1.md` details it as the slice T77a (a credit
limit and its check) and asks T77a to write this ADR.

What the design already settles:

- The customer's open items are the ledger's: lines on a customer
  reconciliation account, each naming its customer
  (ADR-0063 §5, T75b). `ledger.OpenItems.Receivable` reads them for a
  company, "for the aging, dunning, the collection worklist and the credit
  exposure" (ADR-0063 As built), so an item posted by a manual or migrated
  entry counts as an invoice's does.
- A customer is a business partner with the customer role and, per
  company, customer data: a reconciliation account and a payment term
  (03 §3.6, T74a; `partner.Customers`).
- A leaf context reads others through ports and nothing imports it
  (ADR-0051 §2); `collections` (ADR-0065 §1) is the newest, and reads the
  ledger and the partner context by the types their published APIs give.
- ADR-0003 (RLS), ADR-0005 (money in minor units), ADR-0007 (outbox),
  ADR-0008 (changes with the caller's version), ADR-0011 (audit),
  ADR-0053 (slices, headless first). Events name a business partner by id
  and number, never by name (product owner, 2026-11-05).
- The plan's default 8: a credit limit is one amount per customer and
  company in the company's currency, set at once by a person holding the
  permission; exposure is the open items only; no limit means no
  restriction; nothing is blocked.

Nothing settles where a limit is kept, what exactly the exposure adds up
and what the check answers. This ADR decides them at the level the slice
needs.

## Decision

### 1. A leaf context `credit`

A new bounded context `credit` (schema `credit`, package
`internal/credit`) with its own outbox and inbox, registered in
`outbox.Contexts`. It is a leaf (`internal/layout`): no context imports
it. It posts nothing and changes nothing outside its schema. It reads

- the ledger's customer open items (`ledger.OpenItems.Receivable`),
- the partner context's customers in a company (`partner.Customers`) and
  partners' numbers and names (`partner.Payees.Names`) and
- tenancy's legal entities

through ports it declares, which the composition root wires
(`app.Credit`). As `collections` does, it imports those contexts'
published types (`ledger.ReceivableItem`, `partner.Customer`,
`partner.Named`, `tenancy.Entity`) rather than copying them. The
dependency points one way (ledger, partner, tenancy → credit); the layout
test lists the three imports and keeps `credit` among the leaves. It does
not read the configuration: a limit is not a setting of the tenant's
configuration but a fact about one customer, kept as a row (§2). No
foreign key leaves the schema (02 §2.1).

### 2. A credit limit

`credit.credit_limit` holds the most a customer may owe a company: one
amount, zero or more, in the company's currency (`money.Minor`,
ADR-0005). A customer has one limit per company
(`credit_limit_once`); zero is a limit, of nothing on credit. A customer
without a row has no limit, which is different from a limit of zero (§4).

- **Set** (`POST /v1/credit-limits`) by a person holding
  `credit.limit.write`, for a company they may act in and a business
  partner that is a customer with customer data in that company. The
  limit holds at once: there is no approval, no validity period and no
  review date (the plan's "Later").
- **Changed** (`PATCH /v1/credit-limits/{id}`) with the caller's version
  of it (`If-Match`, ADR-0008): the row is read `FOR UPDATE`, the version
  compared, the amount set. Only the amount changes: the customer, the
  company and the currency of a limit stay, which the database enforces
  by granting the application the update of the amount alone.
- **Never deleted**: the contract has no DELETE, and the application
  holds no delete grant. A customer that should get nothing on credit has
  a limit of zero.
- **In the company's currency.** A limit in another currency is refused;
  nothing is converted, so the limit and the exposure are compared in one
  currency without a rate.

### 3. The exposure

A customer's credit exposure in a company is what its open items add up
to: the open items on the company's customer reconciliation accounts in
the leading ledger, in the company's currency as they were booked
(`amount_lc`), credit items netted (a credit memo or a payment on account
reduces it). It is negative when the customer's credits exceed what it
owes. Nothing is revalued, and whether an item is due does not matter:
the customer owes it either way. Open orders, deliveries and billing do
not count (the plan's "Later", with week 2's sales orders). A received
customer advance counts at the gross amount received, its special G/L
item with the output tax its receipt charged (the product owner,
2026-12-05; ADR-0063 As built A011).

The exposure is computed when it is asked for and stored nowhere, so it
is never stale and there is nothing to keep in step with the ledger.

### 4. The check

`GET /v1/credit-exposure?legal_entity_id=&customer_id=&amount=` answers,
for one customer in one company: the exposure and the count of its open
items; whether a limit is set (`has_limit`), the limit and what is
available, the limit less the exposure; and whether an amount, zero or
more in the company's currency, is within the limit
(`is_within_limit`): the exposure and the amount together are no more
than the limit. Without an amount, the exposure alone is compared.

A customer without a limit is within it whatever the amount: no limit
means no restriction, and the answer says that none is set
(`has_limit` false, no `limit`, no `available`).

The check changes nothing and blocks nothing (plan default 8): it writes
no row, no audit record and no event, and no other operation asks it.
What a consumer does with the answer is its own. Order credit blocks are
a later leaf.

### 5. Events and audit

Setting and changing a limit each write an audit record
(`credit.credit_limit.create`, `.change`) and publish
`CreditLimitChanged` through the context's outbox in the same
transaction (ADR-0007, ADR-0011), both with the limit after and the
limit before (none when it was set). The event names the company by id
and code and the customer by id and number, never by name. It does not
carry the exposure.

### 6. Permissions and agents

`credit.limit.read` reads limits and the exposure with its check;
`credit.limit.write` sets and changes limits. Every read and write is
held to the companies the caller may act in: another company's limit is
not found (404), naming it in a request is answered as a missing
reference (422), and its exposure is not found (404).

Setting and changing a limit are people's (`x-agent: false`): a limit is
a money rule a person sets (plan default 8), as starting a dunning run
and entering receivables documents are people's (ADR-0065 §7, ADR-0063
§8). The reads, the exposure and its check among them, are agent tools:
the check is what an agent that takes an order asks first.

## Alternatives

- **The limit as part of the customer's company data in `partner`.**
  Rejected: a limit changes on its own, by other people (credit
  management, not master data) and without the partner's approval
  process, and the later slices (group limits, reviews, risk classes)
  belong to credit management (02 §2.2).
- **The limit as configuration.** Rejected: configuration is the
  tenant's settings, changed by governed change requests; a limit is one
  customer's, changed often.
- **The exposure stored and kept current by the ledger's events.**
  Rejected for the first version: a read of one customer's open items is
  cheap (§3, As built), and a stored figure can be stale.
- **A check as a POST** (`/v1/credit-limits:check`). Rejected: it changes
  nothing, the contract allows GET for it, and a GET is cacheable and an
  agent's read.
- **No limit read as a limit of zero.** Rejected by plan default 8: no
  limit means no restriction.

## Consequences

- A company gets credit limits by setting them; nothing is posted, so a
  limit can be set at any time and takes effect on the next check.
- The check is advice. Nothing in the system refuses an order or a
  posting because of it until order credit blocks are built.
- The exposure is as current as the ledger: an invoice posted or a
  payment applied changes the next answer.
- A customer invoiced in a foreign currency is measured at the booked
  amounts, not at today's rate.

## Defaults chosen (for the product owner's digest)

1. One limit per customer and company in the company's currency, set at
   once by a person holding the permission (plan default 8).
2. Exposure is the open items only, as booked, credits netted; it may be
   negative.
3. No limit means no restriction; a limit of zero means nothing on
   credit.
4. The amount checked is added to the exposure; without one, the
   exposure alone is compared with the limit.
5. A limit is never deleted; it is set to another amount.
6. Setting and changing a limit are people's; agents read limits and the
   exposure.
7. `CreditLimitChanged` carries the limit before and after and the
   customer by id and number; it is offered to webhooks, as the
   collections events are.

## Questions

1. **Credit limit scope and exposure** (product owner; plan question 4):
   per company or across the group, and whether open orders count once
   sales orders exist (week 2).
2. **Exposure at booked amounts** (product owner): a foreign-currency
   item counts at the amount booked in the company's currency, not at the
   current rate. Should the exposure be revalued?

## As built

### T77a Credit limit and its check (migration 000279)

- **Context.** `internal/credit` with the ports `LegalEntities`,
  `OpenItems`, `Customers` and `Partners`, wired by `app.Credit`;
  `credit` in `outbox.Contexts`; `internal/layout` allows its three
  imports (ledger, partner, tenancy) and lists it among the leaves.
  Nothing in `internal/ledger` or `internal/partner` changed.
- **Schema.** `credit.credit_limit` (the application may update
  `amount`, `version` and `updated_by` alone and delete nothing), the two
  permissions; the checks are in 03 §3.28 and `db/credit_test.go`.
  `customer_number` is the customer's business partner number, which
  never changes: the limits are listed by it and the event names the
  customer with it.
- **Operations.** `POST /v1/credit-limits` (201 with `Location`; 422
  `request.reference_not_found` naming `legal_entity_id` or
  `customer_id`, `credit.customer_not_set_up`, `credit.currency_mismatch`
  naming `limit.currency`, `credit.invalid_amount` naming `limit.amount`;
  409 `credit.limit_exists`, from the constraint, so two requests racing
  each other set one limit), `PATCH /v1/credit-limits/{id}` (a merge
  patch of `limit`; 412 on another version; 422
  `credit.nothing_to_change` for the amount it has, as a center's texts
  answer), `GET /v1/credit-limits` (by customer number; filters company
  and customer), `GET /v1/credit-limits/{id}`, `GET /v1/credit-exposure`
  (`x-snapshot: true`: the limit and the items are read from one database
  state). Every amount carries its currency; a limit and an exposure name
  the company by code and name and the customer by number and name.
- **Schema names.** The contract's schemas are `CustomerCreditLimit`,
  `…Create`, `…Update`, `…Page` and `CreditExposure`: `CreditLimit` was
  taken by payables' refusal of a credit memo above its invoice.
- **Who may be asked about.** The exposure is read for any business
  partner the tenant holds, with customer data in the company or not: an
  item posted to it by a manual entry is owed all the same (ADR-0063
  §5), and a partner without items has an exposure of zero. A limit is
  set only for a customer with customer data in the company; whether the
  partner is active or blocked for posting does not matter, since a
  credit manager limits a blocked customer too. Decided by default.
- **The amount checked** is a query parameter, a decimal string in the
  company's currency with exactly its digits (400 `request.invalid_amount`
  otherwise), zero or more (422 `credit.invalid_amount`); the answer
  repeats it with its currency. Amounts that add up to more than an
  amount holds (the items' sum, the limit less the exposure, the exposure
  with the amount) are refused, 422 `credit.amount_too_large`, never
  compared wrongly.
- **Event and audit.** `CreditLimitChanged` (`x-webhook: true`;
  `limit_before` null when the limit is set), audit actions
  `credit.credit_limit.create` and `.change` with `limit` and
  `limit_before`.
- **No budget test.** The exposure is not a report read (07 §7.7 item
  7): it reads one customer's open items of one company through the
  ledger's index by partner (`journal_line_partner`) and one limit by
  its key, as `GET /v1/open-items?partner_id=` does, and returns one
  object; it scans no company and lists nothing. Its latency class is the
  default for a GET, not `report`.
- **Walkthrough.** `step_credit_limit` (step 59): Ruth reads Northwind's
  exposure in Maple, which equals its open items added up, with no limit
  set and so within it; she sets a limit 500.00 above the exposure, a
  second limit and one in another currency refused; 400.00 is within the
  limit and 600.00 is not; the open items and the limit are unchanged by
  the checks; she raises the limit with her version of it, a stale
  version refused, and 600.00 is within it; the audit trail has the
  limit's two records.

### T77b Order credit block (migration 000300)

The check that blocked nothing now blocks a sales order
(`docs/design/plan-breadth-week2.md`, T77b). The product owner decided on
2026-11-12 what the plan's default 10 and questions 10 and 11 left open;
§3 and §4 above read with these changes.

- **The exposure has two parts** (product owner, 2026-11-12; it replaces
  "open orders … do not count" in §3 and answers question 1's second
  half). A customer's exposure in a company is its open items, as T77a
  reads them, plus the gross value of its confirmed sales orders not yet
  billed. `GET /v1/credit-exposure` gives both beside their sum:
  `open_items` with `open_item_count`, `open_orders` with
  `open_order_count`, and `exposure`, the two together, from which
  `available` and `is_within_limit` follow.
- **What an order counts.** Of each order of the company that is
  `confirmed` and not blocked for credit, the part not yet posted as a
  customer invoice: per item, its net value less what posted billing
  documents billed of it, plus the output tax on those open amounts.
  What is posted is the customer's open item from then on, so nothing
  counts twice. No billing document is posted before T79b: until then a
  confirmed order counts in full, a created (unposted) billing document
  changing nothing.
- **Gross with gross** (product owner, 2026-11-12; plan question 10). The
  amount is net plus output tax, calculated by `internal/tax` on the
  order's date over the items that carry a tax code, rounded as the
  company's tax settings say: the calculation receivables makes for an
  invoice (ADR-0063 §4), with the order's date standing in for the
  invoice date billing will have (from T77g the day is the order's
  pricing date, which is its date until a repricing moves it; As built
  T77g below). Gross is net plus tax exactly
  (`money.Sum`). A tax code that is no longer an output tax code of the
  company on that day refuses the valuation (422
  `sales.unknown_tax_code`, naming the order and the item) rather than
  being read as no tax.
- **In the company's currency.** An order in another currency is
  converted at the average rate valid on the order's date
  (`ledger.Rates.Conversion`, the rate `ExactToCompany` uses, which the
  plan names), rounded once to the company's minor units: what is
  compared is what `GET /v1/credit-exposure` shows. Without a rate the
  valuation is refused (422 `ledger.no_exchange_rate`). The rate is the
  order date's for as long as the order is open; nothing is revalued.
  Decided by default.
- **Who owns what, and how the two contexts ask each other.** The sales
  context owns the orders and their valuation: `sales.Endpoints.OpenOrders`
  is its published read of a customer's open orders in a company (a
  count and a gross amount in the company's currency). Credit declares
  the port `credit.OpenOrders` with plain values, so it imports nothing
  of sales. Sales asks credit whether an order is within the limit
  through a port sales declares, `sales.Credit`, which the composition
  root answers from `credit.Endpoints.Check` (`app.salesCredit`), as
  partner asks cash about planning groups. Neither context imports the
  other; `credit` stays a leaf and `internal/layout`'s import table is
  unchanged. The composition root builds the two together
  (`app.salesAndCredit`). No dependency direction changed.
- **The check at confirmation** (`sales.Endpoints.ConfirmOrder`, in the
  confirming transaction). The order's whole gross value, in the
  company's currency, is checked with the exposure, which does not hold
  the order yet: it is within the limit when exposure and amount together
  are no more than it. A customer without a limit is never blocked. An
  order over the limit is confirmed with `credit_block` `blocked`; one
  within it with `none`. The order is not checked again (plan default
  10).
- **The lock.** `credit.Endpoints.Check` takes the customer's key in
  the company (a transaction advisory lock on tenant, company and
  customer, `credit.hold`) and holds it until the confirming transaction
  ends, whether the customer has a limit or not; it then reads the limit
  row `FOR UPDATE` and, after both are held, the exposure. Two
  confirmations of two orders of one customer therefore run one after
  the other, and the second is checked against an exposure that holds
  the first: they cannot both take the room only one fits. Setting a
  limit takes the same key, so a limit is not set beside a confirmation
  under way that found none (review round 1: the next order would have
  been checked against an exposure without the first); changing a limit
  waits on the row. The order's own row is locked first, the key second,
  the limit's row third, and nothing takes them the other way round.
  Within the check the orders are read before the open items, so an
  invoice posted between the two reads is counted in both, never in
  neither.
- **A blocked order does not count in the exposure** until it is
  released. Decided by default: the product owner counted "confirmed
  orders not yet billed"; a blocked order cannot be delivered, so it
  commits no credit, and there is no way to reject or cancel one in the
  first version, so counting it would block every later order of the
  customer until someone released an order nobody means to deliver. Once
  released it counts, and may take the exposure above the limit: that is
  the credit manager's decision. Listed for the product owner.
- **Every confirmation values the order**, whether the customer has a
  limit or not, since the order counts in its exposure from then on and a
  limit may be set later: a tax code or a rate that is missing refuses
  the confirmation instead of surfacing at a later read. Decided by
  default.
- **The block and its release** are the sales context's (ADR-0067, As
  built T77b): `credit_block` on `sales.sales_order`, the refusal of a
  delivery, `POST /v1/sales-orders/{id}:releaseCreditBlock` with
  `sales.order.credit_release`, and the events. No rule sets the person
  who releases apart from the one who confirmed (product owner,
  2026-11-12; plan question 11). The limit stays per customer and
  company.
- **Tests.** `internal/credit/check_test.go` (the two parts, the check,
  amounts out of range), `internal/sales/credit_test.go` (the block, the
  lock with `apitest.Serialized`, the release, currencies, tax);
  walkthrough `step_credit_block` (step 68), which also raises step 59's
  last limit so that step 63's order of 1824.41 CAD gross is within it.
- **With T79b** (posting a billing document as a customer invoice;
  batch 70): `sales.openOrders` (`internal/sales/credit.go`) subtracts
  the items of billing documents whose `status` is `posted`, which is the
  status T79b writes (`sales.Posted`). `TestOpenOrdersAndBilling` posts
  the document: the open orders fall by its gross, the open items rise by
  the invoice's gross and the exposure stays; an order billed and posted
  in full no longer counts. In the walkthrough step 63's order has left
  the exposure by step 68, its billing document posted and paid in step
  64, and step 67's order, confirmed and not billed, counts at its gross
  value, 2835.00 CAD.
- **What an order that cannot be valued does.** A confirmed order whose
  tax code or rate is later taken away refuses the customer's exposure,
  and with it every confirmation of that customer's orders once it has a
  limit, until the code or the rate is restored: the refusal names the
  order. Nothing is guessed.
- **The read is not bounded yet.** `sales.openOrders` reads every
  confirmed, unblocked order of the customer and leaves out those with
  nothing open; an order never leaves `confirmed`. With T79b posting
  billing documents, fully billed orders are still read, under the
  customer's key. The depth phase bounds it: a flag or status
  on an order billed in full, or a partial index on orders with
  something open. Not a tracker item (review round 1, a nit).
- **Not built, by the plan's "Later":** checking again at delivery or
  when an order changes (built by V063, below), automatic release on payment (built by V064, below), rejecting a
  blocked order, a worklist of blocked orders, approval of a release
  above an amount, group limits, risk classes.

### T77c Credit limit validity and reviews (migration 000392)

A limit gains a validity and a next review date
(`docs/design/plan-depth-3.md` §T77c); §2's "no validity period and no
review date" reads with these changes. Decided by default, from SAP
S/4HANA credit management's shape (a limit with a "valid to" date and a
date of its next check; stated from memory) and the ADRs:

- **Validity.** `valid_from` and `valid_to`, the company's first and last
  day the limit is used on, both included and either open (`null`: no
  start, no end). Every limit set before has both open, which is what the
  migration's nullable columns give it. A validity ending before it
  starts is refused (422 `credit.invalid_validity` naming `valid_to`;
  `credit_limit_validity_check`). The dates are set with the limit and
  changed by its merge patch, `null` clearing one; `limit` is no longer
  required in the patch, which needs one field at least.
- **Judged on the company's day.** The check at an order's confirmation
  (`Check`) and `GET /v1/credit-exposure` use a limit only when the
  company's day, in its time zone (`config.EntityDay` /
  `config.DocumentDay` with the context's clock), is within its
  validity. The exposure gives that day as `day`. The check reads the day
  only for a customer with a limit, after the customer's key and the
  limit's row are held, as before.
- **No valid limit is no limit.** Outside its validity the customer is
  treated as one without a limit: not restricted, `has_limit` false, no
  `limit` and no `available`, `is_within_limit` true (ADR-0066 §4's rule
  for a customer without a limit, which is the tenant's rule: no company
  setting changes it). `credit_limit_id` names the limit all the same, so
  a consumer knows a limit exists. Listed for the product owner: an
  expired limit then restricts nothing, as no limit does, rather than
  reading as zero. PO 2026-11-19: kept.
- **Reviews.** `next_review_on` is the day the limit's next review is
  planned for; a review is recorded by changing the limit (its amount or
  dates), the new review date with it. The worklist is
  `GET /v1/credit-limits?due_by=`: the limits whose next review or end of
  validity is on or before the day, those already past it included, by
  customer number as the list is. No index: it filters the tenant's
  limits, one per customer and company, beside the list's index by
  customer number, and is no report read (no budget test, as T77a's
  list).
- **Records.** The audit records carry the dates after and, for a
  change, before (`valid_from_before`, `valid_to_before`,
  `next_review_on_before`); `CreditLimitChanged` carries the dates after
  and is published for a change of the dates alone too.
- **Imports.** `credit` reads the configuration for the company's time
  zone alone (`Endpoints.Settings`, `config.Documents`); §1's "it does not
  read the configuration" reads "only for the company's day". The layout
  test lists `config` among its imports; no dependency direction changed.
- **Tests.** `internal/credit/validity_test.go` (the dates and their
  merge patch, the worklist, the company's day in Auckland's zone ahead
  of UTC's at both ends of a validity, through the check and the
  exposure), `db/credit_test.go`; walkthrough
  `step_credit_limit_validity`.

### T77d Approval of credit limit changes (migration 000393)

A new limit, or a change raising one or changing its validity, takes
effect only once a second person approves it
(`docs/design/plan-depth-3.md` §T77d); §2's "holds at once: there is no
approval" and §6 read with these changes. Decided by default, with
materials' governed changes (ADR-0082 §9, S1b) as the pattern:

- **Through the approvals context.** The object type
  `credit_limit_change`, approved by one holder of the fixed role
  `controller` (`approvals.DefaultCreditLimitRole`, as period unlocks and
  manual entries are), who needs the new approval permission
  `credit.limit.approve`, which agents never hold. The approver is never
  the requester (the approvals context's rule). `credit` imports
  `approvals` for its request type, as materials does; nothing imports
  `credit`, which stays a leaf; the composition root registers its
  handler (`credit.Approvals`, a `Locator` naming
  `/v1/credit-limit-changes/{id}`). A policy that asked no approval of
  the type would be refused, never applied unapproved.
- **What waits and what holds at once.** A change of an active limit
  applies at once when it raises nothing: its amount is not above the
  limit's and its validity stays (the next review date may change with
  it). A raise waits, and so does any change of the validity, which
  decides on which days the limit restricts at all (an earlier end would
  lift the limit, a later one keep it). A lowering bundled with a change
  of the validity waits whole. Product owner's brief, 18 Nov: a lowered
  limit takes effect at once.
- **A new limit is pending.** `POST /v1/credit-limits` writes the limit
  `pending` with the values asked for and its create change; it is not in
  effect (the check and the exposure treat the customer as one without a
  limit, naming it) until the change is approved, when it becomes
  `active`. Rejected or withdrawn, it stays `pending`, and a patch of it
  asks again, as it is or changed (a new create). A customer still has
  one limit row per company, so `credit.limit_exists` stays as it was.
  A pending limit counting as no limit: PO 2026-11-19: kept.
- **The change.** `credit.credit_limit_change`: kind `create` or
  `change`, the amount and dates asked for and, for a change, the limit's
  when asked (a create has none: its limit was never in effect), status
  `pending` then `applied`, `rejected` or `cancelled` once with
  `decided_at`, the approval request, who asked. One pending per limit
  (`credit_limit_change_one_pending`): a change of a limit with one
  waiting is 409 `credit.change_pending`. Applied, it writes its values,
  not a merge over the limit as it then is: nothing else can change the
  limit while it waits. Read with `GET /v1/credit-limit-changes`
  (filters limit and status, newest first) and `/{id}`, held to the
  companies the caller may act in, as limits are; the web workspace's
  approval page summarises it.
- **Lowering while a raise waits** is refused until the raise is decided
  (its requester may withdraw it). Applying the lowering and withdrawing
  the raise in one step would take the approval request's row lock after
  the limit's, the opposite of an approval's order, and could deadlock.
  Listed for the product owner and kept in the placeholder. PO
  2026-11-19: kept.
- **Versions.** A limit's version moves when it comes to name a change
  waiting and when it no longer does (rejected, withdrawn or applied), so
  its ETag follows what it shows.
- **Locks.** Applying, rejecting or withdrawing a change takes the
  customer's key in the company (`hold`), then the limit's row, then the
  change's, after the approval request's row the approvals context holds:
  the order a check of the customer's orders takes (key, limit). A
  request takes the limit's row, then writes the change and opens the
  approval request (a new row, no lock on another's). Nothing takes them
  the other way round.
- **Records.** Audit records `credit.credit_limit_change.request`,
  `.apply`, `.reject`, `.cancel` on the change (its limit, customer,
  company, kind, status and the values asked for); on the limit
  `credit.credit_limit.create` when it is asked for (pending) and
  `credit.credit_limit.change` when a change applies, at once or
  approved, naming the change (`credit_limit_change_id`).
  `CreditLimitChanged` is published only when the limit in effect
  changes: when a create or a change is applied, or at once; it gains
  `credit_limit_change_id`, null for a change at once. No event for the
  change's own steps: the approvals context publishes the request's.
- **Migration.** `status` on the limit (default `active`, which every
  limit set before is; a trigger keeps an active limit active), the
  table with its checks, the decided-once trigger, the column grants
  (what a change asks for never changes), the permission. The down file
  refuses while a limit is pending.
- **Tests.** `internal/credit/approval_test.go` (a raise approved, what
  waits and what holds at once, a rejection and a withdrawal, a pending
  limit not in effect and asked again, the approval serialized with a
  check by `apitest.Serialized`, the refused policy),
  `db/credit_test.go`; walkthrough `step_credit_limit` (step 59), the
  limits of steps 113 and 120 approved by Carla, and
  `step_credit_limit_approval`.

### T77e A worklist of blocked orders with their ages (migrations 000538, 000539)

One item of "later: order credit block variants" (the plan's §T77b,
Later): the credit manager's list of the orders waiting for a decision.

- **Where it lives.** The worklist and the rejection (T77f) are the sales
  context's, beside the block and its release (As built T77b): the
  orders, their block and the cancellation are sales', and credit is a
  leaf that reads and blocks nothing (§1, §4). Hosting them in credit
  would need a write port from a leaf into sales, a new dependency
  direction. No import changes; `internal/layout`'s table is unchanged.
  Decided by default.
- **The record of a block.** `sales.sales_order` keeps when an order was
  blocked (`credit_blocked_at`) and its gross value then, in its currency
  and the company's (`credit_block_gross`, `credit_block_gross_local`),
  as the confirmation or the change that blocked it valued it for the
  check: the whole gross value after a change, not the increase checked.
  The worklist shows the value as the block recorded it, not the order's
  value now: an order changed while blocked is not checked again, so its
  block concerns the value it had then. Written by
  `sales.Endpoints.ConfirmOrder` and `ChangeOrder` with the block, at the
  application's clock, as a release's time is; cleared by a release, so
  an order blocked again after a release records the new block. A
  trigger (`sales_order_credit_block_kept`) dates a block a server of
  the previous version writes during the rolling upgrade (the
  transaction's time, no amounts) and refuses any other change of the
  record. Orders blocked before the migration are dated by the audit
  record of the confirmation or change that checked their credit and
  blocked them (else their last update); their amounts stay absent, as
  the trail does not keep the gross value in the order's currency.
- **`GET /v1/credit-block-worklist`** (`getCreditBlockWorklist`): a
  company's `confirmed` orders whose `credit_block` is `blocked`, the
  longest blocked first (`blocked_at`, then id), filtered by customer,
  paged by cursor (the partial index `sales_order_credit_blocked`).
  Each with its number, version (for the `If-Match` of a release or a
  rejection) and date, its customer's number and name, its two amounts,
  `blocked_at`, `blocked_on` (the company's date then) and `age_days`,
  the company's date today (`today`, with `time_zone`) less `blocked_on`:
  the company's dates (product owner 2026-10-31), computed at the read.
  A block dated after the read (the database's clock ahead of the
  application's) is 0 days old. A blocked order cancelled with `:cancel`
  keeps `blocked` (As built T78d) and is not listed.
- **Permission.** `sales.order.read`, the permission by which the
  release's reader finds blocked orders today (`listSalesOrders`
  `credit_block=blocked`); a legal entity the caller cannot act in is
  404. Decided by default.
- **Tests.** `internal/sales/credit_worklist_test.go`
  (`TestCreditBlockWorklist`, `TestCreditBlockWorklistRecords`),
  `db/sales_credit_worklist_test.go`; walkthrough `step_credit_block`
  (step 68): two blocked orders, the older first.

### T77f Rejecting a blocked order (migrations 000538, 000539)

The second item: the credit manager's decision not to release a blocked
order.

- **`POST /v1/sales-orders/{id}:rejectCreditBlock`**
  (`rejectSalesOrderCreditBlock`), with a required reason and `If-Match`,
  under the release's permission, `sales.order.credit_release`: the
  order is cancelled by the existing cancellation
  (`sales.Endpoints.CancelOrder`'s path, `closeOrder`), its status
  `cancelled` with the reason, who and when, and its `credit_block`
  moves from `blocked` to `rejected`, so a rejection reads apart from a
  cancellation of a blocked order, which keeps `blocked`. Only a
  `confirmed` order whose block is `blocked` is rejected (409
  `sales.order_not_credit_blocked`; a cancelled one 409
  `sales.invalid_status`). Audited as
  `sales.sales_order.reject_credit_block` (the reason and the block
  before), its refusals too (`httpapi.RefusalsAudited`), and published as
  SalesOrderChanged with the final state; nothing is posted. The order's
  revenue contract ends as a cancelled order's does (ADR-0068, As built
  T81e).
- **Nothing delivered, or refused.** The brief took it that nothing can
  be delivered or billed on a blocked order. That holds for an order
  blocked at its confirmation (a blocked order takes no delivery, so no
  billing), but not for one blocked again by a change after a delivery
  (As built T78d): such an order is refused as its cancellation is (409
  `sales.order_delivered`, `TestCreditBlockRejectionRefused`), what was
  delivered staying. Rejecting the rest of such an order is an item's
  rejection, which the sales order variants' item rejection builds.
- **The exposure.** A blocked order counts in no exposure (As built T77b)
  and a cancelled one neither (`openOrdersOf` reads confirmed, unblocked
  orders), so a rejection gives nothing back and changes no exposure
  (`TestCreditBlockRejected`): the rule a cancelled order follows today.
- **People only.** `x-agent: false`; the credit agent's and the
  collections agent's never lists hold `releaseSalesOrderCreditBlock`
  and `rejectSalesOrderCreditBlock`, and the demand agent's (every write
  of sales orders) the rejection too.
- **Tests.** `internal/sales/credit_worklist_test.go`
  (`TestCreditBlockRejected`, `TestCreditBlockRejectionRefused`),
  `db/sales_credit_worklist_test.go` (`TestSalesOrderCreditBlockRecord`,
  `TestSalesOrderCreditBlockDownRefused`: 000538's down refused, under
  `row_security = off`, while an order is rejected or a block records its
  value, a guard added at batch 105F's integration); walkthrough
  `step_credit_block`: the third order rejected with a reason.
- **Not built (the leaf's remainder):** checking again at delivery or
  when an order changes (built by V063, below), automatic release when a payment brings the
  customer within the limit (built by V064, below), and approval of a release above an amount,
  a security posture and money question for the product owner.

### As built A008: credit limits taken over from SAP (po:2026-12-02)

A migration run sets the credit limits it takes over from SAP's credit
data (ADR-0063 As built A008) through `credit.Migration.TakeOver`: the
limit is checked and inserted as `createCreditLimit` does
(`insertLimit`), its create change requested (`insertChange`) and then
applied at once by the run (`Apply`), so it is active, audited and
published as CreditLimitChanged without a second person's approval, as a
migrated partner's create change is applied (product owner 2026-11-02).
The run is the governed act; a pending limit would count as none
(product owner 2026-11-19). `credit.Migration.Limits` reads the customers'
limits for the run's load and reconciliation; integration reads them
through an adapter in `internal/app`, since no context imports credit
(§1). A limit stays in the company's currency (§2): SAP's limit of an
area in another currency, of an area spanning several company codes, or
checked against another customer's is reported, not loaded. The approval
bypass for migrated limits alone was kept by the product owner on 6
December 2026 (security posture).

### A011 An advance at the gross amount received (po:2026-12-05)

The product owner decided on 2026-12-05 that a received customer advance
counts in the exposure at the gross amount received (ADR-0063 As built
A011, where the rule and its tests are). In credit: `measure` takes what
the customer owes from `owed`, which adds to each open special G/L item
the output tax its advance still holds. Credit declares the port
`credit.Advances` (`AdvanceTax`: the tax left in the company's currency
as booked, keyed by the special item each advance has open), answered by
`receivables.Endpoints.AdvanceTax`, which the composition root wires
(`app.salesAndCredit`), as `credit.OpenOrders` is answered by sales.
Credit imports nothing of receivables and stays a leaf; no dependency
direction changed and `internal/layout`'s table is unchanged. The tax is
read after the open items and counted only beside the item it is keyed
by among them, so a change committed between the two reads counts the
advance as booked, never its tax alone nor twice. Every reader of the
exposure, the read, the check at confirmation and on a raising change,
and the credit agent through the read, gets it from that one place.

### As built V063: credit checked again at delivery and when an order changes (po:2026-12-02 · po:2026-12-20; migration 000636)

The approved list's V063 (product owner 2 December: "check credit again
at delivery and when an order changes", a later slice then; built from 20
December) lifts T77b's "the order is not checked again" and T78d's "a
blocked order is not checked again". SAP's credit management checks at
the sales order, at the delivery's creation and at the goods issue, and
again on a credit-relevant change (stated from memory, for the SAP
specialist); the choices below follow it where the ADRs leave room.

- **At the creation of an outbound delivery** (`sales.Endpoints.Ship`,
  which `createOutboundDelivery` calls under the order's row lock;
  `deliveryCheck` in `internal/sales/credit.go`). A confirmed order not
  blocked (`none`) is checked again: the customer's exposure, which holds
  what is open of the order, is compared with the limit in effect
  (`credit.Endpoints.Check` with an amount of zero). Credit is asked first
  and the order valued only for a customer with a limit in effect, so a
  customer without one is answered without a valuation. Over the limit,
  the delivery is created all the same and the order is blocked
  (`credit_block` `blocked`, its block's record dated and valued at the
  order's whole gross value as a confirmation's is, T77e), audited as
  `sales.sales_order.check_credit` naming the delivery and published as
  SalesOrderChanged and SalesOrderCreditBlocked: the amount checked is
  what is open of the order (not yet billed) and the exposure reported is
  without it, so the two together are what was compared, as at a
  confirmation. The goods issue of a blocked order is refused (409
  `sales.order_credit_blocked`, as before), so nothing ships until a
  credit manager releases the block or, once the delivery is cancelled,
  rejects the order. The answer to the delivery's creation says so
  (`sales_order_credit_blocked` true, not stored: a later read of the
  delivery leaves it out, the order's `credit_block` saying whether it is
  blocked still). The shipping's audit record
  (`sales.sales_order.ship`) carries the check (`credit_check`), within
  the limit or not. Decided by default: (1) the delivery is created and
  the order blocked rather than the delivery refused: a refused request
  rolls its work back (ADR-0046), so a refusal could leave nothing on the
  credit manager's worklist to release, while a blocked order waits there
  with its age and the block stops the goods issue, which is what ships
  (SAP blocks the delivery for picking and goods issue, from memory);
  (2) the check is at the delivery's creation, not again at its goods
  issue, which refuses a blocked order as before; (3) an order a credit
  manager released is not checked at a delivery: the release is their
  decision, which a change raising the order's value ends (T78d); (4) a
  delivery confirmed by hand (`confirmSalesDelivery`, items not kept in
  stock) is not checked: it records a delivery that has happened, and
  blocking it would not stop it; (5) the customer is stopped whatever took
  it over the limit (new invoices, a lowered limit, other orders), which
  is the point of the check. Listed for the product owner.
- **When a change moves a blocked order's value** (`valued`,
  `blockedCheck`). A confirmed order blocked for credit whose net value a
  change moves, up or down (a quantity or price, an item added or removed,
  an item's rest rejected, T78f, or its rejection withdrawn, T78g), is
  checked again: what is open of it after the change, the items' net
  values less what posted billing documents billed of them (the rule of
  the exposure's open orders, `postedOfItem`), with their output tax,
  with the exposure, which does not hold a blocked order and holds its
  billed part as open items while unpaid; an order billed of nothing is
  checked whole, as at its confirmation. Within
  the limit the block is lifted: `credit_block` `none`, its record
  cleared, the change kept with `credit_block_before` `blocked` and
  `credit_block_after` `none`, SalesOrderChanged published. Over it the
  order stays blocked: its record keeps the day the block began, which the
  worklist ages it by, and takes the order's whole gross value after the
  change (the worklist showed
  the value at the block before, T77e, since nothing checked it again);
  no second SalesOrderCreditBlocked, the order being blocked already. The
  audit record's `credit_check` says `block_kept`. A change that leaves the
  value as it is (the requested delivery date, the payment term) takes no
  check. Decided by default: a lifted block reads `none`, not `released`,
  since no credit manager released it: the check found the order within
  the limit, as a confirmation does; it then counts in the exposure and is
  checked at its delivery like any other. A release stays the credit
  manager's alone. Listed for the product owner.
- **Unchanged.** A confirmed order not blocked whose value a change raises
  is checked for the increase and blocked over the limit (T78d), a release
  included; a lower value of an order not blocked or released takes no
  check, as it takes no more room.
- **Events and audit.** SalesOrderCreditBlocked gains `occasion`
  (`confirmation`, `change`, `delivery`; optional, an open enum, always
  sent from V063), and its `checked_amount` and `exposure` say what each
  occasion checks; the audit records' `credit_check` carries `occasion`.
- **Locks.** The check at a delivery takes the order's row (Ship), then
  the customer's key and the limit's row (`Check`), the order a
  confirmation takes them in; a change of a blocked order takes them as a
  change of any order does. Nothing takes them the other way round.
- **Schema.** Migration 000636 admits the two new moves of the block
  (`sales_order_confirmed_once`: a confirmed order blocked without a
  change; a kept change lifting a block) and the record's (a lift clears
  it as a release does; a change keeping a block may give it a new value,
  never a new date). Its down restores 000538's functions and refuses
  nothing: the rows the new moves leave are rows the old rules hold. Tests
  in `db/sales_credit_recheck_test.go`.
- **Problem codes.** `createOutboundDelivery` may now answer the
  valuation's refusals of a customer with a limit (422
  `sales.unknown_tax_code`, `ledger.no_exchange_rate`,
  `sales.amount_too_large`, `credit.amount_too_large`), as a confirmation
  does: an order of the customer that cannot be valued refuses its
  exposure.
- **Tests.** `internal/shipping/credit_recheck_test.go`
  (`TestCreditCheckedAtDelivery`), `internal/sales/order_change_test.go`
  (`TestOrderChangeCreditCheck`), the cross tests
  `TestRejectedRestOfABlockedOrder` and
  `TestWithdrawalOfABlockedOrReleasedOrder` read with the lift;
  walkthrough `step_credit_recheck` (step 193).

### As built V064: a credit block released by a payment (po:2026-12-02 · po:2026-12-20; migration 000647)

The approved list's V064 (product owner 2 December: "release a credit
block automatically when a payment brings the customer within limit",
a good-to-have; built from 20 December). SAP's credit management checks
blocked documents again when the customer's exposure changes, a payment
included, and releases those within the limit (stated from memory, for
the SAP specialist); the choices below follow V063 where this ADR leaves
room.

- **Trigger.** Receivables publishes IncomingPaymentApplied when an
  incoming payment is applied to open items (T75c, T75h). The sales
  context consumes it from the bus (`sales.CreditReleases`, the durable
  consumer `sales-credit-releases`, wired in `cmd/erp-server`'s
  `startRelay` beside the revenue and webhook consumers), in the event's
  tenant, as the system's principal (`sales.ReleaseActor`): the person
  who applied the payment did not ask for a release and need not hold
  `sales.order.credit_release`. Sales does not import receivables; the
  event's fields read are the payment's id and number, its company, the
  payer and each customer it paid (`customers`, T75h).
- **The rule** (`releaseWithin` in `internal/sales/credit_release.go`).
  For each customer the payment paid, the customer's orders of the
  payment's company that are `confirmed` and `blocked` are checked again,
  the longest blocked first (`credit_blocked_at`, then id: the
  worklist's order, T77e), each as a change checks a blocked order
  (`blockedCheck`, V063, with occasion `payment`): what is open of it,
  with the customer's exposure. One within the limit has its block lifted
  (`none`, its record cleared) and then counts in the exposure the next is
  checked against. The first one over the limit stops the run: it and
  every younger order stay blocked, written nothing, so a smaller younger
  order never takes the room an older one waits for. Decided by default,
  listed for the product owner: (1) oldest first, and only while the
  customer stays within the limit, the run stopping at the first order
  that does not fit (first come, first served; SAP's automatic re-check
  orders by date too, from memory); (2) a lifted block reads `none`, not
  `released`, as V063's lift by a change: no credit manager released it,
  and SalesOrderCreditReleased, which names the person, is not published;
  (3) a customer without a limit in effect any more is within it, so its
  blocked orders are all lifted, as a confirmation would not block them;
  (4) only IncomingPaymentApplied triggers the check: a credit memo, a
  payment on account applied later (IncomingPaymentOnAccountApplied), a
  raised limit or a cancelled order lower the exposure too, but leave the
  blocked orders to the credit manager or to the next payment (listed as
  a gap, not built).
- **Audit and events.** Each lift is audited as
  `sales.sales_order.check_credit` by the system, its `credit_check`
  carrying `occasion` `payment`, the amount checked, the limit and the
  exposure, with `credit_block_before` `blocked` and the payment's id and
  number (`incoming_payment_id`, `incoming_payment_number`), and published
  as SalesOrderChanged (`credit_block` `none`) through the sales outbox in
  the same transaction (ADR-0007, ADR-0011). An order left blocked writes
  nothing. `occasion` `payment` never reaches SalesOrderCreditBlocked: the
  check only lifts.
- **Idempotency.** The event's id is recorded in `sales.inbox` in the
  transaction that lifts the blocks, so a second reading changes nothing;
  the same payment published again under another id finds the lifted
  orders `none` and the others still over the limit, and writes nothing.
- **Refusals and failures.** A malformed event, or one whose subject
  names another tenant, is logged and acknowledged; a company that is not
  there leaves nothing to check. A customer whose blocked order cannot be
  checked (a 4xx refusal of its valuation: a tax code no longer an output
  code, no exchange rate, an amount too large) is logged and its run
  stops there, the orders lifted before staying lifted and the payment's
  other customers checked all the same; the blocks left wait for a
  person. A refusal standing for a database error is not one of these: a
  database error rolls the whole reading back, the inbox record with it,
  and the event is read again.
- **Locks.** A customer's blocked orders are locked `FOR UPDATE` first,
  all of them in the run's order, and only then the customer's limit, by
  the first check (`credit.Endpoints.Check`): the order a change or a
  delivery takes an order's row and the limit in, so the consumer and a
  person's request never wait for each other in a circle. The payment's
  customers are taken in the order of their ids (`release`), whatever the
  event's order, so two payments of the same customers lock them in the
  same order too.
- **Schema.** Migration 000647 admits the new move in the order's change
  rule (`sales_order_confirmed_once`): a confirmed order's block from
  `blocked` to `none` without a change. 000636's record trigger already
  clears the block's record on a lift. Its down restores 000636's rule and
  refuses nothing: an order lifted by a payment reads as one never
  blocked. Tests in `db/sales_credit_release_test.go`
  (`TestSalesOrderCreditReleaseRules`, `TestSalesOrderCreditReleaseRecord`,
  `TestSalesOrderCreditReleaseDown`).
- **Contract.** No new operation or field: IncomingPaymentApplied and
  SalesOrderChanged say who reads and what is published,
  `createIncomingPayment`, `confirmSalesOrder`, the order's
  `credit_block` and `getCreditBlockWorklist` say a payment may lift a
  block, and SalesOrderCreditBlocked's `occasion` says `payment` is never
  sent there.
- **Tests.** `internal/sales/credit_release_test.go`
  (`TestCreditReleasedByPayment`: the oldest lifted, the next over the
  limit stopping the run, the event read twice and published again
  changing nothing; `TestCreditReleaseSkipsAndRefuses`;
  `TestCreditReleaseDatabaseFailures`; `TestPaymentContexts`;
  `TestRefused` in `credit_release_internal_test.go`); walkthrough
  `step_credit_release` (step 202): Ruth first releases Northwind's orders
  still blocked from earlier steps, which the check would take first;
  Northwind then pays an invoice, its first new blocked order is released
  by the consumer and the second, over the room left, stays on the
  worklist. Step 143's conditional release now gives the turn back to
  Sally: with V064 an order lifted by an earlier payment counts in the
  exposure again, so its order there may be confirmed blocked.
  Step 193 (`step_credit_recheck`, V063) runs right after step 192's
  payment of Northwind, whose check the consumer reads from the bus a
  moment later: batch 144's integration found it lifting an older blocked
  order of Northwind in the middle of step 193, once Ruth had raised the
  limit, which moved the exposure the step measures. Step 193 now starts
  as step 202 does, Ruth releasing Northwind's orders still blocked from
  earlier steps (`release_left_blocks`), so the check finds nothing to
  lift.

### As built T77g: an order's tax for the credit check is valued on its pricing date (po:2026-12-25; no migration)

**UNSIGNED: to be confirmed by the tax adviser.** This is a valuation
rule for the customer's credit, decided by the product owner; it is no
statement of tax law and cites no regulation.

- **The decision** (product owner, 2026-12-25): "for the credit check,
  value a sales order's tax on the pricing date, as its prices, tax
  codes and the quotation already are. Build it unsigned, for the tax
  adviser to confirm."
- **Before.** The output tax in an order's value was the one its items'
  tax codes gave on the order's date (`sales_order.order_date`), in
  every valuation: `linesOf` for the checks and `openOrders` for the
  exposure (`internal/sales/credit.go`). An order never repriced was and
  is valued the same: its pricing date is its date. Only an order a
  repricing (V275) gave a later pricing date differed: its items were
  priced, and their tax codes checked, on the pricing date, and its tax
  valued on the order's date.
- **The rule.** The tax is the calculator's (`internal/tax`) over the
  items that carry a tax code at the rates of the order's pricing date
  (`pricedOn`: `pricing_date`, else `order_date`), rounded as before.
  It holds wherever the order is valued for credit, since all of them
  value it through `valuation.gross` from `openOrder.TaxDate`: the
  confirmation (`creditCheck`), a change's increase (`increaseCheck`),
  the check of a blocked order again at a change or after a payment
  (`blockedCheck`, V063 and V064), the check at an outbound delivery's
  creation (`deliveryCheck`), the value a block records, the amounts of
  SalesOrderCreditBlocked, and the customer's exposure
  (`sales.Endpoints.OpenOrders`, behind `GET /v1/credit-exposure` and
  every check's exposure). The same order therefore has the same value
  whatever day it is checked on. Nothing is stored and nothing migrated:
  the value is calculated at each check, as before. An order repriced
  before T77g is valued on its stored pricing date from now on. A
  repricing checks the tax codes of the items it prices again only, so
  such an order could hold an item with an entered price, or a billed
  one, whose code has no rate on that day; its valuation, and with it
  its payer's exposure and checks, would then be refused (422
  `sales.unknown_tax_code`, naming the order and the item) until the
  code has a rate on that day in the company's configuration. Repricing
  (V275) merged days before T77g, in a product not yet in use, so no
  such order is expected; from T77g a repricing of a confirmed order
  that would make one is refused.
- **A repricing values the order again.** A change with `reprice` that
  moves a confirmed order's pricing date moves the day its tax is valued
  on, so `valued` treats it as a change of the order's value though its
  net value may stay: an order not blocked is checked on the increase of
  what is open of it with its tax, the order as it was on its former
  pricing date against the order as the change leaves it on the new one
  (no increase: no check, and no credit check in the change's audit
  record). `increaseCheck` takes the increase from the open parts
  (`openPart`) from T77g, for every change: the day moves for a billed
  item too, whose value is the customer's open item and not the
  order's, so the whole order's difference would no longer be what the
  exposure moves by (review round 1); the value a block records stays
  the whole order's. A change that does not move the day and raises the
  net value without raising what is open in the company's currency
  still records its check with an amount of zero or less and no limit asked, as
  before T77g. An order
  blocked for credit is checked again whole, lifted within the limit. A
  tax code of an item that is no output tax code of the company with a
  rate on the new day refuses the repricing of a confirmed order (422
  `sales.unknown_tax_code`, naming the order, the item and the pricing
  date) rather than leave an order the exposure cannot value; a draft is
  not valued until its confirmation, which refuses the same way.
- **Unchanged.** No posting, billing document, invoice or tax return:
  billing calculates its tax on its own tax date (V294). The rate into
  the company's currency of an order in another stays the order date's
  (T77b above, decided by default; the decision names the tax). The
  liquidity forecast's open orders (`CashOrders`, ADR-0051 As built
  T53l1) keep their tax on the order's date: the decision names the
  credit check, and that read has a performance budget of its own;
  whether it should follow is listed for the product owner. A
  quotation's tax was on its pricing date already (ADR-0067 As built
  V244).
- **Contract.** No operation, field or problem code is new; the
  descriptions of `getCreditExposure`, `CreditExposure.open_orders`,
  `confirmSalesOrder`, `changeSalesOrder`, `SalesOrder.pricing_date` and
  SalesOrderCreditBlocked's `gross_amount` name the pricing date;
  `checked_amount` and `changeSalesOrder` say a change checks the
  increase of what is open of the order; `getLiquidityForecast` says its
  tax stays the order date's. The
  refusal's detail reads "on the order's pricing date" (a quotation's:
  "on the quotation's pricing date").
- **Decided by default:** (1) the exchange rate stays on the order's
  date; (2) a repricing that moves the day and no net value is checked
  for credit as above, rather than left for the next check to find; (3)
  the liquidity forecast is left as it is; (4) no walkthrough step: the
  story's orders are made and repriced on the day of the run, so an
  order's date and its pricing date are one day there, and showing the
  difference would need a tax rate that changes on the day of the run,
  which no pack holds; the evidence is in the tests.
- **Tests.** `internal/sales/credit_pricing_test.go`:
  `TestCreditValueOnThePricingDate` (a tax code at 19%, 16% and 25% over
  three periods, rates of the test's own: the confirmation ten days
  after the order's date, the exposure, a repricing, a later change on a
  day with another rate, a repricing that moves no price and blocks the
  order, the block's recorded value, a payment's check on a later day)
  and `TestRepricingRevaluesCredit` (a value that falls takes no check,
  nor does a net value that rises under a lower rate; the delivery check
  of the repriced order; a released order kept or blocked again; a
  blocked order that now fits is lifted; a code without a rate on the new
  day refuses the repricing), `TestRepricingABilledOrder` (the increase
  is the open part's, both ways), `TestRepricedOrderRateDate` (the
  exchange rate stays the order date's) and
  `TestRepricingAnOrderNotValuedBefore` (a code without a rate on the
  former day refuses the repricing). The database error paths are
  those of the existing failure tests, which fail each statement of a
  change in turn: the step adds no statement of a new kind.
- **For the tax adviser:** is the pricing date an acceptable day to
  estimate an open order's output tax on for credit control, given that
  the invoice calculates its tax on its own tax date?
