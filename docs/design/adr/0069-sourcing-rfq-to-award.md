# ADR-0069: Sourcing, RFQ to award

**Status:** accepted (T82a, 2026-11-12; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding on T82a's last commit). It decides
the slices T82a-T82d (`docs/design/plan-breadth-week2.md`, Lane C). Each
slice records what it built under "As built"; all four are there now. The defaults taken are listed at the end for the product
owner's digest.

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's group Sourcing and procurement › Sourcing, RFQ and bid analysis
has three placeholders: RFQ events, Bid comparison agent and Award to
contract. `plan-breadth-week2.md` splits them into the slices T82a (an RFQ
created and published), T82b (the suppliers' quotations recorded), T82c
(the quotations compared) and T82d (the RFQ awarded to a contract), and
asks T82a to write this ADR. The agent that reads the comparison and
recommends an award stays an open leaf for week 3.

What the design already settles:

- The procurement context (03 §3.8) holds requisitions, contracts and
  purchase orders; a contract is a draft with items priced per material
  key, released by a person (`internal/procurement/contracts.go`). An item
  names what is bought by a description and a `material_key`; there is no
  material master (plan, Boundaries).
- A supplier an order can be placed with is an active business partner in
  the supplier role, set up in the legal entity and not blocked for
  posting (`partner.Supplier.Usable`, `procurement.supplier_not_usable`).
- A document dated "today" takes the company's date in its time zone
  (`config.Config.CompanyDay`, T72n5), and a document number is drawn from
  the company's range for that date's fiscal year.
- ADR-0003 (RLS), ADR-0005 (money in minor units), ADR-0007 (outbox),
  ADR-0008 (row locks and state guards), ADR-0011 (audit), ADR-0053
  (slices, headless first). Events name a business partner by id and
  number, never by name (product owner, 2026-11-05).

Nothing settles what an RFQ is here: what it holds, who answers it, how
quotations are compared and what an award creates. This ADR decides them
at the level the four slices need.

## Decision

### 1. An RFQ is a document of the procurement context

Requests for quotation, supplier quotations and their items are new
tables of the existing `procurement` context (schema `procurement`,
package `internal/procurement`, each slice's handlers in a file of its
own): no new context, and no new import between contexts. An RFQ is
**free-standing**: it does not come from a requisition.

An RFQ belongs to a legal entity and has a document number from the
company's `rfq` number range, the **currency** quotations are given in, a
**due date** quotations are due by, **items** and the **suppliers
invited**. It is `draft` when created and `published` once; T82d adds
`awarded`. Nothing else changes an RFQ in the first version: a draft is
published as created.

### 2. Items carry a quantity and no price

An RFQ item names what is bought as a contract item does: a description
and a `material_key`, unique in the RFQ, with the quantity asked for and
its unit of measure (as a requisition's quantity: a positive plain
decimal, `numeric(20,6)`), and the general ledger account it is bought
on, one the legal entity can post to. The material key and the account
are there because an award makes the RFQ's items a contract's (§7), whose
items need both. An item has no price: prices are the quotations'.

### 3. Suppliers invited

An RFQ invites at least one supplier, each once. Each must be a supplier
an order could be placed with in the legal entity (the check a purchase
order's supplier passes), when the RFQ is created and again when it is
published. The RFQ keeps the order the suppliers were named in. The API
shows each by id, number and name (read from the partner context); events
and audit records carry the id and the number only.

### 4. The due date and publication

The due date is not before the legal entity's date today in its company's
time zone, when the RFQ is created and again when it is published; the
refusal names that date and the zone. Publishing reads the RFQ under its
row lock at the version the caller read (`If-Match`) and moves it from
`draft` to `published` once; a second publication is refused (409).
Publishing is by permission, with no approval request. The due date is
informative after publication in the first version: recording a quotation
after it is not refused (sealed bids opened at the due date are left for
later).

### 5. Events and audit

Every change is audited (`procurement.rfq.create`, `.publish`, and the
later slices' actions) and published in the same transaction through the
procurement outbox: `RfqChanged` with the RFQ as the change left it
(`change`: `created`, `published`), and `RfqPublished` for a publication,
which names the suppliers invited by id and number. T82b adds
`SupplierQuotationRecorded` and T82d `RfqAwarded`, each naming the
supplier by id and number. None is offered to webhooks in the first
version.

### 6. Permissions

`procurement.rfq.read` reads RFQs, their quotations and the comparison;
`procurement.rfq.manage` creates and publishes an RFQ and records
quotations; `procurement.rfq.award` (T82d) awards one. A caller sees the
RFQs of the legal entities it may act in; another company's is answered
as missing (04 §4.9). None is an approval permission in T82a and T82b.

### 7. Quotations, comparison and award (T82b-T82d)

- **T82b.** The buyer records each invited supplier's quotation against a
  published RFQ: a price per RFQ item in the RFQ's currency, positive, per
  the RFQ item's unit, with a price unit; the supplier's reference and the
  date the quotation is valid until. A supplier has one quotation per
  RFQ. A quotation may leave items out and then reads as incomplete. Its
  total is the sum of quantity × unit price ÷ price unit over the items it
  prices, exact in minor units (`money.Scale`, `money.Sum`).
- **T82c.** The comparison is computed on read and stores nothing:
  complete quotations valid on the company's date today, ranked by total,
  the lowest price per item marked; incomplete or expired quotations
  unranked; invited suppliers without a quotation listed as not having
  answered.
- **T82d.** An award goes to one quotation as a whole and creates a draft
  contract with that supplier (`draftContract`): the RFQ's items at the
  quoted prices, the target value the quotation's total. The RFQ, its
  quotations and the contract change in one transaction; the contract is
  released afterwards as any contract.

## Alternatives

- **A new `sourcing` context.** Rejected for the first version: an award
  writes a contract, so a separate context would need a port into
  procurement and a cross-context transaction for three tables that share
  procurement's suppliers, accounts, numbering and items.
- **An RFQ changed after it is created (PATCH).** Left out: the plan's
  first version has create and publish only; a draft that is wrong is
  left unpublished and created again.
- **Suppliers answering themselves.** That is the supplier portal or the
  supplier network, outside the first version; the buyer records what the
  suppliers sent.

## Consequences

- An RFQ cannot be withdrawn, closed without an award or changed; these
  are the "later" leaf's.
- An RFQ's items need a material key and an account although the RFQ
  posts nothing: the price of awarding to a contract without asking for
  them again.
- A tenant needs an `rfq` number range per company and fiscal year; a
  company without one is refused with `config.no_number_range`, as for
  every document type.

## Defaults chosen (for the product owner's digest)

1. An RFQ is free-standing, in one currency, with a due date; it is
   published by permission, without approval.
2. The suppliers invited must each be one an order could be placed with,
   checked when the RFQ is created and when it is published.
3. An RFQ item carries a material key (once per RFQ) and an account, as a
   contract item does, because an award makes it one.
4. The due date is checked when the RFQ is created and published, not when
   a quotation is recorded.
5. `RfqChanged` is published for every change of an RFQ and `RfqPublished`
   beside it for a publication; neither is offered to webhooks yet.
6. The API shows what an RFQ names with what its consumer needs: a
   supplier invited by id, number and name, the company by id, code and
   name, an item's account by id, number and name (REVIEW.md; the older
   procurement documents show a company and an account by id alone).
7. A quotation's validity date is recorded as given: one already past is
   not refused when it is recorded (the comparison, T82c, leaves an
   expired quotation unranked).
8. A quotation is not changed or withdrawn: a wrong one stays, as revised
   quotations are the "later" leaf's.
9. A quotation's total is computed from its prices and the RFQ's
   quantities on each read, never stored.
10. The comparison (T82c) is by price alone and compares amounts, exact
    in minor units. Equal totals share a rank (1, 1, 3) and stand in the
    order their suppliers were invited, as every other group of rows
    does.
11. The lowest price of an item is the lowest amount (the RFQ's quantity
    at the quoted price) among the quotations not expired, an incomplete
    one included; every price at that amount is marked. An expired
    quotation's price is never marked: it no longer holds.
12. A quotation valid until the company's date today is still valid that
    day; it is expired from the next.
13. The comparison is readable for an RFQ in any status and is not paged:
    an RFQ invites at most 100 suppliers and holds at most 1,000 items,
    so at most 100 rows of 1,000 prices each, the bounds of a page of
    the RFQ's quotations (up to 500 quotations of 1,000 prices).
14. An award (T82d) goes to any quotation the comparison ranks, not only
    the lowest; no reason is recorded when it is another (the "later"
    leaf's). It is by permission `procurement.rfq.award`, without an
    approval request, and human-only (`x-agent: false`): an award commits
    the company to a supplier, and the week 3 agent recommends, never
    awards.
15. The award asks for the contract's validity (`valid_from`, `valid_to`);
    nothing in an RFQ or a quotation gives it. The quotation's `valid_until`
    is how long the offer stands, not the contract's term.
16. The winning supplier must still be one an order could be placed with,
    and the RFQ's accounts still postable, when the RFQ is awarded: the
    contract's own checks, run again.
17. The award is one audit record on the RFQ (`procurement.rfq.award`,
    naming the quotation awarded and those not awarded) beside the
    contract's own (`procurement.contract.create`); the quotations get no
    records of their own, their outcome being the award's.
18. The link is kept once, as `contract_id` on the RFQ; the contract's
    `rfq_id` is read through it.
19. A quotation whose total rounds to zero cannot be awarded: a
    contract's target value is above zero
    (`procurement.invalid_amount`).

## As built

### T82a RFQ created and published (migration 000285)

- **Schema.** `procurement.rfq` (company, number unique per company,
  currency, due date, status `draft` or `published`, version),
  `procurement.rfq_item` (item number, material key once per RFQ,
  description, quantity above zero, unit, account) and
  `procurement.rfq_supplier` (the supplier once per RFQ, `invite_no` its
  place in the invitation), each with RLS and `tenant_id` first. Trigger
  `rfq_lifecycle`: an RFQ starts as a draft, keeps its company, number,
  currency and due date, and stays published. Items and suppliers are
  written only while the RFQ is a draft (`check_rfq_is_draft`, which reads
  the RFQ `FOR SHARE`) and are never changed or deleted. Permissions
  `procurement.rfq.read` and `procurement.rfq.manage`. Schema tests in
  `db/rfq_test.go`.
- **API.** `POST /v1/rfqs` (idempotent by its key), `GET /v1/rfqs`
  (filters `legal_entity_id`, `supplier_id` for the RFQs a supplier is
  invited to, `status`, `document_number`; cursor paging by `due_date` or
  `document_number`), `GET /v1/rfqs/{id}` and `POST /v1/rfqs/{id}:publish`
  (`If-Match`). Refusals name the request's own field: `supplier_ids[i]`
  for a supplier that cannot be ordered from
  (`procurement.supplier_not_usable`) or is named twice
  (`procurement.rfq_supplier_repeated`), `due_date` for a date before the
  company's today (`procurement.rfq_due_date_past`, with the date and the
  zone), `items[i]…` for an item. At publication a supplier blocked since
  is refused as `suppliers[i].supplier_id`, its place in the RFQ.
- **Code.** `internal/procurement/rfq.go` and `rfq_api.go`.
  `Endpoints.supplier`'s check is `supplierAt`, which takes the field it
  refuses by. An RFQ is shown named (`Endpoints.named`): its suppliers
  through `Endpoints.Partners` (`SupplierNames`, wired to
  `partner.Payees`), its items' accounts through `Endpoints.AccountNames`
  (wired to `ledger.AssetReads`), each in one call for a page, and its
  company's code and name from the directory.
- **Events.** `RfqChanged` (`created`, `published`) and `RfqPublished`
  with the suppliers invited by id and number, each naming the company
  by `legal_entity_code` beside its id, in `api/asyncapi.yaml`.
- **Number range.** `rfq`: the walkthrough's tenant and the test fixture
  have one (`RQ`). The configuration generated from an SAP extract
  (`internal/delivery/sapconfig`) does not add one yet, as it adds none
  for customer invoices.
- **Walkthrough.** `step_rfq` (step 60): an RFQ for two items with two
  suppliers invited, a supplier named twice and a past due date refused,
  published once.

### T82b Supplier quotations recorded (migration 000286)

- **Schema.** `procurement.supplier_quotation` (its RFQ and supplier, the
  supplier's reference, `valid_until`, status `recorded`, version): one
  per RFQ and supplier (`supplier_quotation_once`), only of a supplier the
  RFQ invites (`supplier_quotation_invited`, a foreign key to
  `rfq_supplier`) and only for a published RFQ (trigger
  `supplier_quotation_of_published`, which reads the RFQ `FOR SHARE`).
  `procurement.supplier_quotation_item`: a price above zero and a price
  unit for one item of the quotation's RFQ (foreign keys to the quotation
  within its RFQ and to `rfq_item`), once per quotation. Neither is
  changed or deleted (T82d grants what an award sets). The total is not
  stored. Schema tests in `db/supplier_quotation_test.go`.
- **API.** `POST /v1/rfqs/{id}/quotations` (`procurement.rfq.manage`,
  idempotent by its key) reads the RFQ under its row lock, so the
  quotations of one RFQ are recorded one after another and T82d's award
  waits for them; a supplier's second quotation is refused (409
  `procurement.quotation_exists`, from `supplier_quotation_once`), a draft
  RFQ refuses every quotation (409 `procurement.invalid_status`) and a
  supplier the RFQ does not invite is refused by `supplier_id` (422
  `procurement.supplier_not_invited`). A price is refused by its own
  place: `items[i].rfq_item_no` for an item the RFQ lacks
  (`procurement.unknown_rfq_item`) or prices twice
  (`procurement.quotation_item_repeated`), `items[i].unit_price` for
  another currency or a price not above zero. `GET
  /v1/rfqs/{id}/quotations` (`procurement.rfq.read`; filter `supplier_id`;
  cursor paging by `created_at`) lists them. A quotation has no address of
  its own: the `Location` of a recorded one is the list filtered to its
  supplier, which holds it alone.
- **Representation.** Each quotation carries its RFQ's id and number, its
  supplier by id, number and name, each price beside the RFQ item it
  prices (material key, description, quantity and unit) with the item's
  value, `total` (a `Money`, in the RFQ's currency), `complete` and
  `unquoted_item_nos`.
- **Total.** Each item's value is the RFQ item's quantity × unit price ÷
  price unit, rounded half away from zero to the minor unit
  (`money.Scale`); the total is their sum (`money.Sum`), through
  `itemsTotal`, as a purchase order's. A quotation whose values or total
  are out of an amount's range is refused (`procurement.amount_too_large`).
- **Code.** `internal/procurement/rfq_quotations.go`; handlers in
  `rfq_api.go`. `RFQ` carries its currency's exponent.
- **Event.** `SupplierQuotationRecorded` (the supplier by id and number,
  the company by id and code, the total, `complete`), in `api/asyncapi.yaml`.
- **Walkthrough.** `step_rfq` extended: a quotation recorded for each of
  the two suppliers, one of them cheaper in total, a second quotation of a
  supplier and a supplier not invited refused.

### T82c Quotations compared (no migration)

- **API.** `GET /v1/rfqs/{id}/comparison` (`procurement.rfq.read`; agents
  may read it: the week 3 agent does) answers the comparison of one RFQ,
  computed on the read and stored nowhere: the RFQ by id, number, company
  (id, code, name), currency, status and due date; `as_of`, the legal
  entity's date today in its company's time zone, the day validity is
  judged on; `invited_count`, `answered_count` and `ranked_count`; the
  RFQ's `items`, each with the lowest amount quoted for it
  (`lowest_amount`, absent when no quotation that is not expired prices
  it); and `suppliers`, one row per supplier invited (id, number, name).
- **Rows.** A row carries `answered`, and for a quotation its id,
  reference, `valid_until`, status, `complete`, `expired`,
  `unquoted_item_nos`, `total` and `prices` (RFQ item number, unit price,
  price unit, amount, `lowest`). The quotations that are complete and
  not expired (`valid_until` not before `as_of`) are ranked by total, the
  lowest first (`rank`); equal totals share a rank and the next is
  skipped (1, 1, 3). After them come the quotations not ranked
  (incomplete or expired, without a `rank`), then the suppliers without
  a quotation (`answered` false, every item in `unquoted_item_nos`).
  Within each group, and between equal totals, the rows stand in the
  order the suppliers were invited, so the same data reads the same way
  each time.
- **Lowest.** Amounts are compared, not unit prices: quantity × unit
  price ÷ price unit in minor units, so prices with different price
  units compare exactly. The lowest amount of an RFQ item is taken over
  the quotations not expired, an incomplete one included, and every
  price at it is marked.
- **Code.** `internal/procurement/rfq_comparison.go` (`compare`, pure;
  `Compared.CanWin`, the rule T82d awards by); the handler in
  `rfq_api.go`. One query reads the RFQ's quotations. `itemsTotal`'s loop
  is `itemAmounts` (`common.go`), which the comparison shares. An amount
  out of range, which recording refuses, fails the read rather than
  ranking a wrong total.
- **Budget.** `TestRFQComparisonBudget`: an RFQ of 50 items and 20
  quotations (1,000 prices) within the budget of a list page (p95
  150 ms; 01 §1.3), measured at a median of 14 ms. That is far above an
  RFQ a buyer types quotations into, and far below the contract's bound
  (100 suppliers of 1,000 items), which no requirement asks a budget
  for.
- **Walkthrough.** `step_rfq` extended: the comparison ranks the cheaper
  supplier first and marks the lowest amount of each item.

### T82d RFQ awarded to a contract (migration 000297)

- **Schema.** `procurement.rfq` gains `contract_id` and the status
  `awarded`: awarded exactly when it names a contract
  (`rfq_awarded_to_contract`), a contract from one RFQ at most
  (`rfq_contract_once`), a foreign key to the contract. `check_rfq` is
  replaced: an RFQ is awarded only from published, only with one of its
  quotations marked awarded and a contract of its company, in its
  currency, with that quotation's supplier, and stays awarded to it.
  `procurement.supplier_quotation` gains the statuses `awarded` and
  `not_awarded`: written as recorded, the outcome set once, while the RFQ
  is published, one awarded per RFQ (`supplier_quotation_one_awarded`).
  The application is granted UPDATE of a quotation's `status`, `version`
  and `updated_by` alone. Permission `procurement.rfq.award`. The revert
  refuses while an awarded RFQ exists. Schema tests in
  `db/rfq_award_test.go`.
- **API.** `POST /v1/rfqs/{id}:award` (`procurement.rfq.award`,
  `x-agent: false`, `If-Match`, idempotent by its key) with
  `quotation_id`, `valid_from` and `valid_to`. The RFQ is read under its
  row lock and must be published (409 `procurement.invalid_status`
  otherwise, so of two awards one succeeds); the quotations are compared
  as T82c compares them and the one named must be one it ranks
  (`Compared.CanWin`): of this RFQ (422
  `procurement.quotation_not_of_rfq`), complete (422
  `procurement.quotation_incomplete`, naming the items left out) and
  valid on the company's date today (422 `procurement.quotation_expired`,
  naming the date and the zone); its supplier still usable (422
  `procurement.supplier_not_usable`); each refusal names `quotation_id`.
  The answer is the RFQ, `awarded`, with `contract_id` and
  `contract_document_number`.
- **Contract.** Created by `draftContract`, the code path of `POST
  /v1/contracts`, with its checks, number (range `contract`) and audit
  record: the quotation's supplier, the RFQ's currency, the validity
  asked for, the RFQ's items (material key, description, unit, account)
  at the quoted prices and price units, and the quotation's total as its
  target value. It is a draft, released with `contracts/{id}:release`.
  `Contract` shows `rfq_id` and `rfq_document_number`
  (`contractSelect` reads the RFQ that names it through
  `rfq_contract_once`'s index; no budgeted endpoint reads a contract).
- **Outcome.** In the same transaction the quotation named becomes
  `awarded` and the RFQ's others `not_awarded` (each update guarded by
  the status it leaves), and the RFQ `awarded` with its contract. An
  awarded RFQ takes no quotation (409) and no second award.
- **Events and audit.** `RfqAwarded` (the RFQ, the quotation, the
  supplier by id and number, the contract by id and number, its validity
  and the total) and `RfqChanged` (`awarded`), in `api/asyncapi.yaml`;
  neither is offered to webhooks. Audit `procurement.rfq.award`.
- **Code.** `internal/procurement/rfq_award.go`; the handler in
  `rfq_api.go`. `contractItems` and `rfqItems` share their loop
  (`keyedItems`, `common.go`; T82a's review nit), which changed
  `contracts.go` by that function, the contract's two fields and its
  select; `api.go` changed by the two fields in `contractToAPI`.
- **Walkthrough.** `step_rfq_award` (step 66): the RFQ of `step_rfq` is
  awarded to the quotation ranked first; the draft contract carries its
  prices and supplier, names the RFQ and is released.

### T82e RFQ created from a requisition (migrations 000359, 000360)

The first of the depth variants (`plan-depth-1.md` §T82e, product owner
2026-11-17). §1's "an RFQ is free-standing" now holds for an RFQ with
its own items; one may instead be created from a requisition.

- **API.** `POST /v1/rfqs` takes `requisition_id`: the items come from
  the requisition and are not sent (422
  `procurement.rfq_items_from_requisition`, `items`), the currency
  defaults to the requisition's (another is 422
  `procurement.requisition_mismatch`, `currency`). The requisition must be
  `approved` (409 `procurement.invalid_status`), of the RFQ's legal
  entity (422 `procurement.requisition_mismatch`, `requisition_id`) and
  name no contract (422 `procurement.requisition_on_contract`,
  `requisition_id`: its order is a release against that contract, with
  the contract's supplier, so an award to another could never order it); one
  the caller cannot see is 422 `request.reference_not_found`. Without a
  requisition, `currency` and `items` are required (422
  `request.validation_failed`, one field error each; they were required
  by the schema before, a relaxation of the request). `GET /v1/rfqs`
  filters by `requisition_id`. An RFQ shows `requisition_id` and
  `requisition_document_number`, each item `delivery_date` and
  `requisition_item_no`; a buyer's own item may carry a `delivery_date`.
  A requisition shows `rfq_id` and `rfq_document_number`, the RFQ last
  created from it, and the status `in_sourcing` (both open enumerations).
- **Behaviour.** The requisition is read under its row lock
  (`getRequisition`, as `orderedRequisition` reads it) and moved to
  `in_sourcing` by `setStatus` before the RFQ is written, in the same
  transaction, so a second RFQ from it finds it in sourcing (409). Every
  live item becomes an RFQ item in its order through `rfqItems` (the
  account is checked again: one no longer postable is refused by the RFQ
  item it would become, `items[i].account_id`), with its description,
  quantity, unit and account, the requisition's need date as delivery
  date and its item number as `requisition_item_no`. Its material key is
  the item's catalog key, or `<requisition number>/<item no>` for an item
  without one or sharing it with another (`sourcedInputs`). A requisition
  in sourcing is neither ordered directly (`orderedRequisition` asks for
  `approved`) nor cancelled (`cancelRequisition` refuses it): both 409, the
  existing rules unchanged. No agent below level 2 gets this far: creating
  an RFQ is already a write.
- **Schema.** `procurement.rfq.requisition_id` (a foreign key to the
  requisition, added NOT VALID and validated by 000360, as is the wider
  requisition status check), `rfq_item.delivery_date` and
  `rfq_item.requisition_item_no`, index `rfq_by_requisition`. `check_rfq`
  refuses an RFQ from a requisition that is not in sourcing, of its
  company and in its currency (`rfq_of_requisition_in_sourcing`, the
  requisition read FOR SHARE) or that already has an open RFQ, one not
  awarded (`rfq_one_open_per_requisition`), and keeps an RFQ's
  requisition (`rfq_identity_kept`). Trigger `rfq_item_of_requisition`:
  an item names a live item of its RFQ's requisition exactly when the RFQ
  has one. The revert refuses while an RFQ names a requisition. Schema
  tests in `db/rfq_requisition_test.go`.
- **Events and audit.** `RfqChanged` and `RfqPublished` carry
  `requisition_id` and `requisition_document_number` when the RFQ has a
  requisition (added within v1). The requisition's move is audited
  (`procurement.requisition.in_sourcing`) and publishes no requisition
  event: `RfqChanged` (`created`) names it.
- **Code.** `internal/procurement/rfq_requisition.go` (`sourced`,
  `sourcedInputs`); `createRFQ` and `writeRFQ` in `rfq.go`
  (`rfqContent`); the requisition's `rfq_id` in `requisitionSelect`.
- **Walkthrough.** `step_rfq_requisition` (step 115): Ben raises a
  requisition for two items, Priya approves it, and Ben creates an RFQ
  from it, which takes its items, quantities and need date; the
  requisition reads `in_sourcing` naming the RFQ; a second RFQ from it and
  items sent beside it are refused; the RFQ is published.
- **Defaults** (20-23, for the digest): a requisition is sourced as a
  whole, its status marking all its items; the RFQ is created through
  `POST /v1/rfqs`, not a custom method of the requisition; a requisition
  in sourcing is neither cancelled nor ordered directly until its RFQ is
  awarded (closing an RFQ without an award stays later); no requisition
  event is published for the move to `in_sourcing`.

### T82f RFQ awarded to a purchase order (migrations 000361, 000362)

The second depth variant (`plan-depth-1.md` §T82f, product owner
2026-11-17). Default 14 ("no reason is recorded when it is another") is
replaced: an award to a quotation not ranked first now needs a reason.

- **API.** `POST /v1/rfqs/{id}:award` takes `award_to` (`contract`, the
  default, or `purchase_order`; an open enumeration, another value 422
  `request.validation_failed`) and `reason` (1 to 500 characters, not
  white space alone). `valid_from` and `valid_to` are required for a
  contract and not sent for an order (422 `request.validation_failed`,
  one field error each; required by the schema before, a relaxation of
  the request). A quotation not ranked first needs a reason (422
  `procurement.award_reason_required`, `reason`): equal lowest totals
  share rank 1, so any of them wins without one. An RFQ from a
  requisition is awarded to an order only (422
  `procurement.rfq_from_requisition`, `award_to`, checked first, so an
  award naming no `award_to` is told so). An award to an order also needs
  `procurement.order.create` (403 `identity.permission_missing`), as `POST
  /v1/purchase-orders` does; `procurement.rfq.award` alone creates a
  contract, as before. The RFQ shows
  `purchase_order_id`, `purchase_order_document_number` and
  `award_reason`.
- **Order.** Created by `createOrder`, the code path of `POST
  /v1/purchase-orders`, with its checks, number (range `purchase_order`),
  rules and audit record: the quotation's supplier and its payment
  terms, the RFQ's currency, dated the legal entity's date today, the
  RFQ's items at the quoted prices and price units with their delivery
  dates; for an RFQ from a requisition it names the requisition, each
  item takes its requisition item's material, account assignment and cost
  center, and the requisition moves `in_sourcing` → `ordered`
  (`orderedRequisition` accepts `in_sourcing` only for the award of the
  RFQ sourcing it, `NewOrder.sourcedBy`) and publishes
  `RequisitionOrdered` with `previous_status` `in_sourcing`. The order is
  a draft, released with `purchase-orders/{id}:release`; its release
  strategy judges it against the requisition as any order's. Locks: the
  RFQ, then the requisition (as `createOrder` takes it); no path takes
  them the other way round.
- **Schema.** `procurement.rfq.purchase_order_id` (a foreign key, added
  NOT VALID with the replaced checks and validated by 000362), unique
  (`rfq_purchase_order_once`), and `award_reason` (`rfq_award_reason_check`:
  only on an awarded RFQ, not blank, at most 500 characters).
  `rfq_awarded_to_contract` becomes `rfq_awarded_to_one_document`: an
  awarded RFQ names exactly one of a contract and an order. `check_rfq`:
  the award names a contract (never for an RFQ from a requisition) or an
  order naming the RFQ's requisition, if any, of its company, in its
  currency, with the awarded quotation's supplier; an awarded RFQ keeps
  its document and reason. The revert refuses while an RFQ names an order
  or a reason. Schema tests in `db/rfq_award_order_test.go`.
- **Events and audit.** `RfqAwardedToOrder` (the RFQ, the quotation, the
  supplier by id and number, the order by id and number and its date, the
  requisition, the total and the reason) beside `RfqChanged`
  (`awarded`); `RfqAwarded` gains `reason` (added within v1). Neither is
  offered to webhooks. Audit `procurement.rfq.award` names the order and
  the reason.
- **Code.** `internal/procurement/rfq_award.go` (`Award.check`,
  `Award.reasoned`, `awardedDocument`, `awardPayload`) and
  `rfq_award_order.go` (`awardedOrder`, `orderOf`); `orderedRequisition`
  in `purchase_orders.go` by `NewOrder.sourcedFrom`.
- **Walkthrough.** `step_rfq_requisition` (step 115) extended: both
  suppliers quote; an award to a contract and one without a reason are
  refused; the RFQ is awarded to Tyrell's dearer quotation as a purchase
  order with the reason; the order carries the quoted prices, the need
  date and the requisition, which reads `ordered`; it is released.
- **Defaults** (24-27, for the digest): an RFQ from a requisition is
  awarded to an order only; the order is dated the company's date today
  with the supplier's payment terms; the reason is required for any
  quotation not ranked first, for a contract as for an order; the link is
  kept once, on the RFQ (the order shows its requisition, not its RFQ).

### T82g RFQ cancelled or closed without an award (migrations 000369, 000370)

The first depth-2 variant (`plan-depth-2.md` §T82g, product owner
2026-11-17). T82e's default 23 ("closing an RFQ without an award stays
later") is replaced: an RFQ ends without an award, and its requisition
leaves sourcing.

- **API.** `POST /v1/rfqs/{id}:cancel` (a `draft` or `published` RFQ no
  longer needed) and `POST /v1/rfqs/{id}:close` (a `published` RFQ whose
  quotations do not lead to an award), each with a required `reason`
  (`RfqClosing`, 1 to 500 characters; white space alone is 422
  `request.validation_failed` naming `reason`), If-Match and
  Idempotency-Key, by `procurement.rfq.manage`. Another status is 409
  `procurement.invalid_status` (a draft to close, an RFQ awarded,
  cancelled or closed). An RFQ shows `closing_reason` and the statuses
  `cancelled` and `closed` (an open enumeration). Recording a quotation,
  publishing and awarding refuse an ended RFQ by the existing status
  rules (409).
- **Behaviour.** `endRFQ` (`rfq_close.go`) reads the RFQ under its row
  lock at the version read, sets every `recorded` quotation of it
  `not_awarded`, moves the RFQ guarded by its status, and, for an RFQ from
  a requisition, reopens the requisition (`reopen`): read under its row
  lock, moved `in_sourcing` → `approved` by `moveRequisition` (what
  `setStatus` now calls, with the audit action given apart from the
  status), audited `procurement.requisition.reopened` and published as
  `RequisitionReopened` (`previous_status`, `cause` `rfq_cancelled` or
  `rfq_closed`, the RFQ by id and number). Locks: the RFQ, then the
  requisition, as the award takes them; no path takes them the other way
  round. A race of an award and a close of one RFQ lets one through and
  answers the other 412 (`TestEndRFQRace`). The requisition keeps naming
  the RFQ last created from it; once approved it is sourced by a new RFQ,
  ordered or cancelled as any approved requisition.
- **Schema.** `procurement.rfq.closing_reason` and the wider status check
  (both added NOT VALID, validated by 000370). `check_rfq`: a draft is not
  closed (`rfq_closed_from_published`); a published RFQ is cancelled or
  closed only once no quotation of it is other than `not_awarded`
  (`rfq_ended_without_award`); a cancelled or closed RFQ keeps its status,
  reason and (absent) award (`rfq_stays_ended`); only a `draft` or
  `published` RFQ counts as a requisition's open RFQ
  (`rfq_one_open_per_requisition`, which counted every RFQ not awarded).
  The revert refuses while an RFQ is cancelled or closed. Schema tests in
  `db/rfq_close_test.go`.
- **Events and audit.** `RfqChanged` (`cancelled`, `closed`) carries
  `reason` (added within v1); `RequisitionReopened` is new, offered to
  webhooks as the other requisition events are, without the RFQ's
  free-text reason. Audit `procurement.rfq.cancel` and
  `procurement.rfq.close` name the reason and the quotations not
  awarded, by id.
- **Code.** `internal/procurement/rfq_close.go` (`endRFQ`, `reopen`),
  `moveRequisition` in `requisitions.go`, the handlers in `rfq_api.go`.
- **Walkthrough.** `step_rfq_requisition` (step 115) extended: after the
  RFQ from the requisition is published, `DP_SUPPLIER` quotes far above
  the estimate and Ben closes the RFQ with his reason: it reads `closed`,
  the quotation `not_awarded`, the requisition `approved`; closing it again
  is refused; a second RFQ from the requisition goes on to the award.
- **Defaults** (28-32, for the digest): two methods, `:cancel` and
  `:close`, each with a reason kept as `closing_reason`; the quotations of
  an ended RFQ become `not_awarded`; the requisition goes back to
  `approved`, its approval standing; one event, `RequisitionReopened`, with
  a `cause`, offered to webhooks; agents may cancel or close as they may
  publish (a write, ADR-0036 level 2).

### T82h An award's purchase order cancelled (migrations 000371, 000372)

The two findings of the batch 78 review in this code (review:batch78,
`plan-depth-2.md` §T82h): cancelling an order an award created moved its
requisition back without an event, and left the RFQ naming the cancelled
order as its award's result.

- **API.** `POST /v1/purchase-orders/{id}:cancel` is unchanged in its
  request and refusals. An RFQ shows the status `order_cancelled` (an
  open enumeration) once its award's order is cancelled; it still names
  the order (`purchase_order_id`, `purchase_order_document_number`) and
  keeps `award_reason`.
- **Behaviour.** `cancelOrder` calls `unsourced` (`rfq_close.go`) after
  it cancels the order: the RFQ whose award created the order, if any, is
  read under its row lock and moved `awarded` → `order_cancelled`
  (guarded by its status, version bumped), audited
  `procurement.rfq.order_cancelled` and published as `RfqChanged`
  (`order_cancelled`); then the order's requisition, if any, is reopened
  as T82g reopens one (`reopen`: `ordered` → `approved`, audited
  `procurement.requisition.reopened`, `RequisitionReopened` with `cause`
  `purchase_order_cancelled` and the order by id and number). This holds
  for every order cancelled from a requisition, not only an award's: its
  move back was audited `procurement.requisition.approved` with no event
  before. The quotations' outcomes stay; the RFQ is not reopened (a new
  RFQ sources the requisition again). Locks: the order, then the RFQ,
  then the requisition. The award takes the RFQ, then the requisition,
  and creates the order as a new row no other transaction holds, so no
  path takes them the other way round.
- **Schema.** `check_rfq`: an awarded RFQ becomes `order_cancelled` only
  once the order it names is cancelled (`rfq_order_cancelled`), keeping
  its document and reason (`rfq_stays_awarded`), and stays so
  (`rfq_stays_ended`). The status check, `rfq_awarded_to_one_document`
  (an `order_cancelled` RFQ names its order) and `rfq_award_reason_check`
  are widened (NOT VALID, validated by 000372). The revert refuses while
  an RFQ is `order_cancelled`. Schema tests in
  `db/rfq_award_cancel_test.go`.
- **Events and audit.** `RfqChanged` gains `purchase_order_id` and
  `purchase_order_document_number` for an RFQ awarded to an order (added
  within v1); `RequisitionReopened` gains the cause
  `purchase_order_cancelled`, `previous_status` `ordered` and the order.
  The event log's activities "Source requisition" and "Reopen
  requisition" (ADR-0080 As built T103c) show the requisition's sourcing
  in the order's case.
- **Walkthrough.** `step_rfq_requisition` (step 115) extended: after the
  release, Ben cancels the order; the requisition reads `approved`, the
  RFQ `order_cancelled` naming the order, and the order's case in the
  event log holds the requisition's two sourcings and reopenings.
- **Defaults** (33-35, for the digest): every order cancelled from a
  requisition publishes `RequisitionReopened`, not only an award's; the
  RFQ keeps the cancelled order's id and number under the status
  `order_cancelled` rather than dropping them; the RFQ is not reopened.

### T82i The comparison against the last purchase price and the contract price (no migration)

One item of the "later: bid comparison variants" leaf (`plan-breadth-week2.md`
§T82c, Later), taken in the depth phase (lanes of 1 December 2026). SAP's
reference, from memory and not checked against a source in the lane: the
price comparison of quotations (ME49) can show the last purchase order
price of the material and the info record's price beside each quotation.

- **API.** `GET /v1/rfqs/{id}/comparison` gains, on each RFQ item of a
  material, `material_id`, `last_purchase` (the purchase order by id and
  number, its item, order date, supplier by id, number and name, unit
  price in the order's currency, price unit and unit) and
  `contract_price` (the contract or scheduling agreement by id and
  number, its item, supplier by id, number and name, unit price in the
  RFQ's currency, price unit, validity); on each quoted price
  `last_purchase_difference_percent` and `contract_difference_percent`;
  and on the comparison `last_purchase_shown` and `contract_price_shown`.
  Additive: optional fields and two booleans in a response.
- **Last purchase price.** Of the items of the material on the RFQ's
  legal entity's purchase orders, released or closed, dated up to
  `as_of`, not removed, the one on the latest order date, then the order
  created last, then its first such item. Draft and waiting orders are
  not purchases yet; cancelled ones never were; an intercompany stock
  transport order (S2i1) carries a transfer price between two companies
  of the tenant, not a price paid to a supplier, and is left out. Shown
  in its own currency and unit, with no conversion.
- **Best contract price.** Of the items of the material in the RFQ item's
  unit on the legal entity's active contracts and scheduling agreements
  of any supplier in the RFQ's currency, valid on `as_of` (the contracts
  `contractUsable` lets an order in that currency use that day), the one
  with the lowest price per unit (`unit_price ÷ price_unit`, divided in
  `numeric`, precise to its scale and not exact for a price unit such as
  3), then the lowest contract number and item number. A
  contract in another currency or unit cannot be ranked against the
  others without a conversion and is not compared.
- **Differences.** Each quoted price against each reference, per unit:
  `money.PriceDifferencePercent`, (quoted ÷ its price unit − reference ÷
  its price unit) × 100 ÷ (reference ÷ its price unit), two decimals
  rounded half away from zero as `money.PercentOf` rounds, negative below
  the reference. The difference to the last purchase price is given only
  when its currency is the RFQ's and its unit the RFQ item's, and its
  price is above zero (a percent of nothing has no value); a contract
  price is in both by how it was read and above zero by
  `contract_item`'s check. No amount is converted: no rate rule is added.
- **Read-only, no ranking change.** The references are read beside the
  quotations and stored nowhere; ranks, `lowest` and the award's rules
  are unchanged (`TestRFQReferencePrices`, "the ranking"). The award
  stays a person's.
- **Permissions.** The comparison is read under `procurement.rfq.read`,
  which no seeded role ties to the reads of orders or contracts, so the
  last purchase price is looked for only when the caller may use
  `procurement.order.read` and the contract price only when it may use
  `procurement.contract.read` (`authz.MayUse`: held and not barred by a
  segregation-of-duties rule), as those documents' own reads require; the
  comparison is answered either way and `last_purchase_shown` /
  `contract_price_shown` say which were looked for
  (`TestRFQReferencePricesShownTo`). The suppliers of the references are
  named as the comparison names those it invites (`partner.Payees.Names`).
  The bid comparison agent reads the comparison as before; its role in
  the walkthrough holds both reads, so it sees the references; its
  instructions, tools and never list are unchanged (it computes no
  difference and awards nothing).
- **Code.** `internal/procurement/rfq_reference.go` (two queries, one per
  kind, over all the RFQ's materials at once, each skipped for a caller
  who may not read it and both for an RFQ without a material item; the
  suppliers named in one call), wired in `rfq_comparison.go`
  (`Comparison.Refs`) and shown in `rfq_api.go` (`referencesToAPI`);
  `money.PriceDifferencePercent`. The last purchase price uses
  `purchase_order_item_by_material` (000487); the contract price joins
  the legal entity's active contracts to their items, no index added
  (contracts are few beside order items).
- **Budget.** `TestRFQComparisonBudget` now gives each of its 50 items a
  material bought on five orders and priced on two contracts, so both
  reads run with every comparison: median 36 ms, p95 43 ms at the default
  scale on a machine at load 25-31, within the 150 ms p95 budget.
- **Walkthrough.** `step_rfq_reference_prices` (a new step before the
  close: step 60's RFQ is of items without a material, and the
  walkthrough's materials exist only from step 122): Ben's RFQ for
  brackets, quoted by Tyrell below the bracket's last purchase price and
  above the best contract price; the comparison shows both references
  and both differences.
- **Defaults** (36-42, for the digest): the last purchase price is the
  latest order's by order date up to `as_of` (then the order created
  last), released or closed only, intercompany stock transport orders
  left out, in its own currency and unit; the contract price is the
  lowest per unit among active contracts and scheduling agreements of any
  supplier in the RFQ's currency and item's unit, valid on `as_of` (the
  comparison's day, not the RFQ's due date: a contract that ends before
  the due date still prices what is bought today, and validity is judged
  on `as_of` as the quotations' is); a difference is given only in the
  same currency and unit, and not against a zero price; the references
  are shown only to callers who may read orders and contracts
  respectively; the reference suppliers are named by number and name as
  the comparison's own suppliers are; an RFQ item named by its key alone
  (no material) has no references (orders carry no key to match on).

### T82j An award withdrawn (migration 000549_rfq_award_withdrawal)

One item of the "later: award variants" leaf (`plan-breadth-week2.md`
§T82d, Later), taken in the depth phase (batch 111 S). §7's "an RFQ is
awarded once" now reads: awarded once at a time; an award withdrawn
leaves the RFQ to be awarded again. SAP's reference, from memory and not
checked against a source in the lane: an RFQ's quotation is not
"withdrawn" there; the buyer cancels or deletes the follow-on contract or
order (deletion indicator) and chooses another quotation.

- **API.** `POST /v1/rfqs/{id}:withdrawAward` (`withdrawRfqAward`,
  `procurement.rfq.award`, `x-agent: false`, If-Match, Idempotency-Key)
  with a required `reason` (`RfqAwardWithdrawal`, 1 to 500 characters,
  white space alone 422 `request.validation_failed`). An RFQ not
  `awarded` is 409 `procurement.invalid_status` (published, cancelled,
  closed, and `order_cancelled`: once its award's order was cancelled the
  T82h default stands, the RFQ is not reopened). An RFQ shows
  `withdrawn_awards` (always present, empty when none): each withdrawn
  award with its quotation, supplier by id, number and name, `award_to`,
  its contract or order by id and number, the award's reason, and the
  withdrawal's reason, time and user. Additive: a new operation, a new
  response property and a new open enumeration value of `RfqChanged`'s
  `change`.
- **What is cancelled, and what refuses.** The award's document is
  cancelled in the withdrawal's transaction by its own cancellation, not
  a second one: a draft contract by `moveContract` with `cancelContract`
  (what `contracts/{id}:cancel` runs: its status, audit record and
  `ContractCancelled`), a purchase order by `cancelLoaded` (what
  `purchase-orders/{id}:cancel` runs: an approval request withdrawn, a
  released contract order's consumption given back, its audit record and
  `PurchaseOrderCancelled`). So a draft, waiting or released order with
  nothing received, invoiced or in transit is cancelled; one with goods
  received, invoices or goods in transit is refused by that
  cancellation's own problems (409 `procurement.order_received`,
  `procurement.order_invoiced`, `procurement.order_in_transit`), whose
  detail now names the order's number; a closed order, and a contract no
  longer a draft (active, terminated, expired), are refused naming the
  document and its status (409 `procurement.award_not_withdrawable`): no
  cancellation of an active contract exists, and terminating one is a
  separate decision of the buyer that leaves the award standing. A draft
  contract the buyer already cancelled through `contracts/{id}:cancel`,
  which leaves its RFQ `awarded`, is left as it is and the award withdrawn
  (review round 1; `TestWithdrawAwardOfACancelledContract`): nothing hangs
  on it, and refusing would leave the RFQ with no way out.
  Withdrawing an award to an order also needs `procurement.order.create`,
  as cancelling the order does (403 `identity.permission_missing`); the
  award's draft contract is cancelled under `procurement.rfq.award` alone,
  without `procurement.contract.manage`, as the award created it without
  that permission.
- **Behaviour.** `withdrawAward` (`rfq_award_withdraw.go`): the RFQ is
  read, then its award's document under its row lock, then the RFQ under
  its own (`lockAwardDocument`), the order a buyer's cancellation of the
  award's order takes them in (the order, then the RFQ in `unsourced`),
  so the two run one after the other
  (`TestWithdrawAwardAndCancelOrderRace`); the RFQ must be awarded at the
  version the caller read and still at the version read first, else 412
  (`TestWithdrawAwardChangedMeanwhile`). Then the document is cancelled,
  the withdrawal recorded (`rfq_award_withdrawal`), every quotation set
  back to `recorded`, the RFQ moved to `published` without
  `contract_id`, `purchase_order_id` and `award_reason` (guarded by
  `awarded`), and, for an RFQ from a requisition, the requisition moved
  `ordered` → `in_sourcing` under its row lock (`resourced`, by
  `setStatus`, audited `procurement.requisition.in_sourcing` without a
  requisition event, as when the RFQ was created from it, T82e). The RFQ
  is then compared and awarded as any published RFQ, to the same or
  another quotation; the award's rules (a reason for a quotation not
  ranked first, validity on the company's date today) apply again.
  Nothing is posted: an award commits no budget and posts nothing, and
  the cancellations post nothing beyond what they do on their own.
- **Schema.** `procurement.rfq_award_withdrawal` (insert-only:
  `platform.forbid_mutation`, no UPDATE or DELETE granted; RLS): the RFQ,
  the quotation (a foreign key through `supplier_quotation_in_rfq`),
  exactly one of a contract and an order
  (`rfq_award_withdrawal_one_document`), each withdrawn once
  (`rfq_award_withdrawal_contract_once`, `_order_once`), the award's
  reason, the reason (`rfq_award_withdrawal_reason_check`: not blank, at
  most 500), `withdrawn_at`, `withdrawn_by`; index
  `rfq_award_withdrawal_by_rfq`. Trigger `rfq_award_withdrawal_of_award`:
  a withdrawal names the RFQ's award as it stands (RFQ `awarded` to this
  document with this reason, the quotation its awarded one; the RFQ read
  FOR SHARE) and only once that document is cancelled.
  `check_supplier_quotation_outcome` now holds the update rules
  `check_rfq_is_published` held through the dropped trigger
  `supplier_quotation_outcome_of_published`, and one more: an outcome is
  undone (`awarded`/`not_awarded` → `recorded`) only while its RFQ is
  awarded to a document whose withdrawal is recorded. `check_rfq`: an
  awarded RFQ may become `published` again, and only once that
  withdrawal is recorded and every quotation of it is `recorded` again
  (`rfq_award_withdrawn`); `rfq_awarded_to_one_document` and
  `rfq_award_reason_check` then require it without its document and
  reason. The revert refuses while a withdrawal exists. Schema tests in
  `db/rfq_award_withdraw_test.go`; `TestRFQAwarded`'s "the award taken
  back" now meets `rfq_award_withdrawn`.
- **Events and audit.** `RfqAwardWithdrawn` (the RFQ, its status, the
  quotation, the supplier by id and number, the contract or order by id
  and number, the requisition, the reason) beside `RfqChanged`
  (`award_withdrawn`, status `published`); neither is offered to
  webhooks, as the award's are not. `RfqPublished` is published only for
  the publication itself (`recorded` now tests the change, not the
  status), so a withdrawal does not announce a second publication. Audit
  `procurement.rfq.withdraw_award` (the quotation, supplier, document,
  the award's reason and the reason) beside the document's own
  cancellation record.
- **Agents.** Human-only, as the award: `withdrawRfqAward` joins the
  never lists of the bid comparison, demand and replenishment agents.
- **Code.** `internal/procurement/rfq_award_withdraw.go`; `rfqSelect`'s
  withdrawn awards and `named` in `rfq.go`; the handler and
  `withdrawnToAPI` in `rfq_api.go`; `changeContract` split at
  `moveContract` (`contracts.go`) and `cancelOrder` at `cancelLoaded`
  (`purchase_orders.go`), whose `undo` is `unsourced` for a buyer's
  cancellation and nil for a withdrawal.
- **Walkthrough.** `step_rfq_award` (step 66) extended: Ben awards the
  RFQ to Tyrell's dearer quotation with a reason, withdraws the award with
  his: the draft contract is cancelled, the RFQ published again with its
  quotations recorded and the award in its history; a second withdrawal
  is refused; he awards it to `DP_SUPPLIER`'s as before and, once its
  contract is released, a withdrawal is refused naming the contract. The
  refusals after a receipt and after a closed order are in tests
  (`TestWithdrawAwardRefusals`): step 66's award is to a contract.
- **Defaults** (43-49, for the digest): the withdrawal is by
  `procurement.rfq.award`, people only, with a required reason, without
  approval or a message to the suppliers; a released contract refuses the
  withdrawal whether or not it has call-offs (no cancellation of an
  active contract exists); an order is cancelled with the withdrawal
  whenever its own cancellation allows it (released included); an RFQ
  whose award's order was cancelled on its own (`order_cancelled`) is
  not reopened by a withdrawal; the requisition goes back to
  `in_sourcing` without a requisition event; the RFQ is published again
  without a second `RfqPublished`; the cancelled contract no longer shows
  `rfq_id` (the link is kept once, on the RFQ, which now holds it in
  `withdrawn_awards`).

### T82k Quotations in another currency (migration 000572_supplier_quotation_currency)

The item "quotations in another currency" of the "later: RFQ variants"
leaf (`plan-breadth-week2.md` §T82b, Later), approved as V196 (product
owner 2026-12-02) and taken in the depth phase (lane bidcurrency). It
amends §7's T82b and T82c: a quotation is priced in its own currency, and
the comparison ranks in the company's. SAP's reference, read in a search
result's excerpt of "Comparing Quotations" (help.sap.com,
`SAP_ERP/967e1c2a6a8c4183b7e07d28e7574445/917eb65334e6b54ce10000000a174cb4`;
the page itself did not render in the lane, so this is the excerpt, not
the page): quotations in a foreign currency are converted into the
company code's currency for the price comparison. Which rate type and
which day SAP takes was not read and is not claimed.

- **API.** `POST /v1/rfqs/{id}/quotations` takes an optional `currency`
  (absent: the RFQ's, as before); each price is in it and in its own
  minor units (`procurement.currency_mismatch` on a price in another,
  `request.invalid_amount` on a yen price with decimals); an unknown one
  is 422 `procurement.unknown_currency` on `currency`. A quotation shows
  its `currency` (required in the response). `GET /v1/rfqs/{id}/comparison`
  gains `comparison_currency` (the company's) and `rate_type` (`average`)
  on the comparison; on each supplier `currency`, `converted_total`,
  `exchange_rate` (from and to currency, rate type, rate, the first day
  it is valid; absent in the company's own currency) and
  `exchange_rate_missing` (required); on each price `converted_amount`;
  an item's `lowest_amount` is in `comparison_currency`. `awardRfq`
  refuses a quotation without a rate: 422
  `procurement.quotation_no_exchange_rate` on `quotation_id`, its detail
  naming the pair and the day. Additive (optional request field, new
  response fields, a new problem code); `SupplierQuotation.currency` is
  a new required response field.
- **Rate, day and rounding: no new rule.** A quotation is converted into
  the company's currency (its legal entity's local currency) at the
  `average` rate valid on the comparison's `as_of`, the company's date
  today, through `ledger.Rates.OfType` (the latest rate of that type
  valid on the day, the reciprocal when only the reverse pair is
  recorded). That is the rule a purchase order in a foreign currency
  already meets on the same day: the award's order is dated the
  company's date today (T82f, `orderOf`), and its release approval
  converts its total into the company's currency at the average rate of
  its order date (`approvals` `orderSteps`, `ExactToCompany`,
  `ledger.Rates.Conversion`). Each item amount and the total are
  converted once, from the quotation's minor units, rounded half away
  from zero to the company currency's minor units (`ledger.Conversion`
  `Convert`), as postings round; the total is not the sum of rounded
  item amounts. The ranking is by the converted total, then as before;
  `lowest` and `lowest_amount` compare converted item amounts.
- **No rate.** A quotation whose currency has no average rate into the
  company's on `as_of` is shown in its own currency with
  `exchange_rate_missing`, no converted figures, no rank, and none of its
  prices the lowest; it is never compared at zero or at another day's
  rate. It cannot be awarded until a rate is recorded. A consequence for
  an RFQ in a foreign currency (allowed since T82a): its quotations, in
  that currency, are now ranked in the company's and need that rate too.
- **An RFQ from a requisition.** Its award's purchase order must be in
  the requisition's currency (`createOrder`'s
  `procurement.requisition_mismatch`), the RFQ's; a quotation in another
  currency could not be awarded, so it is refused when recorded: 422
  `procurement.rfq_from_requisition` on `currency`.
- **Award.** The contract or purchase order is created in the
  quotation's currency at its prices, as any document in a foreign
  currency; the award converts nothing and posts nothing. The events'
  totals (`SupplierQuotationRecorded`, `RfqAwarded`, `RfqAwardedToOrder`)
  and the audit record's are in the quotation's currency (the recorded
  one names it).
- **Schema.** `procurement.supplier_quotation.currency` (char(3), FK
  `supplier_quotation_currency_fkey` to `ref.currency`, nullable: null is
  the RFQ's, as every row recorded before and one a server of the release
  before writes during a rolling upgrade; no UPDATE granted). `check_rfq`'s
  `rfq_award_of_quotation` now requires the award's contract or order in
  the awarded quotation's currency (`coalesce(q.currency, rfq.currency)`)
  instead of the RFQ's. The revert refuses while a quotation is in
  another currency than its RFQ's (it would be read as priced in the
  RFQ's) and restores 000561's `check_rfq`. Schema tests in
  `db/supplier_quotation_currency_test.go`.
- **References (T82i).** The difference to the last purchase price and
  to the contract price is given, as before, only in the same currency:
  a quotation in another currency than the reference's gets none here
  (T82l converts the references).
- **Agents.** The bid comparison agent reads the same comparison: its
  instructions explain the quotation's currency, the converted figures,
  the rate and `exchange_rate_missing`, and that the ranking is by the
  converted figures; its check is unchanged (an award names a ranked
  quotation, so never one without a rate). Tools and never list
  unchanged (ADR-0072 T105c).
- **Code.** `rfq_quotations.go` (`quotationCurrency`, the quotation's
  currency and exponent in `quotationSelect`), `rfq_comparison.go`
  (`Rates`, `fxOn`, `compareOn`, `RateType`), `rfq_award.go`,
  `rfq_award_order.go`, `rfq_api.go` (`rateToAPI`); `Endpoints.Rates`
  wired in `app.Procurement` as the other contexts' rates.
- **Tests and walkthrough.** `rfq_currency_test.go`
  (`TestQuotationInAnotherCurrency`,
  `TestQuotationCurrencyOfARequisitionsRFQ`,
  `TestRFQComparisonInTheCompanysCurrency`, `TestAwardInAnotherCurrency`,
  `TestRFQComparisonInCurrenciesDatabaseFailures`).
  `step_rfq_reference_prices` (step 168) extended: `DP_SUPPLIER` quotes in
  US dollars and the GR/IR supplier in yen; the comparison ranks the US
  dollar quotation first in CAD at the USD/CAD average rate it shows, the
  yen one unranked; its award is refused and the US dollar quotation is
  awarded to a purchase order in US dollars.
- **Defaults** (50-54, for the digest): the comparison currency is the
  company's, always (not the RFQ's); the rate is the average rate valid
  on the comparison's day, the award's order date, as foreign-currency
  orders are approved; a quotation without that rate is unranked and not
  awardable rather than compared at another day's rate; an RFQ from a
  requisition takes quotations in its currency only; a quotation in
  another currency gets no difference to a reference in the RFQ's until
  T82l.

### T82l Reference prices converted (no migration)

The item "reference prices converted from another currency or unit" of
the "later: bid comparison variants" leaf (`plan-breadth-week2.md` §T82c,
Later), approved as V200 (product owner 2026-12-02), taken in the depth
phase (lane bidcurrency) after T82k. It amends T82i's "no amount is
converted". SAP's reference, read in the same search result's excerpt of
"Comparing Quotations" as T82k (not the page itself): the price
comparison converts quotations into the company code's currency and sets
prices per item against each other in the material's base unit. Whether
SAP converts the info record or last order price shown beside them was
not read and is not claimed.

- **API.** On `GET /v1/rfqs/{id}/comparison`, `last_purchase` and
  `contract_price` each gain `converted` (`RfqComparisonConvertedPrice`:
  `unit_price` in `comparison_currency` per the reference's own
  `price_unit` of the RFQ item's `unit`, and `exchange_rate` when its
  currency is not the company's) or `not_converted_reason` (open
  enumeration: `no_unit_conversion`, `no_exchange_rate`);
  `contract_price` gains its `unit` (required in the response) and its
  `unit_price` is now in the contract's currency. Additive.
- **Unit.** A reference in another unit than the RFQ item's is converted
  through the material's units of measure (`materials.Material.Factor`:
  base units per unit, ADR-0082 §5), exactly; when either unit is not one
  of the material's, it is not converted (`no_unit_conversion`) and has
  no difference.
- **Currency: no new rule.** The same conversion as the quotations'
  (T82k): the `average` rate valid on `as_of` into the company's currency,
  through `ledger.Rates.OfType`, read once per currency for both. The
  converted price shown is rounded once, half away from zero, to the
  company currency's minor units (`ledger.Conversion` rounding); without
  a rate, `no_exchange_rate`.
- **Differences.** Each quoted price against each reference, both per one
  unit of the RFQ item, (quoted − reference) × 100 ÷ reference, from
  exact rationals (`money.DifferencePercent`, which replaces
  `PriceDifferencePercent`), two decimals half away from zero. In the
  same currency they are set against each other as they are, needing no
  rate (so a reference in the RFQ's currency still has its difference
  when that currency has no rate); in different currencies both are
  converted into the company's, exactly, and without a rate for either
  there is none. Against a price of zero there is none, as before. For a
  reference and quotation in the RFQ's currency and the item's unit the
  figure is T82i's.
- **Best contract.** Of the legal entity's active contracts and
  scheduling agreements valid on `as_of`, now in any currency and unit,
  the item with the lowest price of one RFQ item unit in the company's
  currency (exact), then the lowest contract and item number. When none
  converts, T82i's candidate (the lowest per unit in the RFQ's currency
  and the item's unit) is shown with its reason; when there is neither,
  none. The last purchase price is chosen as before, and converted.
- **Failures.** A reference whose converted price leaves the range of an
  amount fails the comparison, as a quotation's does (T82k), rather than
  showing a wrong figure (`TestRFQReferenceOutOfRange`).
- **Agents.** The bid comparison agent's instructions now name the
  references, their converted prices and the reasons, and the
  differences; check, tools and never list unchanged (ADR-0072 T105c).
- **Code.** `rfq_reference.go` (`RefPrice`, `Converted`, `convert`,
  `unitFactor`, `bestContract`, `difference`; the contract query reads
  every candidate and the currency's exponent), `rfq_comparison.go`
  (`addRates`; `Compared.PerUnit`, each quoted price of one unit in the
  company's currency, exact), `rfq_api.go` (`convertedToAPI`);
  `money.DifferencePercent`. No index: candidates are read per material
  as T82i reads them.
- **Tests and walkthrough.** `TestRFQReferencePrices` now expects the
  converted references (the washer's last price by the box, the bolt's
  contract by the box) and their differences; `TestRFQReferencesConverted`,
  `TestRFQReferencesWithoutRate`, `TestRFQReferenceOutOfRange`,
  `TestRFQReferencesConvertedDatabaseFailures`, and `TestConvertFailures`
  (internal). `step_rfq_reference_prices` (step 168): `DP_SUPPLIER`'s
  contract is now 48.00 CAD a box of 20, shown converted to 2.40 a
  bracket, with Tyrell's differences unchanged and the US dollar
  quotation's differences in CAD.
- **Defaults** (55-58, for the digest): references are converted at the
  comparison's own rate and day, the same as the quotations'; the best
  contract is chosen by its converted price; a reference that cannot be
  converted is shown unconverted with its reason, never left out when it
  is the last purchase; in one currency a difference needs no rate.
